package threads

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/archivedwork"
)

// Taking back a status change (#2532), a request to confirm that feedback is
// fixed, and a yes to one (#3306). The person who changed a thread's
// status may undo it for StatusUndoWindow, and only until someone else adds
// an event to the thread. Undo restores the status the change replaced and
// removes the line it wrote, so the thread reads as if the change never
// happened; the audit log keeps both. After that, a change is reverted by
// picking the earlier status, which writes a line of its own.

// StatusUndoWindow is how long after a status change its author may undo it.
const StatusUndoWindow = 10 * time.Minute

// Errors an undo refuses with.
var (
	// ErrUndoNotStatus is an event of another kind. A no to such a request
	// opened the thread again, so it is one of them.
	ErrUndoNotStatus = errors.New("only a status change, a request to confirm it is fixed, and a yes to one can be undone")
	// ErrUndoNotAuthor is a caller who did not make the change.
	ErrUndoNotAuthor = errors.New("only the person who changed the status can undo it")
	// ErrUndoExpired is a change older than StatusUndoWindow.
	ErrUndoExpired = errors.New("a status change can be undone for 10 minutes; pick the earlier status instead")
	// ErrUndoSuperseded is a change someone else has added to the thread
	// since, or one a later change replaced.
	ErrUndoSuperseded = errors.New("the thread changed since; pick the earlier status instead")
)

// StatusUndoer takes back a status change. The PostgreSQL thread store
// implements it; it is apart from ThreadStore so the stores that never undo
// need not.
type StatusUndoer interface {
	// UndoStatusChange restores what the event replaced and removes the
	// event, returning the thread's status.
	UndoStatusChange(ctx context.Context, u StatusUndo) (string, error)
}

// StatusUndo names the change to undo and who asks.
type StatusUndo struct {
	ThreadID   string
	EventID    string
	ActorID    string
	ActorEmail string
	// Now is when the undo is asked, which the window is measured to.
	Now time.Time
}

