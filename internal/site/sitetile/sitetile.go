// Package sitetile keeps a site environment's tile (#2658): a picture of the
// release the environment serves, drawn by the tile worker in the headless
// renderer (internal/site/sitetile/tilepage builds the page) and redrawn when
// the environment's release changes. Who reads a tile is decided by the route
// that serves it, by the rule the environment's addresses apply.
package sitetile

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Renderer is the generation of site tiles; raising it redraws every one,
// the ones that failed under the older generation included (#2681). Raise it
// whenever the tile page, what it serves or what it waits for changes.
//
//  1. #2658: the release's files alone.
//  2. #2681: the release as its address serves it (redirects, rewrites,
//     media, 404 page), public files fetched, the same site's hostnames
//     served in process, and a quiet network waited for.
//  3. #2701: the tiles the storage capacity pass removed as orphans,
//     drawn again on every deployment that lost them.
//  4. #2747: drawn as the site's owner, so a page that loads its first
//     screen from its application's endpoints draws that screen, not the
//     401 a signed-out visitor, whom no pages address has, would get.
//  5. #3706: drawn as `manage_site capture` draws a page, so redirects inside
//     the site are followed and a call that fails does not stop the picture.
//  6. #3729, #3743: every map on the page waited for, and the page held to
//     the Content-Security-Policy its _headers gives it.
const Renderer = 6

// When a release that could not be drawn, or was drawn without a file or a call
// it asks for, is tried again (#3706): after retryFirst, then retryTimes as long
// each time, at most retryMost apart.
const (
	retryFirst = `15 minutes`
	retryTimes = `4`
	retryMost  = `24 hours`
	// redraws is how often one that was drawn is drawn again for what it lacked.
	redraws = 4
)

// Work is one environment owed a tile.
type Work struct {
	SiteID      string
	Environment string
	Release     int
	Attempts    int
}

// Key is where an environment's tile is kept under prefix.
func Key(prefix, siteID, environment string, release int) string {
	return fmt.Sprintf("%s/sites/%s/%s/%d.png", strings.TrimRight(prefix, "/"), siteID, url.PathEscape(environment), release)
}

// Tile is an environment's stored tile.
type Tile struct {
	Release int
	Key     string
}

// Store keeps the tiles in site_tiles.
type Store struct {
	DB *sql.DB
}

// NewStore is the tiles' store over db, nil without one.
func NewStore(db *sql.DB) *Store {
	if db == nil {
		return nil
	}
	return &Store{DB: db}
}

