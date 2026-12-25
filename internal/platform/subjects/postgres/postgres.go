// Package postgres is the identity_subjects table: the subject each address
// most recently authenticated as, and whether the person themselves recorded it.
//
// It is the PostgreSQL half of internal/platform/subjects, split out under the
// module's postgres/ convention (pkg/audit/postgres, pkg/oauth/postgres) once
// the SQL grew past the point where it read as part of the Book that uses it.
// It knows nothing about that Book: it stores pairs and answers them.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Store implements subjects.Store over the identity_subjects table.
type Store struct{ db *sql.DB }

// New builds the store. A nil db yields a store that records
// nothing and knows nothing, so a caller need not check.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// Record upserts the pair, keeping the subject most recently seen.
//
// A key's pair never overwrites a person's. Without that rule a service key
// configured with somebody's address would replace their subject with its own,
// and the key issued against their account would then authenticate as the
// service key instead of as them (#1759). A person's own sign-in always wins,
// which is also how a row a key wrote earlier is repaired.
func (s *Store) Record(ctx context.Context, address, subject string, fromPerson bool) error {
	if s == nil || s.db == nil {
		return nil
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO identity_subjects (address, subject, seen_at, from_person)
		 VALUES ($1, $2, NOW(), $3)
		 ON CONFLICT (address) DO UPDATE
		   SET subject = EXCLUDED.subject, seen_at = NOW(), from_person = EXCLUDED.from_person
		   WHERE EXCLUDED.from_person OR NOT identity_subjects.from_person`,
		address, subject, fromPerson)
	if err != nil {
		return fmt.Errorf("recording the subject for an address: %w", err)
	}
	return nil
}

const (
	// withdrawSQL notes $1 as stated beside the address $3 of the subject $2,
	// ends the pair $1, $2, and binds to $3 the keys made for $2: $1 may be
	// somebody else's from now on.
	withdrawSQL = `WITH noted AS (UPDATE identity_subjects SET stated = $1, doubted = TRUE
			WHERE address = $3 AND (stated <> $1 OR NOT doubted)),
		gone AS (DELETE FROM identity_subjects WHERE address = $1 AND subject = $2)
		UPDATE api_keys SET user_email = $3 WHERE lower(user_email) = $1 AND user_subject = $2`
	// regainSQL is for the subject $2, whose own address is $1 again.
	regainSQL = `WITH other AS (UPDATE identity_subjects SET doubted = FALSE WHERE subject = $2 AND doubted RETURNING address)
		UPDATE api_keys k SET user_email = $1 FROM other WHERE lower(k.user_email) = other.address AND k.user_subject = $2`
)

// Withdraw implements subjects.Store.
func (s *Store) Withdraw(ctx context.Context, address, subject, own string) (bool, error) {
	return s.moveKeys(ctx, withdrawSQL, address, subject, own)
}

// Regain implements subjects.Store.
func (s *Store) Regain(ctx context.Context, address, subject string) (bool, error) {
	return s.moveKeys(ctx, regainSQL, address, subject)
}

func (s *Store) moveKeys(ctx context.Context, query string, args ...any) (bool, error) {
	if s == nil || s.db == nil {
		return false, nil
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("binding keys to the address of their person: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("binding keys to the address of their person: %w", err)
	}
	return n > 0, nil
}

// Lookup reads the subject recorded for address.
func (s *Store) Lookup(ctx context.Context, address string) (string, error) {
	if s == nil || s.db == nil {
		return "", nil
	}
	return s.queryOne(ctx, `SELECT subject FROM identity_subjects WHERE address = $1`, address)
}

// LookupPerson reads only a pair the person themselves recorded.
func (s *Store) LookupPerson(ctx context.Context, address string) (string, error) {
	if s == nil || s.db == nil {
		return "", nil
	}
	return s.queryOne(ctx,
		`SELECT subject FROM identity_subjects WHERE address = $1 AND from_person`, address)
}

// queryOne runs a single-column subject query, answering "" for no row.
func (s *Store) queryOne(ctx context.Context, query, address string) (string, error) {
	var subject string
	err := s.db.QueryRowContext(ctx, query, address).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the subject for an address: %w", err)
	}
	return subject, nil
}
