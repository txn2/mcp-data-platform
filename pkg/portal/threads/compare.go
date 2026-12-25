package threads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Reader is who changes a thread, and After the newest of its events they have
// read.
type Reader struct {
	After, ID, Email string
}

// Comparing is a store that can refuse a change made without knowing what
// somebody else did in the thread first (#3306). The PostgreSQL store is one.
type Comparing interface {
	// ReadUpTo is the store whose AppendEvent, UpdateThread and
	// RequestValidation answer an *OvertakenError, and write nothing, when
	// somebody other than r wrote in the thread after r.After. It compares
	// under the lock the change is made in, so of two people who read the
	// same event only one writes. Without After, or with one the thread does
	// not hold, there is nothing to compare with.
	ReadUpTo(r Reader) ThreadStore
}

// OvertakenError is a change refused because somebody else wrote first.
type OvertakenError struct {
	// Last is what they wrote last.
	Last ThreadEvent
	// Newest is the id of the thread's newest event, and Status the thread's.
	Newest, Status string
}

// Error implements error.
func (*OvertakenError) Error() string {
	return "somebody else wrote in this thread first; nothing of yours was saved"
}

// ReadUpTo implements Comparing.
func (s *postgresThreadStore) ReadUpTo(r Reader) ThreadStore {
	return &postgresThreadStore{db: s.db, reader: r}
}

// compareTx locks the thread for a change and refuses it when somebody else
// wrote since the reader read it.
func (s *postgresThreadStore) compareTx(ctx context.Context, tx *sql.Tx, threadID string) error {
	if s.reader.After == "" {
		return nil
	}
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM portal_threads WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, threadID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the change itself says that there is no such thread
	}
	if err != nil {
		return fmt.Errorf("locking a thread to compare it: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+eventSelectColumns+` FROM portal_thread_events WHERE thread_id = $1 ORDER BY created_at ASC, id ASC`, threadID)
	if err != nil {
		return fmt.Errorf("querying what was written since: %w", err)
	}
	events, err := eventsIn(rows)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(events, func(e ThreadEvent) bool { return e.ID == s.reader.After })
	if at < 0 {
		return nil
	}
	if last := s.reader.writtenByOthers(events[at+1:]); last != nil {
		return &OvertakenError{Last: *last, Newest: events[len(events)-1].ID, Status: status}
	}
	return nil
}

// writtenByOthers is the newest of events that somebody other than r wrote,
// one with words before one without, or nil.
func (r Reader) writtenByOthers(events []ThreadEvent) *ThreadEvent {
	var last *ThreadEvent
	for i := range events {
		e := &events[i]
		mine := e.AuthorID == r.ID || (r.Email != "" && strings.EqualFold(e.AuthorEmail, r.Email))
		if !mine && e.DeletedAt == nil && (last == nil || e.Body != "" || last.Body == "") {
			last = e
		}
	}
	return last
}
