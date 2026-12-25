package appidentity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// Session is a person signed in through an application environment's
// provider. It holds the claims the environment maps and never a token.
type Session struct {
	// ID is the session's public id, shown in the portal and used to end it;
	// it opens nothing.
	ID            string         `json:"id" example:"as_3f9c0d2a7b1e"`
	ApplicationID string         `json:"-"`
	Environment   string         `json:"environment" example:"prod"`
	Issuer        string         `json:"issuer"`
	Subject       string         `json:"subject"`
	Email         string         `json:"email"`
	EmailVerified bool           `json:"email_verified"`
	Name          string         `json:"name"`
	Claims        map[string]any `json:"claims"`
	CreatedAt     time.Time      `json:"created_at"`
	LastSeenAt    time.Time      `json:"last_seen_at"`
	ExpiresAt     time.Time      `json:"expires_at"`
	IdleSeconds   int            `json:"idle_seconds"`
}

// IdleEndsAt is when the session ends with no further request.
func (s *Session) IdleEndsAt() time.Time {
	return s.LastSeenAt.Add(time.Duration(s.IdleSeconds) * time.Second)
}

// EndsAt is the earlier of its expiry and its idle end.
func (s *Session) EndsAt() time.Time {
	if idle := s.IdleEndsAt(); idle.Before(s.ExpiresAt) {
		return idle
	}
	return s.ExpiresAt
}

// pending is a sign-in begun and not yet finished.
type pending struct {
	StateHash, BinderHash, ApplicationID, Environment, Host, Nonce, Verifier, ReturnTo string
	ExpiresAt                                                                          time.Time
}

// Store keeps providers, sign-ins begun and sessions.
type Store interface {
	Provider(ctx context.Context, appID, env string) (*Provider, error)
	Providers(ctx context.Context, appID string) ([]Provider, error)
	PutProvider(ctx context.Context, p *Provider) error
	DeleteProvider(ctx context.Context, appID, env string) error
	beginSignIn(ctx context.Context, p pending) error
	takeSignIn(ctx context.Context, stateHash string, now time.Time) (*pending, error)
	createSession(ctx context.Context, idHash string, s *Session) error
	session(ctx context.Context, idHash string) (*Session, error)
	touch(ctx context.Context, idHash string, now time.Time) error
	Sessions(ctx context.Context, appID, env string, now time.Time) ([]Session, error)
	// SessionCounts is how many live sessions each environment has.
	SessionCounts(ctx context.Context, appID string, now time.Time) (map[string]int, error)
	EndSession(ctx context.Context, appID, env, id string, now time.Time) (bool, error)
	EndSessions(ctx context.Context, appID, env string, now time.Time) (int, error)
	endByHash(ctx context.Context, idHash string, now time.Time) error
	// The account a platform user confirmed is theirs, for a capture (#3006).
	confirmCaptureAccount(ctx context.Context, a *CaptureAccount) error
	captureAccount(ctx context.Context, userID, appID, env string) (*CaptureAccount, error)
	removeCaptureAccount(ctx context.Context, userID, appID, env string) (bool, error)
	sessionOf(ctx context.Context, a *CaptureAccount, now time.Time) (*Session, error)
}

// PostgresStore is the Store over the platform's database.
type PostgresStore struct{ db *sql.DB }

// NewPostgresStore returns the store over db.
func NewPostgresStore(db *sql.DB) *PostgresStore { return &PostgresStore{db: db} }

