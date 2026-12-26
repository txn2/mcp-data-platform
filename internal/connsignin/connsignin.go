// Package connsignin keeps, for a day, each sign-in of a connection that was
// started at another service: which connection it was for and how it ended. The
// page after the sign-in is read by whoever comes back with its one-time code,
// who may not be signed in to the portal any more (#3478).
package connsignin

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Started is one sign-in.
type Started struct {
	Kind, Name string
	// Service is the host the person signs in at.
	Service   string
	By        string
	ReturnURL string
	// OwnWindow is one opened in a window beside the page it was started on.
	OwnWindow bool
	At        time.Time
	// Outcome is how it ended, "" while it is open.
	Outcome string
}

// ErrUnknown is a code no sign-in of the last day had, or one that was used.
var ErrUnknown = errors.New("no such sign-in")

// Store keeps them. A nil Store, on a platform without a database, knows none.
type Store struct{ DB *sql.DB }

// hash is what is kept of a code: the code itself opens the sign-in.
func hash(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// Begin keeps a sign-in and forgets the ones older than a day.
func (s *Store) Begin(ctx context.Context, state string, in Started) error {
	if s == nil {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `WITH old AS (DELETE FROM connection_sign_ins WHERE started_at < NOW() - INTERVAL '1 day')
		INSERT INTO connection_sign_ins (state_hash, kind, name, service, started_by, return_url, own_window) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		hash(state), in.Kind, in.Name, in.Service, in.By, in.ReturnURL, in.OwnWindow)
	if err != nil {
		return fmt.Errorf("keeping a sign-in: %w", err)
	}
	return nil
}

// Find is the sign-in a code belongs to.
func (s *Store) Find(ctx context.Context, state string) (Started, error) {
	if s == nil || state == "" {
		return Started{}, ErrUnknown
	}
	return scan(s.DB.QueryRowContext(ctx, `SELECT kind, name, service, started_by, return_url, own_window, started_at, outcome
		FROM connection_sign_ins WHERE state_hash = $1 AND started_at > NOW() - INTERVAL '1 day'`, hash(state)))
}

// End keeps how a sign-in ended. The first end stands.
func (s *Store) End(ctx context.Context, state, outcome string) error {
	if s == nil {
		return nil
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE connection_sign_ins SET outcome = $2 WHERE state_hash = $1 AND outcome = ''`, hash(state), outcome); err != nil {
		return fmt.Errorf("keeping how a sign-in ended: %w", err)
	}
	return nil
}

// Again takes a sign-in that did not work, once, to start it anew: ErrUnknown
// for one that worked, one started again already and another connection's.
func (s *Store) Again(ctx context.Context, state, kind, name string) (Started, error) {
	if s == nil || state == "" {
		return Started{}, ErrUnknown
	}
	return scan(s.DB.QueryRowContext(ctx, `UPDATE connection_sign_ins SET again_at = NOW()
		WHERE state_hash = $1 AND kind = $2 AND name = $3 AND again_at IS NULL AND outcome NOT IN ('', 'worked') AND started_at > NOW() - INTERVAL '1 day'
		RETURNING kind, name, service, started_by, return_url, own_window, started_at, outcome`, hash(state), kind, name))
}

func scan(row *sql.Row) (Started, error) {
	var out Started
	err := row.Scan(&out.Kind, &out.Name, &out.Service, &out.By, &out.ReturnURL, &out.OwnWindow, &out.At, &out.Outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return Started{}, ErrUnknown
	}
	if err != nil {
		return Started{}, fmt.Errorf("reading a sign-in: %w", err)
	}
	return out, nil
}
