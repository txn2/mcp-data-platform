// Package siteupload receives the files of a release one at a time (#3383):
// what a set of files would change is said before one is sent, a file that
// arrived is kept, and an upload that was cut off sends only the rest.
package siteupload

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// kept is how long a file that no release came of is held.
	kept = 24 * time.Hour
	// parallel is how many files are read at once.
	parallel = 8
)

// Service receives uploads.
type Service struct {
	Sites *sitesvc.Service
	DB    *sql.DB
}

func notRead(err error) error { return fmt.Errorf("reading the files of an upload: %w", err) }

func notRecorded(err error) error { return fmt.Errorf("recording a file of an upload: %w", err) }

// here are the files that arrived and are still held, with their sizes.
func (s *Service) here(ctx context.Context, siteID string) (map[string]int64, error) {
	here, _, err := s.sizes(ctx, `SELECT sha256, size, created_at FROM site_upload_files WHERE site_id = $1 AND arrived AND created_at > NOW() - make_interval(secs => $2)`, siteID, kept.Seconds())
	return here, err
}

// hold is here for a publish of files: those it needs are kept another day, so
// none is dropped while it reads them. It answers when that was, zero for none.
func (s *Service) hold(ctx context.Context, siteID string, files []File) (map[string]int64, time.Time, error) {
	return s.sizes(ctx, `
		WITH named AS (SELECT sha256 FROM site_upload_files WHERE site_id = $1 AND arrived AND sha256 = ANY($2) ORDER BY sha256 FOR UPDATE)
		UPDATE site_upload_files f SET created_at = NOW() FROM named WHERE f.site_id = $1 AND f.sha256 = named.sha256
		RETURNING f.sha256, f.size, f.created_at`, siteID, pq.Array(digests(files)))
}

func digests(files []File) []string {
	sums := make([]string, 0, len(files))
	for _, f := range files {
		sums = append(sums, f.SHA256)
	}
	return sums
}

func (s *Service) sizes(ctx context.Context, query string, args ...any) (out map[string]int64, last time.Time, err error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, last, notRead(err)
	}
	defer func() { _ = rows.Close() }()
	out = map[string]int64{}
	for rows.Next() {
		var sum string
		var size int64
		var at time.Time
		if err := rows.Scan(&sum, &size, &at); err != nil {
			return nil, last, notRead(err)
		}
		out[sum] = size
		if at.After(last) {
			last = at
		}
	}
	if err := rows.Err(); err != nil {
		return nil, last, notRead(err)
	}
	return out, last, nil
}

// key is where a file that arrived is held, beside the files of releases.
func key(siteID, sum string) string { return "sites/" + siteID + "/uploads/" + sum }

// Put keeps one file. Its content has to be what its digest says. All that a
// site holds this way is bounded by what one release can have.
func (s *Service) Put(ctx context.Context, actor sitesvc.Actor, ref, sum string, body []byte) error {
	st, _, err := s.Sites.PublishTarget(ctx, actor, ref, site.EnvDev)
	if err != nil {
		return err
	}
	if got := sha256.Sum256(body); hex.EncodeToString(got[:]) != sum {
		return &sitesvc.RefusedError{Msg: "The file did not arrive whole. Send it again."}
	}
	if err := s.reserve(ctx, st.ID, sum, len(body)); err != nil {
		return err
	}
	if err := s.Sites.Objects.PutObject(ctx, s.Sites.Bucket, key(st.ID, sum), body, "application/octet-stream"); err != nil {
		_ = s.clear(ctx, oneFile, st.ID, sum)
		return fmt.Errorf("storing a file of an upload: %w", err)
	}
	if _, err := s.DB.ExecContext(ctx, `
		INSERT INTO site_upload_files (site_id, sha256, size, arrived) VALUES ($1, $2, $3, TRUE)
		ON CONFLICT (site_id, sha256) DO UPDATE SET arrived = TRUE`, st.ID, sum, len(body)); err != nil {
		return notRecorded(err)
	}
	return nil
}

// reserve makes room for a file. The uploads of a site are counted one at a
// time, so files sent at the same moment stay within the limit together.
func (s *Service) reserve(ctx context.Context, siteID, sum string, size int) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return notRecorded(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('site_upload_files/' || $1::text, 0))`, siteID); err != nil {
		return notRecorded(err)
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO site_upload_files (site_id, sha256, size)
		SELECT $1, $2, $3::bigint WHERE (SELECT COALESCE(SUM(size), 0) FROM site_upload_files WHERE site_id = $1 AND sha256 <> $2) + $3::bigint <= $4
		ON CONFLICT (site_id, sha256) DO UPDATE SET created_at = NOW()`, siteID, sum, size, s.Sites.Limits().MaxReleaseBytes)
	if err != nil {
		return notRecorded(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return &sitesvc.RefusedError{Msg: "This site holds as many uploaded files as one release can have. Publish them, or try again tomorrow."}
	}
	if err := tx.Commit(); err != nil {
		return notRecorded(err)
	}
	return nil
}

// chosen are the statements that find some held files, and drop one of them
// while it is still among those.
type chosen struct{ find, drop string }