// UndoStatusChange undoes a status change in one transaction: the event and
// the thread are locked, every condition is checked against what is stored,
// and the status is restored and the event deleted together.
func (s *postgresThreadStore) UndoStatusChange(ctx context.Context, u StatusUndo) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf(errBeginTx, err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success
	if err := archivedwork.Thread(ctx, tx, u.ThreadID); err != nil {
		return "", err
	}

	var e storedChange
	err = tx.QueryRowContext(ctx, `
		SELECT event_type, author_id, author_email, created_at, metadata FROM portal_thread_events
		 WHERE thread_id = $1 AND id = $2 FOR UPDATE`, u.ThreadID, u.EventID,
	).Scan(&e.kind, &e.authorID, &e.authorEmail, &e.created, &e.metadata)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrEventNotFound
	}
	if err != nil {
		return "", fmt.Errorf("loading the status change: %w", err)
	}
	change, err := undoable(e, u)
	if err != nil {
		return "", err
	}
	status, err := undoStillCurrent(ctx, tx, u, e, change)
	if err != nil {
		return "", err
	}
	if err := putBack(ctx, tx, u.ThreadID, e.kind, change.OldStatus); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM portal_thread_events WHERE thread_id = $1 AND id = $2`, u.ThreadID, u.EventID); err != nil {
		return "", fmt.Errorf("removing the status change: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf(errCommitTx, err)
	}
	return change.before(e.kind, status), nil
}

// putBack writes what an event of kind replaced: the validation of an earlier
// request, or the status old.
func putBack(ctx context.Context, tx *sql.Tx, threadID, kind, old string) error {
	var err error
	switch kind {
	case EventTypeValidationRequest:
		// What the author had said to an earlier request stands again.
		_, err = tx.ExecContext(ctx, `
			UPDATE portal_threads SET updated_at = NOW(), validation_state = COALESCE((
			       SELECT e.metadata->>'result' FROM portal_thread_events e
			        WHERE e.thread_id = $1 AND e.event_type = $2 ORDER BY e.created_at DESC, e.id DESC LIMIT 1), $3)
			 WHERE id = $1`, threadID, EventTypeValidationResult, ValidationStateNone)
	case EventTypeValidationResult:
		_, err = tx.ExecContext(ctx,
			`UPDATE portal_threads SET validation_state = $2, updated_at = NOW() WHERE id = $1`, threadID, ValidationStatePending)
	default:
		_, err = tx.ExecContext(ctx,
			`UPDATE portal_threads SET status = $2, updated_at = NOW() WHERE id = $1`, threadID, old)
	}
	if err != nil {
		return fmt.Errorf("restoring what was before: %w", err)
	}
	return nil
}

// statusChange is what the event's metadata records: the two statuses of a
// status change, or what was answered to a request.
type statusChange struct {
	OldStatus string `json:"old_status"`
	NewStatus string `json:"new_status"`
	Result    string `json:"result"`
}

// made reports whether the thread still is as the event left it.
func (c statusChange) made(kind, status, validation string) bool {
	switch kind {
	case EventTypeValidationRequest:
		return validation == ValidationStatePending
	case EventTypeValidationResult:
		return validation == ValidationStateValidated
	default:
		return status == c.NewStatus
	}
}

// before is the thread's status once the event is gone: a request and its answer
// leave the status as it is.
func (c statusChange) before(kind, status string) string {
	if kind == EventTypeValidationRequest || kind == EventTypeValidationResult {
		return status
	}
	return c.OldStatus
}

// storedChange is the event an undo names, as it is stored.
type storedChange struct {
	kind, authorID, authorEmail string
	created                     time.Time
	metadata                    []byte
}

// undoable checks the event alone: one that can be undone, by the caller,
// within the window, saying what it replaced.
func undoable(e storedChange, u StatusUndo) (statusChange, error) {
	var c statusChange
	switch e.kind {
	case EventTypeStatusChange, EventTypeResolution, EventTypeValidationRequest, EventTypeValidationResult:
	default:
		return c, ErrUndoNotStatus
	}
	if !sameActor(e.authorID, e.authorEmail, u.ActorID, u.ActorEmail) {
		return c, ErrUndoNotAuthor
	}
	if u.Now.Sub(e.created) > StatusUndoWindow {
		return c, ErrUndoExpired
	}
	if e.kind == EventTypeValidationRequest {
		return c, nil
	}
	err := json.Unmarshal(e.metadata, &c)
	known := ValidThreadStatus(c.OldStatus)
	if e.kind == EventTypeValidationResult {
		known = c.Result == ValidationStateValidated
	}
	if err != nil || !known {
		return c, ErrUndoNotStatus
	}
	return c, nil
}

// undoStillCurrent checks the thread: it still is as the event left it, and
// nobody else has added an event since. It returns the thread's status.
func undoStillCurrent(ctx context.Context, tx *sql.Tx, u StatusUndo, e storedChange, c statusChange) (string, error) {
	var status, validation string
	var later bool
	err := tx.QueryRowContext(ctx, `
		SELECT t.status, t.validation_state, EXISTS (
		  SELECT 1 FROM portal_thread_events e
		   WHERE e.thread_id = t.id AND e.id <> $2
		     AND (e.created_at, e.id) > ($3, $2)
		     AND NOT ((e.author_id <> '' AND e.author_id = $4) OR (e.author_email <> '' AND LOWER(e.author_email) = LOWER($5))))
		  FROM portal_threads t WHERE t.id = $1 AND t.deleted_at IS NULL FOR UPDATE OF t`,
		u.ThreadID, u.EventID, e.created, u.ActorID, u.ActorEmail,
	).Scan(&status, &validation, &later)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrEventNotFound
	}
	if err != nil {
		return "", fmt.Errorf("loading the thread: %w", err)
	}
	if later || !c.made(e.kind, status, validation) {
		return "", ErrUndoSuperseded
	}
	return status, nil
}

// sameActor reports whether the caller is the event's author, by the id
// they signed in with or their address.
func sameActor(authorID, authorEmail, actorID, actorEmail string) bool {
	if authorID != "" && authorID == actorID {
		return true
	}
	return authorEmail != "" && strings.EqualFold(authorEmail, actorEmail)
}
