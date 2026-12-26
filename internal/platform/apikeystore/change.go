package apikeystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// Record is a stored key as the administrators' page shows it (#3486): never
// its hash or digest.
type Record struct {
	// ID is this key's own. A key made later under the same name has another,
	// and access given to a key is bound to it (#3421).
	ID string
	Definition
	UpdatedBy  string
	UpdatedAt  *time.Time
	LastUsedAt *time.Time
	// UseKnownSince is from when uses are recorded: with no last use, an older
	// key may still have been used before.
	UseKnownSince time.Time
	// Unconfirmed is a person's key that is refused: it was made while their
	// address was not verified, and not by who has the address now, as far as
	// is known.
	Unconfirmed bool
}

// Version goes with a change, so that it is refused when somebody else changed
// the key since.
func (r Record) Version() string { return strconv.Itoa(int(r.changedAt().UnixMicro())) }

func (r Record) changedAt() time.Time {
	if r.UpdatedAt != nil {
		return *r.UpdatedAt
	}
	return r.CreatedAt
}

// Change replaces some of what a key has. Its name and whose it is stay: the
// records of what it did are kept under them. A nil field is not changed.
type Change struct {
	Description *string
	// Email is the contact.
	Email *string
	Roles *[]string
	// Ends sets when the key ends: the time ExpiresAt, or never when it is nil.
	Ends      bool
	ExpiresAt *time.Time
	// KeyHash and KeyDigest replace the secret: the old one stops at once, and
	// the key counts as made now by Actor. Its ID stays, and so does what is
	// open to it.
	KeyHash, KeyDigest string
	// Subject confirms the key: it is for the person with this user id.
	Subject string
	// Seen ends that the key is pointed out for its contact (WasContact).
	Seen  bool
	Actor string
}

const recordColumns = `id, name, contact, description, roles, expires_at, created_by, created_at, user_email, attributes, NOT address_verified,
	updated_by, updated_at, last_used_at, use_known_since, acts_as, user_subject, was_contact,
	user_email <> '' AND NOT address_verified AND lower(user_email) NOT LIKE '%@unverified.local' AND user_subject IS DISTINCT FROM (
		SELECT s.subject FROM identity_subjects s WHERE s.from_person AND s.subject <> '' AND s.address = COALESCE(
			(SELECT a.email FROM user_aliases a WHERE a.alias = lower(api_keys.user_email)), lower(api_keys.user_email)))`

func scanRecord(scan func(dest ...any) error) (Record, error) {
	var r Record
	var roles, attributes []byte
	if err := scan(&r.ID, &r.Name, &r.Email, &r.Description, &roles, &r.ExpiresAt, &r.CreatedBy, &r.CreatedAt, &r.UserEmail, &attributes,
		&r.UnverifiedAddress, &r.UpdatedBy, &r.UpdatedAt, &r.LastUsedAt, &r.UseKnownSince, &r.ActsAs, &r.UserSubject, &r.WasContact, &r.Unconfirmed); err != nil {
		return Record{}, err
	}
	if err := errors.Join(json.Unmarshal(roles, &r.Roles), json.Unmarshal(attributes, &r.Attributes)); err != nil {
		return Record{}, fmt.Errorf("decoding key %q: %w", r.Name, err)
	}
	return r, nil
}

