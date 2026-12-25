// Package epsent keeps, for a form (#3534), which sendings arrived, so that the
// same answers sent twice count once, and the name the form last gave itself,
// which what may not run the form's code shows.
package epsent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
)

const (
	// Kept is how long a sending is recognized. A form's token lasts a day.
	Kept = 48 * time.Hour
	// stalled is how long a sending may run before it is taken for one that
	// ended with its server.
	stalled = 10 * time.Minute
)

// Store keeps sendings and names in PostgreSQL.
type Store struct{ db *sql.DB }

// New is the store over db.
func New(db *sql.DB) *Store { return &Store{db: db} }

// Begin notes that a sending is being answered, and says whether it is new, or
// only has to be stored.
func (s *Store) Begin(ctx context.Context, endpointID, id string) (epform.Sending, error) {
	var out epform.Sending
	var accepted bool
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO form_sends (id, endpoint_id) VALUES ($1, $2)
		ON CONFLICT (id) DO UPDATE SET started_at = NOW(), waiting = FALSE,
		       received_at = CASE WHEN form_sends.accepted THEN form_sends.received_at ELSE NOW() END
		 WHERE NOT form_sends.done AND (form_sends.waiting OR form_sends.started_at < NOW() - make_interval(secs => $3))
		RETURNING accepted, received_at, started_at`, id, endpointID, stalled.Seconds()).Scan(&accepted, &out.Received, &out.Began)
	if err == nil {
		if accepted {
			out.State = epform.SendAccepted
		}
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("noting a form's sending: %w", err)
	}
	out.State, err = s.state(ctx, id)
	return out, err
}

// Known reports whether form_submit accepted a sending, whether it is stored by
// now or not.
func (s *Store) Known(ctx context.Context, id string) (bool, error) {
	var known bool
	err := s.db.QueryRowContext(ctx, `SELECT done OR accepted FROM form_sends WHERE id = $1`, id).Scan(&known)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("reading a form's sending: %w", err)
	}
	return known, nil
}

// state is what became of a sending that is not to be begun.
func (s *Store) state(ctx context.Context, id string) (epform.SendState, error) {
	var done bool
	err := s.db.QueryRowContext(ctx, `SELECT done FROM form_sends WHERE id = $1`, id).Scan(&done)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return epform.SendRunning, nil // forgotten between the two reads: the next try is new
	case err != nil:
		return epform.SendRunning, fmt.Errorf("reading a form's sending: %w", err)
	case done:
		return epform.SendArrived, nil
	}
	return epform.SendRunning, nil
}

// End notes that the try begun at began arrived, or was accepted and not stored,
// or forgets it, so that it can be sent again. It changes nothing once another
// try has begun.
func (s *Store) End(ctx context.Context, id string, began time.Time, as epform.SendState) error {
	query := `DELETE FROM form_sends WHERE id = $1 AND started_at = $2`
	switch as {
	case epform.SendArrived:
		query = `UPDATE form_sends SET done = TRUE WHERE id = $1 AND started_at = $2`
	case epform.SendAccepted:
		query = `UPDATE form_sends SET accepted = TRUE, waiting = TRUE WHERE id = $1 AND started_at = $2`
	}
	if _, err := s.db.ExecContext(ctx, query, id, began); err != nil {
		return fmt.Errorf("ending a form's sending: %w", err)
	}
	return nil
}

// Sweep deletes the sendings that are no longer recognized.
func (s *Store) Sweep(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM form_sends WHERE started_at < NOW() - make_interval(secs => $1)`, Kept.Seconds())
	if err != nil {
		return 0, fmt.Errorf("deleting old form sendings: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// KeepTitle keeps the name the form at endpoint gave itself. It leaves
// updated_at alone, which tells a replica to load the endpoint again.
func (s *Store) KeepTitle(ctx context.Context, endpoint, title string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE script_endpoints SET form_title = $2 WHERE name = $1 AND form_title <> $2`, endpoint, title); err != nil {
		return fmt.Errorf("keeping a form's name: %w", err)
	}
	return nil
}

// Title is the name the form at endpoint last gave itself, "" for none.
func (s *Store) Title(ctx context.Context, endpoint string) (string, error) {
	var title string
	err := s.db.QueryRowContext(ctx, `SELECT form_title FROM script_endpoints WHERE name = $1`, endpoint).Scan(&title)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("reading a form's name: %w", err)
	}
	return title, nil
}