const providerColumns = `application_id, environment, issuer, client_id, client_secret_ref, scopes, claim_subject, claim_email,
	claim_name, claim_roles, require_verified_email, session_seconds, idle_seconds, signed_out_redirect, updated_by, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanProvider(s scanner) (*Provider, error) {
	var p Provider
	err := s.Scan(&p.ApplicationID, &p.Environment, &p.Issuer, &p.ClientID, &p.ClientSecret, pq.Array(&p.Scopes),
		&p.ClaimSubject, &p.ClaimEmail, &p.ClaimName, &p.ClaimRoles, &p.RequireVerifiedEmail, &p.SessionSeconds,
		&p.IdleSeconds, &p.SignedOutRedirect, &p.UpdatedBy, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	p.Version = VersionOf(&p)
	return &p, nil
}

// Provider reads one environment's provider, ErrNotFound for none.
func (s *PostgresStore) Provider(ctx context.Context, appID, env string) (*Provider, error) {
	p, err := scanProvider(s.db.QueryRowContext(ctx, `SELECT `+providerColumns+` FROM application_identity_providers
		WHERE application_id = $1 AND environment = $2`, appID, env))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading the identity provider: %w", err)
	}
	return p, nil
}

// Providers lists an application's providers, one per environment naming one.
func (s *PostgresStore) Providers(ctx context.Context, appID string) ([]Provider, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+providerColumns+` FROM application_identity_providers
		WHERE application_id = $1 ORDER BY environment`, appID)
	if err != nil {
		return nil, fmt.Errorf("listing identity providers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Provider{}
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, fmt.Errorf("reading an identity provider: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing identity providers: %w", err)
	}
	return out, nil
}

// PutProvider stores an environment's provider, replacing the one it had,
// and sets p's UpdatedAt to the time stored.
func (s *PostgresStore) PutProvider(ctx context.Context, p *Provider) error {
	err := s.changing(ctx, p.ApplicationID, p.Environment, func(tx *sql.Tx) error { return putProvider(ctx, tx, p) })
	if err != nil {
		return err
	}
	p.Version = VersionOf(p)
	return nil
}

// changing runs write holding the environment, so of two people who change its
// provider at once the second is told, and refuses one that began from another
// provider than the one there now.
func (s *PostgresStore) changing(ctx context.Context, appID, env string, write func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("changing the identity provider: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM application_environments WHERE application_id = $1 AND name = $2 FOR NO KEY UPDATE`, appID, env); err != nil {
		return fmt.Errorf("changing the identity provider: %w", err)
	}
	cur, err := scanProvider(tx.QueryRowContext(ctx, `SELECT `+providerColumns+` FROM application_identity_providers
		WHERE application_id = $1 AND environment = $2`, appID, env))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading the identity provider: %w", err)
	}
	if err := checkBase(ctx, cur); err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("changing the identity provider: %w", err)
	}
	return nil
}

func putProvider(ctx context.Context, tx *sql.Tx, p *Provider) error {
	err := tx.QueryRowContext(ctx, `INSERT INTO application_identity_providers (`+providerColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, NOW())
		ON CONFLICT (application_id, environment) DO UPDATE SET issuer = EXCLUDED.issuer, client_id = EXCLUDED.client_id,
			client_secret_ref = EXCLUDED.client_secret_ref, scopes = EXCLUDED.scopes, claim_subject = EXCLUDED.claim_subject,
			claim_email = EXCLUDED.claim_email, claim_name = EXCLUDED.claim_name, claim_roles = EXCLUDED.claim_roles,
			require_verified_email = EXCLUDED.require_verified_email, session_seconds = EXCLUDED.session_seconds,
			idle_seconds = EXCLUDED.idle_seconds, signed_out_redirect = EXCLUDED.signed_out_redirect,
			updated_by = EXCLUDED.updated_by, updated_at = NOW()
		RETURNING updated_at`,
		p.ApplicationID, p.Environment, p.Issuer, p.ClientID, p.ClientSecret, pq.Array(p.Scopes), p.ClaimSubject, p.ClaimEmail,
		p.ClaimName, p.ClaimRoles, p.RequireVerifiedEmail, p.SessionSeconds, p.IdleSeconds, p.SignedOutRedirect, p.UpdatedBy).Scan(&p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("storing the identity provider: %w", err)
	}
	return nil
}

// DeleteProvider removes an environment's provider and ends its sessions.
func (s *PostgresStore) DeleteProvider(ctx context.Context, appID, env string) error {
	if err := s.changing(ctx, appID, env, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM application_identity_providers WHERE application_id = $1 AND environment = $2`, appID, env); err != nil {
			return fmt.Errorf("removing the identity provider: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := s.EndSessions(ctx, appID, env, time.Now()); err != nil {
		return err
	}
	return nil
}

