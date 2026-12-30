package sitestore

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// maxRenderBytes bounds one part of a render read back.
const maxRenderBytes = 512 << 20

// renderGrace is how long a render no environment serves is kept: a replica may
// still be answering from it, and a move being decided may be about to serve it.
const renderGrace = 10 * time.Minute

// Render is one render of a release with an environment's content (#2955).
type Render struct {
	ID, SiteID     string
	Records, Pages int
	Files          []site.File
	// State is what the next render starts from, as its writer encodes it.
	State any
}

// ContentEnvironment is an environment whose pages may come from content.
type ContentEnvironment struct {
	SiteID, Site, Name string
	Release            int
	RenderID, Stamp    string
	// Next is when its records next change by the clock, as last kept.
	Next *time.Time
}

// storedFile is a site.File with where it is stored, which its JSON leaves out.
type storedFile struct {
	site.File
	In string `json:"in,omitempty"`
}

// SaveRender stores a render.
func (s *Store) SaveRender(ctx context.Context, r Render) error {
	rows := make([]storedFile, len(r.Files))
	for i, f := range r.Files {
		rows[i] = storedFile{File: f, In: f.StoredIn}
	}
	files, err := packed(rows)
	if err != nil {
		return err
	}
	state, err := packed(r.State)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO site_renders (id, site_id, records, pages, files, state) VALUES ($1, $2, $3, $4, $5, $6)`,
		r.ID, r.SiteID, r.Records, r.Pages, files, state); err != nil {
		return fmt.Errorf("save render: %w", err)
	}
	return nil
}

// RenderFiles is what a render serves.
func (s *Store) RenderFiles(ctx context.Context, id string) ([]site.File, error) {
	var data []byte
	if err := s.db.QueryRowContext(ctx, `SELECT files FROM site_renders WHERE id = $1`, id).Scan(&data); err != nil {
		return nil, fmt.Errorf("read render: %w", err)
	}
	return filesOf(data)
}

// ServedRender is what an environment serves of release rendered with its
// content, false when it serves the release's own output or another release.
func (s *Store) ServedRender(ctx context.Context, siteID, environment string, release int) ([]site.File, bool, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT n.files FROM site_environments e JOIN site_renders n ON n.id = e.render_id
		 WHERE e.site_id = $1 AND e.name = $2 AND e.release_number = $3`, siteID, environment, release).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read served render: %w", err)
	}
	files, err := filesOf(data)
	return files, err == nil, err
}

func filesOf(data []byte) ([]site.File, error) {
	var rows []storedFile
	if err := unpacked(data, &rows); err != nil {
		return nil, err
	}
	out := make([]site.File, len(rows))
	for i, f := range rows {
		out[i] = f.File
		out[i].StoredIn = f.In
	}
	return out, nil
}

// RenderState reads a render's files, and its state into state; false for one
// that is gone.
func (s *Store) RenderState(ctx context.Context, id string, state any) ([]site.File, bool, error) {
	var files, data []byte
	err := s.db.QueryRowContext(ctx, `SELECT files, state FROM site_renders WHERE id = $1`, id).Scan(&files, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read render: %w", err)
	}
	if err := unpacked(data, state); err != nil {
		return nil, false, err
	}
	out, err := filesOf(files)
	return out, err == nil, err
}

// ContentEnvironments are the environments that serve a release of a site with
// a content folder, and the ones still serving a render of one.
func (s *Store) ContentEnvironments(ctx context.Context) ([]ContentEnvironment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.site_id, s.name, e.name, e.release_number, COALESCE(e.render_id, ''), e.content_stamp, e.content_next_at
		  FROM site_environments e JOIN sites s ON s.id = e.site_id
		 WHERE e.release_number IS NOT NULL
		   AND (e.render_id IS NOT NULL OR e.content_stamp <> ''
		        OR `+servesContent+`)
		 ORDER BY e.site_id, e.position, e.name`)
	if err != nil {
		return nil, fmt.Errorf("list content environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ContentEnvironment{}
	for rows.Next() {
		var e ContentEnvironment
		var next sql.NullTime
		if err := rows.Scan(&e.SiteID, &e.Site, &e.Name, &e.Release, &e.RenderID, &e.Stamp, &next); err != nil {
			return nil, fmt.Errorf("read content environment: %w", err)
		}
		e.Next = timePtr(next)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list content environments: %w", err)
	}
	return out, nil
}

// SetRender makes an environment serve a render of the release it serves, and
// reports false when it moved to another meanwhile. A render that hid a record
// forgets the environment's tile, which may picture it (#3253).
func (s *Store) SetRender(ctx context.Context, e ContentEnvironment, r site.Rendering) (bool, error) {
	failures, err := encodeFailures(r.Failures)
	if err != nil {
		return false, err
	}
	var moved bool
	err = s.db.QueryRowContext(ctx, `
		WITH moved AS (
			UPDATE site_environments SET render_id = NULLIF($4, ''), content_stamp = $5, content_failures = `+failuresSince+`,
			       content_rendered_at = CASE WHEN $4 = '' THEN NULL WHEN render_id IS DISTINCT FROM $4 THEN NOW() ELSE content_rendered_at END,
			       content_next_at = $8
			 WHERE site_id = $1 AND name = $2 AND release_number = $3 AND COALESCE(render_id, '') = $6
			RETURNING site_id, name),
		untiled AS (
			UPDATE site_tiles t SET drawn_release = NULL, tile_key = '', attempt_release = NULL, attempts = 0, retry_at = NULL
			  FROM moved m WHERE $9 AND t.site_id = m.site_id AND t.environment = m.name)
		SELECT EXISTS (SELECT 1 FROM moved)`,
		e.SiteID, e.Name, e.Release, r.ID, r.Stamp, e.RenderID, failures, timeArg(r.Next), r.Hid).Scan(&moved)
	if err != nil {
		return false, fmt.Errorf("serve render: %w", err)
	}
	return moved, nil
}

// SetContentNext keeps when an environment's records next change by the clock,
// where that alone has moved.
func (s *Store) SetContentNext(ctx context.Context, e ContentEnvironment, next *time.Time) error {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE site_environments SET content_next_at = $3 WHERE site_id = $1 AND name = $2 AND content_stamp = $4`,
		e.SiteID, e.Name, timeArg(next), e.Stamp); err != nil {
		return fmt.Errorf("keep when content changes: %w", err)
	}
	return nil
}

