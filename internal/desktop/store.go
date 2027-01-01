package desktop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// errNone is a row that is not there, or not any more.
var errNone = errors.New("desktop: not found")

type store struct{ db *sql.DB }

// signIn is one row of desktop_sign_ins.
type signIn struct {
	ID        string
	Person    person
	Device    string
	State     string
	Challenge string
	Refresh   string // encrypted
	Expires   time.Time
}

// addSignIn keeps a sign-in, and deletes the ones whose time is over.
func (s store) addSignIn(ctx context.Context, in signIn, now time.Time) error {
	who, err := json.Marshal(in.Person)
	if err != nil {
		return fmt.Errorf("desktop: encoding a person: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `
		WITH over AS (DELETE FROM desktop_sign_ins WHERE expires_at <= $8)
		INSERT INTO desktop_sign_ins (id, person, device, state, challenge, refresh_token, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		in.ID, who, in.Device, in.State, in.Challenge, in.Refresh, in.Expires, now); err != nil {
		return fmt.Errorf("desktop: keeping a sign-in: %w", err)
	}
	return nil
}

const signInColumns = `id, person, device, state, challenge, refresh_token, expires_at`

func readSignIn(row *sql.Row) (signIn, error) {
	var in signIn
	var who []byte
	err := row.Scan(&in.ID, &who, &in.Device, &in.State, &in.Challenge, &in.Refresh, &in.Expires)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return signIn{}, errNone
	case err != nil:
		return signIn{}, fmt.Errorf("desktop: reading a sign-in: %w", err)
	}
	if err := json.Unmarshal(who, &in.Person); err != nil {
		return signIn{}, fmt.Errorf("desktop: reading a sign-in's person: %w", err)
	}
	return in, nil
}

// waiting is the sign-in that nobody has answered yet.
func (s store) waiting(ctx context.Context, id string, now time.Time) (signIn, error) {
	return readSignIn(s.db.QueryRowContext(ctx, `SELECT `+signInColumns+` FROM desktop_sign_ins
		WHERE id = $1 AND code IS NULL AND expires_at > $2`, id, now))
}

// confirm gives a sign-in its one-time code, once.
func (s store) confirm(ctx context.Context, id, code string, now, until time.Time) (signIn, error) {
	return readSignIn(s.db.QueryRowContext(ctx, `UPDATE desktop_sign_ins SET code = $2, expires_at = $4
		WHERE id = $1 AND code IS NULL AND expires_at > $3 RETURNING `+signInColumns, id, code, now, until))
}

func (s store) cancel(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM desktop_sign_ins WHERE id = $1`, id); err != nil {
		return fmt.Errorf("desktop: deleting a sign-in: %w", err)
	}
	return nil
}

// take is the sign-in of a one-time code, which nobody takes a second time.
func (s store) take(ctx context.Context, code string) (signIn, error) {
	return readSignIn(s.db.QueryRowContext(ctx, `DELETE FROM desktop_sign_ins WHERE code = $1 RETURNING `+signInColumns, code))
}

// session is one row of desktop_sessions.
type session struct {
	ID       string
	Family   string
	Secrets  []string
	Previous string
	Renewals int64
	Renewed  time.Time
	Email    string
	Person   person
	Refresh  string // encrypted
	Answered time.Time
	Device   string
	System   string
	SignedIn time.Time
	LastUsed time.Time
}

const sessionColumns = `id, family, secrets, previous, renewals, renewed_at, email, person, refresh_token, provider_answered_at, device, system, signed_in_at, last_used_at`

func readSession(row interface{ Scan(dest ...any) error }) (session, error) {
	var x session
	var who []byte
	err := row.Scan(&x.ID, &x.Family, pq.Array(&x.Secrets), &x.Previous, &x.Renewals, &x.Renewed, &x.Email, &who, &x.Refresh, &x.Answered, &x.Device, &x.System, &x.SignedIn, &x.LastUsed)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return session{}, errNone
	case err != nil:
		return session{}, fmt.Errorf("desktop: reading a session: %w", err)
	}
	if err := json.Unmarshal(who, &x.Person); err != nil {
		return session{}, fmt.Errorf("desktop: reading a session's person: %w", err)
	}
	return x, nil
}

func (s store) addSession(ctx context.Context, x session) error {
	who, err := json.Marshal(x.Person)
	if err != nil {
		return fmt.Errorf("desktop: encoding a person: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO desktop_sessions (`+sessionColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		x.ID, x.Family, pq.Array(x.Secrets), x.Previous, x.Renewals, x.Renewed, x.Email, who, x.Refresh, x.Answered, x.Device, x.System, x.SignedIn, x.LastUsed); err != nil {
		return fmt.Errorf("desktop: keeping a session: %w", err)
	}
	return nil
}