func (s *PostgresStore) beginSignIn(ctx context.Context, p pending) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM application_sign_ins WHERE expires_at < NOW()`); err != nil {
		return fmt.Errorf("clearing expired sign-ins: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO application_sign_ins
		(state_hash, binder_hash, application_id, environment, host, nonce, verifier, return_to, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		p.StateHash, p.BinderHash, p.ApplicationID, p.Environment, p.Host, p.Nonce, p.Verifier, p.ReturnTo, p.ExpiresAt)
	if err != nil {
		return fmt.Errorf("storing the sign-in: %w", err)
	}
	return nil
}

// takeSignIn removes and returns the sign-in a state names, nil when none is
// waiting or it expired: a state is used once, on every replica.
func (s *PostgresStore) takeSignIn(ctx context.Context, stateHash string, now time.Time) (*pending, error) {
	var p pending
	err := s.db.QueryRowContext(ctx, `DELETE FROM application_sign_ins WHERE state_hash = $1
		RETURNING state_hash, binder_hash, application_id, environment, host, nonce, verifier, return_to, expires_at`, stateHash).
		Scan(&p.StateHash, &p.BinderHash, &p.ApplicationID, &p.Environment, &p.Host, &p.Nonce, &p.Verifier, &p.ReturnTo, &p.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // an empty queue is an answer, not a failure
	}
	if err != nil {
		return nil, fmt.Errorf("reading the sign-in: %w", err)
	}
	if now.After(p.ExpiresAt) {
		return nil, nil //nolint:nilnil // expired
	}
	return &p, nil
}

func (s *PostgresStore) createSession(ctx context.Context, idHash string, se *Session) error {
	claims, err := json.Marshal(se.Claims)
	if err != nil {
		return fmt.Errorf("encoding the claims: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM application_sessions
		WHERE application_id = $1 AND environment = $2 AND (expires_at < NOW() - interval '7 days' OR ended_at < NOW() - interval '7 days')`,
		se.ApplicationID, se.Environment); err != nil {
		return fmt.Errorf("clearing old sessions: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO application_sessions (id_hash, public_id, application_id, environment, issuer,
		subject, email, email_verified, name, claims, created_at, last_seen_at, expires_at, idle_seconds)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11, $12, $13)`,
		idHash, se.ID, se.ApplicationID, se.Environment, se.Issuer, se.Subject, se.Email, se.EmailVerified, se.Name,
		claims, se.CreatedAt, se.ExpiresAt, se.IdleSeconds)
	if err != nil {
		return fmt.Errorf("storing the session: %w", err)
	}
	return nil
}

const sessionColumns = `public_id, application_id, environment, issuer, subject, email, email_verified, name, claims,
	created_at, last_seen_at, expires_at, idle_seconds`

func scanSession(s scanner) (*Session, error) {
	var se Session
	var claims []byte
	if err := s.Scan(&se.ID, &se.ApplicationID, &se.Environment, &se.Issuer, &se.Subject, &se.Email, &se.EmailVerified,
		&se.Name, &claims, &se.CreatedAt, &se.LastSeenAt, &se.ExpiresAt, &se.IdleSeconds); err != nil {
		return nil, err
	}
	se.Claims = map[string]any{}
	_ = json.Unmarshal(claims, &se.Claims)
	return &se, nil
}

// session reads a live session by its cookie's digest, ErrNoSession for
// none, ended or expired.
func (s *PostgresStore) session(ctx context.Context, idHash string) (*Session, error) {
	se, err := scanSession(s.db.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM application_sessions
		WHERE id_hash = $1 AND ended_at IS NULL`, idHash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, fmt.Errorf("reading the session: %w", err)
	}
	return se, nil
}

func (s *PostgresStore) touch(ctx context.Context, idHash string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE application_sessions SET last_seen_at = $2 WHERE id_hash = $1`, idHash, now); err != nil {
		return fmt.Errorf("recording the session's request: %w", err)
	}
	return nil
}

// SessionCounts implements Store.
func (s *PostgresStore) SessionCounts(ctx context.Context, appID string, now time.Time) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT environment, COUNT(*) FROM application_sessions
		WHERE application_id = $1 AND ended_at IS NULL AND expires_at > $2
		  AND last_seen_at + make_interval(secs => idle_seconds) > $2
		GROUP BY environment`, appID, now)
	if err != nil {
		return nil, fmt.Errorf("counting sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var env string
		var n int
		if err := rows.Scan(&env, &n); err != nil {
			return nil, fmt.Errorf("counting sessions: %w", err)
		}
		out[env] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting sessions: %w", err)
	}
	return out, nil
}

// Sessions lists an environment's live sessions, newest first.
func (s *PostgresStore) Sessions(ctx context.Context, appID, env string, now time.Time) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionColumns+` FROM application_sessions
		WHERE application_id = $1 AND environment = $2 AND ended_at IS NULL AND expires_at > $3
		  AND last_seen_at + make_interval(secs => idle_seconds) > $3
		ORDER BY created_at DESC LIMIT 500`, appID, env, now)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Session{}
	for rows.Next() {
		se, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a session: %w", err)
		}
		out = append(out, *se)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	return out, nil
}

// EndSession ends one of an environment's sessions by its public id.
func (s *PostgresStore) EndSession(ctx context.Context, appID, env, id string, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE application_sessions SET ended_at = $4
		WHERE application_id = $1 AND environment = $2 AND public_id = $3 AND ended_at IS NULL`, appID, env, id, now)
	if err != nil {
		return false, fmt.Errorf("ending the session: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// EndSessions ends every live session of an environment.
func (s *PostgresStore) EndSessions(ctx context.Context, appID, env string, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE application_sessions SET ended_at = $3
		WHERE application_id = $1 AND environment = $2 AND ended_at IS NULL`, appID, env, now)
	if err != nil {
		return 0, fmt.Errorf("ending the sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *PostgresStore) endByHash(ctx context.Context, idHash string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE application_sessions SET ended_at = $2 WHERE id_hash = $1 AND ended_at IS NULL`, idHash, now); err != nil {
		return fmt.Errorf("ending the session: %w", err)
	}
	return nil
}
