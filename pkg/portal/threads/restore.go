package threads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/archivedwork"
)

// MaxMessage is the most characters a message holds (#3731), wherever it is
// written: in the portal, through its API or by an agent. A message stored
// before there was a limit stays as it is.
const MaxMessage = 20_000

// ErrRestoreChanged refuses to restore what somebody restored, or deleted
// again, since.
var ErrRestoreChanged = errors.New("it was changed since it was deleted")

// Restorer brings back a deleted thread or message (#3307, #3308). The
// PostgreSQL thread store implements it; it is apart from ThreadStore so the
// stores that never restore need not. Who may, and for how long, is the
// caller's to decide.
type Restorer interface {
	// RestoreThread brings back a thread that was deleted whole.
	RestoreThread(ctx context.Context, threadID string) error
	// RestoreEvent brings back a message deletedBy deleted, and the thread
	// that was deleted with it.
	RestoreEvent(ctx context.Context, threadID, eventID, deletedBy string) error
}

var _ Restorer = (*postgresThreadStore)(nil)

// RestoreThread brings back a deleted thread.
func (s *postgresThreadStore) RestoreThread(ctx context.Context, threadID string) error {
	return s.restoring(ctx, threadID, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `UPDATE portal_threads SET deleted_at = NULL WHERE id = $1 AND deleted_at IS NOT NULL`, threadID)
	})
}

// RestoreEvent brings back a deleted message. A thread deleted with its lone
// message carries the message's own time; one deleted at another time stays
// deleted, and the message with it.
func (s *postgresThreadStore) RestoreEvent(ctx context.Context, threadID, eventID, deletedBy string) error {
	return s.restoring(ctx, threadID, func(tx *sql.Tx) (sql.Result, error) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE portal_threads t SET deleted_at = NULL FROM portal_thread_events e
			 WHERE t.id = $1 AND e.thread_id = t.id AND e.id = $2 AND e.deleted_at = t.deleted_at AND LOWER(e.deleted_by) = LOWER($3)`,
			threadID, eventID, deletedBy); err != nil {
			return nil, fmt.Errorf("restoring the message's thread: %w", err)
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE portal_thread_events e SET deleted_at = NULL, deleted_by = '' FROM portal_threads t
			 WHERE t.id = $1 AND t.deleted_at IS NULL AND e.thread_id = t.id AND e.id = $2
			   AND e.deleted_at IS NOT NULL AND LOWER(e.deleted_by) = LOWER($3)`, threadID, eventID, deletedBy)
		if err != nil {
			return nil, fmt.Errorf("restoring the message: %w", err)
		}
		return res, answeredTx(ctx, tx, threadID, eventID)
	})
}

// restoring runs one restore in a transaction and refuses one that found
// nothing to restore.
func (s *postgresThreadStore) restoring(ctx context.Context, threadID string, restore func(*sql.Tx) (sql.Result, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(errBeginTx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := archivedwork.Thread(ctx, tx, threadID); err != nil {
		return err
	}
	res, err := restore(tx)
	if err != nil {
		return fmt.Errorf("restoring: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf(errRowsAffected, err)
	}
	if n == 0 {
		return ErrRestoreChanged
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf(errCommitTx, err)
	}
	return nil
}

// answeredTx makes an open thread Answered when eventID is a reply by someone
// other than its author (#3307). A thread somebody must close stays open, and
// on the lists, until it is closed. A topic is answered by the reply its people
// mark, and is open or closed.
func answeredTx(ctx context.Context, tx *sql.Tx, threadID, eventID string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE portal_threads t SET status = $3 FROM portal_thread_events e
		 WHERE t.id = $1 AND t.status = $4 AND NOT t.requires_resolution AND t.target_type <> '`+targetTypeProject+`'
		   AND e.id = $2 AND e.event_type = $5 AND e.deleted_at IS NULL AND e.author_id <> t.author_id
		   AND (e.author_email = '' OR LOWER(e.author_email) <> LOWER(t.author_email))`,
		threadID, eventID, ThreadStatusAnswered, ThreadStatusOpen, EventTypeComment); err != nil {
		return fmt.Errorf("marking the thread answered: %w", err)
	}
	return nil
}

// unansweredTx opens a thread again when the reply that answered it is gone
// and nobody chose its status.
func unansweredTx(ctx context.Context, tx *sql.Tx, threadID string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE portal_threads t SET status = $2
		 WHERE t.id = $1 AND t.status = $3 AND NOT EXISTS (
		       SELECT 1 FROM portal_thread_events e WHERE e.thread_id = t.id AND (e.event_type = $4
		          OR (e.event_type = $5 AND e.deleted_at IS NULL AND e.author_id <> t.author_id
		              AND (e.author_email = '' OR LOWER(e.author_email) <> LOWER(t.author_email)))))`,
		threadID, ThreadStatusOpen, ThreadStatusAnswered, EventTypeStatusChange, EventTypeComment); err != nil {
		return fmt.Errorf("opening the thread again: %w", err)
	}
	return nil
}