// Claim leases up to limit environments owed a tile: one serving a release,
// online, not leased by another worker, whose tile is of another release or an
// older renderer, or whose time to be tried again has come. Attempts are counted
// for each time it is due: a release that was not recorded after maxAttempts of
// them, its last worker having stopped, is left alone for retryFirst.
func (s *Store) Claim(ctx context.Context, renderer int, lease time.Duration, limit, maxAttempts int) ([]Work, error) {
	rows, err := s.DB.QueryContext(ctx, `
		WITH due AS (
		  SELECT e.site_id, e.name, e.release_number
		    FROM site_environments e
		    LEFT JOIN site_tiles t ON t.site_id = e.site_id AND t.environment = e.name
		   WHERE e.release_number IS NOT NULL AND e.status = 'online'
		     AND (t.site_id IS NULL OR t.drawn_release IS DISTINCT FROM e.release_number OR t.renderer < $1 OR t.retry_at <= now())
		     AND (t.lease_until IS NULL OR t.lease_until < now())
		     AND (t.attempt_release IS DISTINCT FROM e.release_number OR t.attempt_renderer < $1 OR t.attempts < $4
		          OR t.retry_at <= now() OR t.lease_until < now() - $5::interval)
		   ORDER BY e.updated_at
		   LIMIT $3)
		INSERT INTO site_tiles (site_id, environment, attempt_release, attempt_renderer, attempts, lease_until)
		SELECT site_id, name, release_number, $1, 1, now() + make_interval(secs => $2) FROM due
		ON CONFLICT (site_id, environment) DO UPDATE SET
		   attempts = CASE WHEN site_tiles.attempt_release = EXCLUDED.attempt_release AND site_tiles.attempt_renderer = EXCLUDED.attempt_renderer
		                    AND (site_tiles.retry_at IS NULL OR site_tiles.retry_at > now())
		                   THEN site_tiles.attempts + 1 ELSE 1 END,
		   renderer = CASE WHEN site_tiles.retry_at <= now() THEN 0 ELSE site_tiles.renderer END,
		   retry_at = NULL,
		   attempt_release = EXCLUDED.attempt_release,
		   attempt_renderer = EXCLUDED.attempt_renderer,
		   lease_until = EXCLUDED.lease_until
		 WHERE site_tiles.lease_until IS NULL OR site_tiles.lease_until < now()
		RETURNING site_id, environment, attempt_release, attempts`,
		renderer, lease.Seconds(), limit, maxAttempts, retryFirst)
	if err != nil {
		return nil, fmt.Errorf("claiming site tiles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Work{}
	for rows.Next() {
		var w Work
		if err := rows.Scan(&w.SiteID, &w.Environment, &w.Release, &w.Attempts); err != nil {
			return nil, fmt.Errorf("claiming site tiles: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("claiming site tiles: %w", err)
	}
	return out, nil
}

// sameRelease is true while the row's last result is of the release that is
// recorded now, $3: what counts its tries.
const sameRelease = `(drawn_release IS NOT DISTINCT FROM $3::int)`

// tries is how often in a row the release was tried and was not drawn whole,
// this time counted.
const tries = `(CASE WHEN ` + sameRelease + ` THEN tries ELSE 0 END + 1)`

// nextTry is when a release is tried again after so many tries. Its bounds are
// the constants above.
const nextTry = `now() + LEAST(interval '` + retryMost + `', interval '` + retryFirst + `' * power(` + retryTimes + `, LEAST(` + tries + `, 10) - 1))`

// Record keeps the tile of w's release, drawn by renderer, and the same picture
// for that release after the environment moves on (#3384). One that is not
// whole, drawn without a file or a call it asks for, is drawn again a few times
// later.
func (s *Store) Record(ctx context.Context, w Work, key string, renderer int, whole bool) error {
	if _, err := s.DB.ExecContext(ctx,
		`WITH drawn AS (
		   UPDATE site_tiles SET drawn_release = $3, tile_key = $4, renderer = $5, failure = '', lease_until = NULL, drawn_at = now(), asked_at = NULL,
		          tries = CASE WHEN $6 THEN 0 ELSE `+tries+` END,
		          retry_at = CASE WHEN $6 OR `+tries+` > $7 THEN NULL ELSE `+nextTry+` END
		    WHERE site_id = $1 AND environment = $2 RETURNING site_id, environment)
		 INSERT INTO site_release_pictures (site_id, release_number, environment, tile_key)
		 SELECT site_id, $3, environment, $4 FROM drawn
		 ON CONFLICT (site_id, release_number, environment) DO UPDATE SET tile_key = EXCLUDED.tile_key, drawn_at = now()`,
		w.SiteID, w.Environment, w.Release, key, renderer, whole, redraws); err != nil {
		return fmt.Errorf("recording a site tile: %w", err)
	}
	return nil
}

// RecordFailure keeps why w's release could not be drawn, and when it is tried
// again. A picture there is of the same release stays.
func (s *Store) RecordFailure(ctx context.Context, w Work, reason string, renderer int) error {
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE site_tiles SET drawn_release = $3, tile_key = CASE WHEN `+sameRelease+` THEN tile_key ELSE '' END, renderer = $5, failure = $4,
		        lease_until = NULL, drawn_at = CASE WHEN `+sameRelease+` AND tile_key <> '' THEN drawn_at ELSE now() END, asked_at = NULL,
		        tries = `+tries+`, retry_at = `+nextTry+`
		  WHERE site_id = $1 AND environment = $2`, w.SiteID, w.Environment, w.Release, reason, renderer); err != nil {
		return fmt.Errorf("recording a site tile's failure: %w", err)
	}
	return nil
}

// Ask has an environment's tile drawn again now (#3706). The one there is
// stays until then.
func (s *Store) Ask(ctx context.Context, siteID, environment string) error {
	if _, err := s.DB.ExecContext(ctx,
		`INSERT INTO site_tiles (site_id, environment, asked_at) VALUES ($1, $2, now())
		 ON CONFLICT (site_id, environment) DO UPDATE SET asked_at = now(), renderer = 0, attempt_renderer = 0, tries = 0, failure = '', retry_at = NULL`,
		siteID, environment); err != nil {
		return fmt.Errorf("asking for a site tile: %w", err)
	}
	return nil
}

// Hold leases an environment's tile for hold before it is tried again.
func (s *Store) Hold(ctx context.Context, siteID, environment string, hold time.Duration) error {
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE site_tiles SET lease_until = now() + make_interval(secs => $3) WHERE site_id = $1 AND environment = $2`,
		siteID, environment, hold.Seconds()); err != nil {
		return fmt.Errorf("holding a site tile: %w", err)
	}
	return nil
}

// Forget clears an environment's tile whose object at key is gone, so the
// worker draws it again for the release it serves (#2701), with its attempts
// counted afresh. A row that has since recorded another key is left alone.
func (s *Store) Forget(ctx context.Context, siteID, environment, key string) error {
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE site_tiles SET drawn_release = NULL, tile_key = '', attempt_release = NULL, attempts = 0, retry_at = NULL WHERE site_id = $1 AND environment = $2 AND tile_key = $3`,
		siteID, environment, key); err != nil {
		return fmt.Errorf("forgetting a site tile: %w", err)
	}
	return nil
}

// Tiles are the stored tiles of a site by environment.
func (s *Store) Tiles(ctx context.Context, siteID string) (map[string]Tile, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT environment, drawn_release, tile_key FROM site_tiles WHERE site_id = $1 AND drawn_release IS NOT NULL AND tile_key <> ''`, siteID)
	if err != nil {
		return nil, fmt.Errorf("reading the tiles of a site: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Tile{}
	for rows.Next() {
		var env string
		var t Tile
		if err := rows.Scan(&env, &t.Release, &t.Key); err != nil {
			return nil, fmt.Errorf("reading the tiles of a site: %w", err)
		}
		out[env] = t
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the tiles of a site: %w", err)
	}
	return out, nil
}
