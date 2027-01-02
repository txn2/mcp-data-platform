package discussion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// uploadsKept is how long a file attached and never posted is kept.
const uploadsKept = 24 * time.Hour

const oldUploadsSQL = `SELECT resource_id FROM portal_thread_uploads WHERE uploaded_at < $1 ORDER BY uploaded_at LIMIT 1000`

// Sweep deletes the files that were attached and not posted for a day, and
// answers how many. It runs on one replica at a time, under the retention
// sweeps' lock.
func (s *Service) Sweep(ctx context.Context) (int64, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, oldUploadsSQL, time.Now().Add(-uploadsKept))
	if err != nil {
		return 0, fmt.Errorf("listing the files nobody posted: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("reading a file nobody posted: %w", err)
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, fmt.Errorf("listing the files nobody posted: %w", err)
	}
	var gone int64
	var failed []error
	for _, id := range ids {
		deleted, err := s.sweepOne(ctx, id)
		if err != nil {
			slog.WarnContext(ctx, "deleting a file nobody posted failed", "resource_id", logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
			failed = append(failed, err)
		}
		if deleted {
			gone++
		}
	}
	if len(failed) > 0 {
		return gone, fmt.Errorf(notDeleted, errors.Join(failed...))
	}
	return gone, nil
}

// notDeleted wraps what stopped a file nobody posted from being deleted.
const notDeleted = "deleting a file nobody posted: %w"

// sweepOne deletes one file while holding its row, so a comment posted with it
// at the same moment waits. A file that was posted, or that somebody moved out
// of the discussions, is kept.
func (s *Service) sweepOne(ctx context.Context, id string) (deleted bool, err error) {
	tx, err := s.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf(notDeleted, err)
	}
	defer func() { _ = tx.Rollback() }()
	var posted bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM portal_thread_files f WHERE f.resource_id = u.resource_id)
			OR EXISTS (SELECT 1 FROM chat_files f WHERE f.resource_id = u.resource_id)
		FROM portal_thread_uploads u WHERE u.resource_id = $1 FOR UPDATE OF u`, id).Scan(&posted)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf(notDeleted, err)
	}
	var res *resource.Resource
	if !posted {
		if res, deleted, err = s.remove(ctx, id); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM portal_thread_uploads WHERE resource_id = $1`, id); err != nil {
		return false, fmt.Errorf(notDeleted, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf(notDeleted, err)
	}
	if deleted {
		s.told(ctx, res)
	}
	return deleted, nil
}

// remove deletes for good a file nobody posted, and answers it: none when it is
// gone already, or was moved out of the discussions, which keeps it.
func (s *Service) remove(ctx context.Context, id string) (res *resource.Resource, removed bool, err error) {
	res, err = s.files.Store.Get(ctx, id)
	if resource.IsNotFound(err) || err == nil && !libscope.InConversation(string(res.Scope), res.Path) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading a file nobody posted: %w", err)
	}
	if err := resource.DeleteResource(ctx, s.files, res); err != nil {
		return nil, false, fmt.Errorf(notDeleted, err)
	}
	return res, true, nil
}

// told takes a deleted file out of the MCP resource list and from under the
// tables registered over it.
func (s *Service) told(ctx context.Context, res *resource.Resource) {
	if s.files.OnDelete != nil {
		s.files.OnDelete(res.URI)
	}
	if s.files.OnDeleteID != nil {
		s.files.OnDeleteID(ctx, res.ID)
	}
}