// Records reads every stored key, by name.
func (s *PostgresStore) Records(ctx context.Context) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+recordColumns+` FROM api_keys ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("listing api keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Record{}
	for rows.Next() {
		r, err := scanRecord(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("listing api keys: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing api keys: %w", err)
	}
	return out, nil
}

// Change applies c to the key and returns it as it was and as it is. It holds
// the row, so a second change of the same key waits and then finds the new
// version.
func (s *PostgresStore) Change(ctx context.Context, name string, c Change) (before, after Record, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, Record{}, fmt.Errorf("beginning to change an api key: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	before, err = scanRecord(tx.QueryRowContext(ctx, `SELECT `+recordColumns+` FROM api_keys WHERE name = $1 FOR UPDATE`, name).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, Record{}, fmt.Errorf("reading api key %q: %w", name, err)
	}
	if err := basedon.Check(ctx, before.Version(), before.lastAuthor(), before.changedAt()); err != nil {
		return Record{}, Record{}, fmt.Errorf("changing api key %q: %w", name, err)
	}
	next := c.over(before)
	roles, err := json.Marshal(append([]string{}, next.Roles...))
	if err != nil {
		return Record{}, Record{}, fmt.Errorf("encoding the roles of a key: %w", err)
	}
	after, err = scanRecord(tx.QueryRowContext(ctx, `UPDATE api_keys SET description = $2, contact = $3, roles = $4, expires_at = $5,
			key_hash = COALESCE(NULLIF($6, ''), key_hash), key_digest = CASE WHEN $6 = '' THEN key_digest ELSE NULLIF($7, '') END,
			created_by = CASE WHEN $6 = '' THEN created_by ELSE $8 END,
			created_at = CASE WHEN $6 = '' THEN created_at ELSE clock_timestamp() END,
			use_known_since = CASE WHEN $6 = '' THEN use_known_since ELSE clock_timestamp() END,
			last_used_at = CASE WHEN $6 = '' THEN last_used_at END,
			user_subject = COALESCE(NULLIF($9, ''), user_subject), was_contact = was_contact AND NOT $10,
			updated_by = $8, updated_at = clock_timestamp()
		WHERE name = $1 RETURNING `+recordColumns,
		name, next.Description, contact(next.Email), roles, next.ExpiresAt, c.KeyHash, c.KeyDigest, c.Actor, c.Subject, c.Seen).Scan)
	if err != nil {
		return Record{}, Record{}, fmt.Errorf("changing api key %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return Record{}, Record{}, fmt.Errorf("changing api key %q: %w", name, err)
	}
	return before, after, nil
}

func (r Record) lastAuthor() string {
	if r.UpdatedAt != nil {
		return r.UpdatedBy
	}
	return r.CreatedBy
}

func (c Change) over(r Record) Definition {
	d := r.Definition
	if c.Description != nil {
		d.Description = *c.Description
	}
	if c.Email != nil {
		d.Email = *c.Email
	}
	if c.Roles != nil {
		d.Roles = *c.Roles
	}
	if c.Ends {
		d.ExpiresAt = c.ExpiresAt
	}
	return d
}

// RecordKeyUse dates the last use of a key, without holding up the request it
// came with. A key of the configuration file has no row among the stored ones.
func (s *PostgresStore) RecordKeyUse(ctx context.Context, name string, stored bool) {
	kind, query := "file:", `INSERT INTO file_key_uses (name, last_used_at) VALUES ($1, NOW())
		ON CONFLICT (name) DO UPDATE SET last_used_at = EXCLUDED.last_used_at`
	if stored {
		kind, query = "stored:", `UPDATE api_keys SET last_used_at = NOW() WHERE name = $1`
	}
	s.uses.Note(ctx, kind+name, func(ctx context.Context) error {
		if _, err := s.db.ExecContext(ctx, query, name); err != nil {
			return fmt.Errorf("recording the use of an api key: %w", err)
		}
		return nil
	})
}

// FileKeyUses is when each key of the configuration file was last used, for
// those used since this is recorded.
func (s *PostgresStore) FileKeyUses(ctx context.Context) (map[string]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, last_used_at FROM file_key_uses`)
	if err != nil {
		return nil, fmt.Errorf("reading the uses of api keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]time.Time{}
	for rows.Next() {
		var name string
		var at time.Time
		if err := rows.Scan(&name, &at); err != nil {
			return nil, fmt.Errorf("reading the uses of api keys: %w", err)
		}
		out[name] = at
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the uses of api keys: %w", err)
	}
	return out, nil
}

// CallsThisWeek counts the calls of the last 7 days by the name of the key
// that made them, each key's own only: not those of one that had its name
// before.
func (s *PostgresStore) CallsThisWeek(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.api_key, count(*) FROM audit_logs a LEFT JOIN api_keys k ON k.name = a.api_key
		WHERE a.timestamp >= NOW() - INTERVAL '7 days' AND a.api_key <> '' AND (k.created_at IS NULL OR a.timestamp >= k.created_at)
		GROUP BY a.api_key`)
	if err != nil {
		return nil, fmt.Errorf("counting the calls of api keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, fmt.Errorf("counting the calls of api keys: %w", err)
		}
		out[name] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting the calls of api keys: %w", err)
	}
	return out, nil
}
