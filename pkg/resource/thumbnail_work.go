package resource

import (
	"context"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/thumbdue/filetiles"
)

// ThumbnailWork is what the renderer asks of the resource store (#1787): the
// files it owes a tile, and where it records what it drew or why it could not.
// The PostgreSQL store implements it; a deployment without a database renders
// nothing.
type ThumbnailWork interface {
	SweepThumbnailWork(ctx context.Context, renderer int) (int64, error)
	ClearThumbnailWork(ctx context.Context, renderer int, limit int) (int64, error)
	ClaimThumbnailWork(ctx context.Context, renderer int, lease time.Duration, limit int) ([]Resource, error)
	HoldThumbnailWork(ctx context.Context, id string, hold time.Duration, attempts int) error
	RecordThumbnailFailure(ctx context.Context, id, reason string, at time.Time) error
	SetThumbnail(ctx context.Context, id string, t ThumbnailCapture) error
}

var _ ThumbnailWork = (*postgresStore)(nil)

// goneError is a thumbnail write to a resource row that no longer exists: the
// file was deleted after the renderer claimed it, so no tile is owed (#2367).
// It reads "resource not found: <id>", as the store's error always did, and
// matches ErrNoSuchResource under errors.Is.
type goneError struct{ id string }

func (e goneError) Error() string { return "resource not found: " + e.id }

func (goneError) Unwrap() error { return ErrNoSuchResource }

// ThumbnailBacklog counts the resources the renderer owes a tile: the ones no
// replica holds, and the ones held now or held back after an attempt that did
// not finish.
func (s *postgresStore) ThumbnailBacklog(ctx context.Context, renderer int) (pending, waiting int64, err error) {
	query, args := filetiles.Backlog(renderer)
	// #nosec G701 -- a constant statement; every value is bound
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&pending, &waiting); err != nil {
		return 0, 0, fmt.Errorf("counting thumbnail work: %w", err)
	}
	return pending, waiting, nil
}

// SweepThumbnailWork marks every resource due once per owed rule (#2084):
// at the first start after the rule changed, so a file the old rule passed
// over is read under the new one. It returns how many it marked.
func (s *postgresStore) SweepThumbnailWork(ctx context.Context, renderer int) (int64, error) {
	return filetiles.Sweep(ctx, s.db, renderer)
}

// ClearThumbnailWork takes up to limit due resources the renderer owes
// nothing out of the due set and returns how many (#2084).
func (s *postgresStore) ClearThumbnailWork(ctx context.Context, renderer, limit int) (int64, error) {
	query, args := filetiles.Clear(renderer, limit)
	res, err := s.db.ExecContext(ctx, query, args...) // #nosec G701 -- a constant statement; every value is bound
	if err != nil {
		return 0, fmt.Errorf("clearing thumbnail work: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ClaimThumbnailWork leases up to limit resources the renderer owes a tile
// for lease and returns them, each charged one attempt (#1868). Recording a
// failure, or ending the claim with HoldThumbnailWork, releases the lease; it
// lapses on its own if the replica that took it dies mid-render, with the
// attempt still charged.
func (s *postgresStore) ClaimThumbnailWork(ctx context.Context, renderer int, lease time.Duration, limit int) ([]Resource, error) {
	if limit <= 0 {
		return nil, nil
	}
	query, args := filetiles.Claim(selectColumns, renderer, lease, limit)
	rows, err := s.db.QueryContext(ctx, query, args...) // #nosec G701 -- a constant statement; every value is bound
	if err != nil {
		return nil, fmt.Errorf("claiming thumbnail work: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only cursor

	var out []Resource
	for rows.Next() {
		var r Resource
		var sc resourceScan
		if err := rows.Scan(append(sc.dest(&r), &r.ThumbnailAttempts)...); err != nil {
			return nil, fmt.Errorf("scanning claimed resource: %w", err)
		}
		sc.finish(&r)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading claimed resources: %w", err)
	}
	return out, nil
}

// holdThumbnailWorkQuery ends a claim: the file stays out of the claim until
// the hold passes, when it comes due again, with the attempts counted against
// it.
const holdThumbnailWorkQuery = `UPDATE resources
	SET thumbnail_claimed_until = now() + make_interval(secs => $1),
	    thumbnail_due_at = now() + make_interval(secs => $1),
	    thumbnail_attempts = $2
	WHERE id = $3`

// HoldThumbnailWork ends the renderer's claim on the file (#1868): it is not
// claimed again until hold has passed, and attempts is the count it carries
// into the next claim. A drawn file is released with no hold and no attempts;
// an attempt that could not finish is held back and keeps its count; a file
// claimed and never tried gets its attempt back.
func (s *postgresStore) HoldThumbnailWork(ctx context.Context, id string, hold time.Duration, attempts int) error {
	if _, err := s.db.ExecContext(ctx, holdThumbnailWorkQuery, hold.Seconds(), attempts, id); err != nil {
		return fmt.Errorf("holding thumbnail work: %w", err)
	}
	return nil
}

// recordThumbnailFailureQuery records a failure, ends the lease and clears
// the attempts that led to it.
const recordThumbnailFailureQuery = `UPDATE resources
	SET thumbnail_failure = $1, thumbnail_failed_at = $2, thumbnail_claimed_until = NULL,
	    thumbnail_attempts = 0
	WHERE id = $3`

// RecordThumbnailFailure records that the renderer could not draw the file as
// it stood at at, and why, and ends the lease. It holds until the file changes
// or the tile is asked for again.
func (s *postgresStore) RecordThumbnailFailure(ctx context.Context, id, reason string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, recordThumbnailFailureQuery, reason, at, id)
	if err != nil {
		return fmt.Errorf("recording thumbnail failure: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return goneError{id: id}
	}
	return nil
}