const (
	findFiles = `SELECT site_id, sha256 FROM site_upload_files WHERE `
	dropFile  = `DELETE FROM site_upload_files WHERE `

	isOld       = `created_at <= NOW() - make_interval(secs => $1)`
	isFile      = `site_id = $1 AND sha256 = $2`
	isPublished = `site_id = $1 AND sha256 = ANY($2) AND created_at <= $3`
)

var (
	// expired are the files that are not kept any longer.
	expired   = chosen{findFiles + isOld, dropFile + isOld + ` AND site_id = $2 AND sha256 = $3`}
	oneFile   = chosen{findFiles + isFile, dropFile + isFile + ` AND site_id = $3 AND sha256 = $4`}
	published = chosen{findFiles + isPublished, dropFile + isPublished + ` AND site_id = $4 AND sha256 = $5`}
)

// Expire drops the files that no release was made of, on every site.
func (s *Service) Expire(ctx context.Context) error {
	return s.clear(ctx, expired, kept.Seconds())
}

// clear drops held files. A row goes after its object, so that an object that
// could not be deleted is tried again.
func (s *Service) clear(ctx context.Context, which chosen, args ...any) error {
	rows, err := s.DB.QueryContext(ctx, which.find, args...)
	if err != nil {
		return fmt.Errorf("dropping the files of an upload: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var gone [][2]string
	for rows.Next() {
		var f [2]string
		if err := rows.Scan(&f[0], &f[1]); err != nil {
			return fmt.Errorf("dropping the files of an upload: %w", err)
		}
		gone = append(gone, f)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("dropping the files of an upload: %w", err)
	}
	for _, f := range gone {
		if err := s.drop(ctx, f[0], f[1], which, args); err != nil {
			return fmt.Errorf("dropping a file of an upload: %w", err)
		}
	}
	return nil
}

// drop deletes one file while its row is locked, unless it was sent again or
// is being published since it was chosen.
func (s *Service) drop(ctx context.Context, siteID, sum string, which chosen, args []any) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, which.drop, append(slices.Clone(args), siteID, sum)...)
	if err != nil {
		return fmt.Errorf("delete the row: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil // it is wanted again
	}
	if err := s.Sites.Objects.DeleteObject(ctx, s.Sites.Bucket, key(siteID, sum)); err != nil {
		return fmt.Errorf("delete the object: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// Read gathers the files of a release from what arrived and what dev has
// already, and refuses a set that is not whole. Each content is read once.
// held says for Published when that was.
func (s *Service) Read(ctx context.Context, actor sitesvc.Actor, ref string, files []File) (out []sitesvc.InputFile, held time.Time, err error) {
	if many := s.TooMany(files); many != "" {
		return nil, held, &sitesvc.RefusedError{Msg: many}
	}
	st, env, err := s.Sites.PublishTarget(ctx, actor, ref, site.EnvDev)
	if err != nil {
		return nil, held, err
	}
	list, err := s.now(ctx, actor, st)
	if err != nil {
		return nil, held, err
	}
	here, held, err := s.hold(ctx, st.ID, files)
	if err != nil {
		return nil, held, err
	}
	if err := s.compareWith(env, files, list, here).whole(len(files)); err != nil {
		return nil, held, err
	}
	stored := map[string]site.File{}
	for _, f := range list {
		if f.StoredIn == "" {
			stored[f.SHA256] = f
		}
	}
	bodies, err := s.bodies(ctx, st.ID, files, stored)
	if err != nil {
		return nil, held, err
	}
	out = make([]sitesvc.InputFile, len(files))
	for i, f := range files {
		out[i] = sitesvc.InputFile{Path: f.Path, Body: bodies[f.SHA256]}
	}
	return out, held, nil
}

// bodies reads the content of files, by digest, and stops once it is more than
// a release can have.
func (s *Service) bodies(ctx context.Context, siteID string, files []File, stored map[string]site.File) (map[string][]byte, error) {
	sums := digests(files)
	slices.Sort(sums)
	sums = slices.Compact(sums)
	most := s.Sites.Limits().MaxReleaseBytes
	read := make([][]byte, len(sums))
	var total atomic.Int64
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	for i, sum := range sums {
		g.Go(func() error {
			body, err := s.body(gctx, siteID, sum, stored)
			if err != nil {
				return fmt.Errorf("reading a file: %w", err)
			}
			read[i] = body
			if total.Add(int64(len(read[i]))) > most {
				return &sitesvc.RefusedError{Msg: tooMuch(total.Load(), most)}
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, notRead(err)
	}
	out := make(map[string][]byte, len(sums))
	for i, sum := range sums {
		out[sum] = read[i]
	}
	return out, nil
}

func (s *Service) body(ctx context.Context, siteID, sum string, stored map[string]site.File) ([]byte, error) {
	if was, ok := stored[sum]; ok {
		return s.Sites.ReadStored(ctx, siteID, was)
	}
	body, _, err := s.Sites.Objects.GetObject(ctx, s.Sites.Bucket, key(siteID, sum))
	return body, err
}

// Published drops what a release was made of, but for what was sent again or is
// being published once more since held.
func (s *Service) Published(ctx context.Context, siteID string, files []File, held time.Time) error {
	return s.clear(ctx, published, siteID, pq.Array(digests(files)), held)
}