func (s store) byFamily(ctx context.Context, family string) (session, error) {
	return readSession(s.db.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM desktop_sessions WHERE family = $1`, family))
}

func (s store) byID(ctx context.Context, id string) (session, error) {
	return readSession(s.db.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM desktop_sessions WHERE id = $1`, id))
}

// claim makes a renewal the only one that asks the provider, until its time is
// over. It is false when another one does, or was done since x was read.
func (s store) claim(ctx context.Context, x session, renewal string, now, until time.Time) (bool, error) {
	return s.changed(ctx, "beginning a renewal", `UPDATE desktop_sessions SET renewal = $3, renewal_until = $5
		WHERE id = $1 AND renewals = $2 AND (renewal_until IS NULL OR renewal_until <= $4)`, x.ID, x.Renewals, renewal, now, until)
}

// renew writes a renewal that was claimed, done when x was last used: used
// becomes the one before, and fresh the only good one. False when the session
// has ended meanwhile.
func (s store) renew(ctx context.Context, x session, used, fresh, renewal string) (bool, error) {
	who, err := json.Marshal(x.Person)
	if err != nil {
		return false, fmt.Errorf("desktop: encoding a person: %w", err)
	}
	return s.changed(ctx, "writing a renewal", `UPDATE desktop_sessions
		SET previous = $3, secrets = ARRAY[$4]::text[], renewals = renewals + 1, renewed_at = $5, last_used_at = $5,
		    email = $6, person = $7, refresh_token = $8, provider_answered_at = $9, renewal = '', renewal_until = NULL
		WHERE id = $1 AND renewal = $2`,
		x.ID, renewal, used, fresh, x.LastUsed, x.Email, who, x.Refresh, x.Answered)
}

// beside adds a good credential to the ones the last renewal gave, up to most.
func (s store) beside(ctx context.Context, x session, fresh string, most int) (bool, error) {
	return s.changed(ctx, "answering a renewal again", `UPDATE desktop_sessions SET secrets = array_append(secrets, $3)
		WHERE id = $1 AND renewals = $2 AND cardinality(secrets) < $4`, x.ID, x.Renewals, fresh, most)
}

func (s store) end(ctx context.Context, id string) (bool, error) {
	return s.changed(ctx, "ending a session", `DELETE FROM desktop_sessions WHERE id = $1`, id)
}

// endOf ends a session of one of these people.
func (s store) endOf(ctx context.Context, id string, emails []string) (session, error) {
	return readSession(s.db.QueryRowContext(ctx, `DELETE FROM desktop_sessions WHERE id = $1 AND email = ANY($2) RETURNING `+sessionColumns, id, pq.Array(emails)))
}

func (s store) of(ctx context.Context, emails []string) ([]session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionColumns+` FROM desktop_sessions WHERE email = ANY($1) ORDER BY last_used_at DESC, id`, pq.Array(emails))
	if err != nil {
		return nil, fmt.Errorf("desktop: listing sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var list []session
	for rows.Next() {
		x, err := readSession(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("desktop: listing sessions: %w", err)
	}
	return list, nil
}

func (s store) changed(ctx context.Context, what, query string, args ...any) (bool, error) {
	n, err := s.count(ctx, what, query, args...)
	return n > 0, err
}

func (s store) count(ctx context.Context, what, query string, args ...any) (int64, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("desktop: %s: %w", what, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("desktop: %s: %w", what, err)
	}
	return n, nil
}

// limits are the times before which a session has ended.
type limits struct{ signedIn, lastUsed, answered time.Time }

// sweep deletes the sign-ins whose time is over and the sessions that ended.
func (s store) sweep(ctx context.Context, now time.Time, before limits) (int64, error) {
	left, err := s.count(ctx, "deleting old sign-ins", `DELETE FROM desktop_sign_ins WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, err
	}
	ended, err := s.count(ctx, "deleting ended sessions", `DELETE FROM desktop_sessions
		WHERE signed_in_at <= $1 OR last_used_at <= $2 OR (refresh_token = '' AND provider_answered_at <= $3)`,
		before.signedIn, before.lastUsed, before.answered)
	return left + ended, err
}