func timeArg(t *time.Time) sql.NullTime {
	if t == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *t, Valid: true}
}

// Now is the database's clock, the one every replica reads a file's times on.
func (s *Store) Now(ctx context.Context) (time.Time, error) {
	var at time.Time
	if err := s.db.QueryRowContext(ctx, `SELECT now()`).Scan(&at); err != nil {
		return time.Time{}, fmt.Errorf("read the clock: %w", err)
	}
	return at, nil
}

// failuresSince is the failures an UPDATE of site_environments is given as $7,
// each with when its record first failed.
const failuresSince = `(SELECT COALESCE(jsonb_agg(n.f || jsonb_build_object('since', COALESCE(
	           (SELECT o->'since' FROM jsonb_array_elements(content_failures) o WHERE o->>'record' = n.f->>'record' LIMIT 1), to_jsonb(NOW()))) ORDER BY n.i), '[]')
	    FROM jsonb_array_elements($7::jsonb) WITH ORDINALITY n(f, i))`

func encodeFailures(in []site.ContentFailure) ([]byte, error) {
	if in == nil {
		in = []site.ContentFailure{}
	}
	out, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("encode content failures: %w", err)
	}
	return out, nil
}

// ExpireRenders deletes the renders no environment has served for a while, and
// is the sites they were of.
func (s *Store) ExpireRenders(ctx context.Context) ([]string, error) {
	const unserved = ` AND NOT EXISTS (SELECT 1 FROM site_environments e WHERE e.render_id = site_renders.id)`
	grace := renderGrace.Seconds()
	if _, err := s.db.ExecContext(ctx, `
		UPDATE site_renders SET retired_at = NOW()
		 WHERE retired_at IS NULL AND created_at < NOW() - make_interval(secs => $1)`+unserved, grace); err != nil {
		return nil, fmt.Errorf("retire renders: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		WITH gone AS (
			DELETE FROM site_renders WHERE retired_at < NOW() - make_interval(secs => $1)`+unserved+` RETURNING site_id)
		SELECT DISTINCT site_id FROM gone`, grace)
	if err != nil {
		return nil, fmt.Errorf("expire renders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("expire renders: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("expire renders: %w", err)
	}
	return out, nil
}

// RenderedFiles are the files every render of a site serves.
func (s *Store) RenderedFiles(ctx context.Context, siteID string) ([]site.File, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT files FROM site_renders WHERE site_id = $1`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list renders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.File{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("list renders: %w", err)
		}
		files, err := filesOf(data)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list renders: %w", err)
	}
	return out, nil
}

// ContentFile is a managed resource directly in a folder directly under a
// content folder.
type ContentFile struct {
	Collection, Name, Key string
	Size                  int64
	// Stamp differs whenever the file's content does.
	Stamp string
	// Hidden is a file outside the times it is shown between (#3253), and
	// Until when a file that is shown stops being. Next is when either
	// changes, and At the database's clock as they were read.
	Hidden      bool
	Until, Next *time.Time
	At          time.Time
}

// shownBetween reads a file's times against the clock.
func (f *ContentFile) shownBetween(from, until *time.Time) {
	switch {
	case from != nil && from.After(f.At):
		f.Hidden, f.Next = true, from
	case until != nil && !until.After(f.At):
		f.Hidden = true
	default:
		f.Until, f.Next = until, until
	}
}

// ContentFiles are the files a content folder holds that may be records, the
// hidden ones marked.
func (s *Store) ContentFiles(ctx context.Context, m site.Mount) ([]ContentFile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(path, length($3) + 2), filename, s3_key, size_bytes, updated_at, visible_from, visible_until, now() FROM resources
		 WHERE scope = $1 AND COALESCE(scope_id, '') = $2 AND starts_with(path, $3 || '/') AND strpos(substr(path, length($3) + 2), '/') = 0
		 ORDER BY path, filename`, m.Scope, m.ScopeID, m.Folder)
	if err != nil {
		return nil, fmt.Errorf("list content: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ContentFile{}
	for rows.Next() {
		var f ContentFile
		var at time.Time
		var from, until sql.NullTime
		if err := rows.Scan(&f.Collection, &f.Name, &f.Key, &f.Size, &at, &from, &until, &f.At); err != nil {
			return nil, fmt.Errorf("read content: %w", err)
		}
		f.shownBetween(timePtr(from), timePtr(until))
		f.Stamp = fmt.Sprintf("%s %d", f.Key, at.UnixNano())
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list content: %w", err)
	}
	return out, nil
}

func packed(v any) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(v); err != nil {
		return nil, fmt.Errorf("encode render: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("encode render: %w", err)
	}
	return buf.Bytes(), nil
}

func unpacked(data []byte, v any) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode render: %w", err)
	}
	if err := json.NewDecoder(io.LimitReader(zr, maxRenderBytes)).Decode(v); err != nil {
		return fmt.Errorf("decode render: %w", err)
	}
	return nil
}
