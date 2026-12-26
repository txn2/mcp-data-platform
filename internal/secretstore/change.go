package secretstore

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// runner is the database, or the transaction that also compares the version.
type runner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NotStored is the version of a name no secret is stored under: a create sent
// with it is refused when somebody saved the name first.
const NotStored = "0"

// dayLayout is how a day is written.
const dayLayout = time.DateOnly

// Version goes with a change, so that it is refused when somebody else changed
// the secret since.
func (s Secret) Version() string { return strconv.Itoa(int(s.UpdatedAt.UnixMicro())) }

// based runs a write; when the request says which version it began from, in a
// transaction whose row lock keeps a second writer out until this one is done.
func (s *Store) based(ctx context.Context, write func(on runner, lock string) error) error {
	if _, ok := basedon.Version(ctx); !ok {
		return write(s.db, "")
	}
	return s.locked(ctx, write)
}

func (s *Store) locked(ctx context.Context, write func(on runner, lock string) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning to save a secret: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := write(tx, " FOR UPDATE"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saving a secret: %w", err)
	}
	return nil
}

func checkVersion(ctx context.Context, stored Secret, creating bool) error {
	version, by, at := NotStored, "", time.Time{}
	if !creating {
		version, by, at = stored.Version(), stored.UpdatedBy, stored.UpdatedAt
	}
	if err := basedon.Check(ctx, version, by, at); err != nil {
		return fmt.Errorf("saving secret %q: %w", stored.Name, err)
	}
	return nil
}

// validateEnd refuses a day that is not one, and a day for sign-in codes,
// whose seed does not run out.
func validateEnd(w Write) error {
	if w.ValueEndsOn == "" {
		return nil
	}
	if _, err := time.Parse(dayLayout, w.ValueEndsOn); err != nil {
		return fmt.Errorf("value_ends_on is a day, for example 2027-03-31: %w", ErrInvalid)
	}
	if w.Kind == KindTOTP {
		return fmt.Errorf("the setup key of sign-in codes has no day it runs out: %w", ErrInvalid)
	}
	return nil
}

// Change replaces some of what a secret has and leaves the rest, and always
// its value, as it is. A nil field is not changed.
type Change struct {
	Description      *string
	AllowConnections *[]string
	AllowPersonas    *[]string
	// ValueEndsOn is the last day the value works; "" clears it.
	ValueEndsOn *string
	Actor       string
}

// Change applies c and returns the secret as it was and as it is.
func (s *Store) Change(ctx context.Context, name string, c Change) (before, after Secret, err error) {
	err = s.locked(ctx, func(on runner, lock string) error {
		if before, err = get(ctx, on, name, lock); err != nil {
			return err
		}
		if err := checkVersion(ctx, before, false); err != nil {
			return err
		}
		w := c.over(before)
		if err := Validate(w, false); err != nil {
			return err
		}
		if _, err := on.ExecContext(ctx, `UPDATE gateway_secrets SET description = $2, allow_connections = $3, allow_personas = $4,
			value_ends_on = CASE WHEN $5 THEN NULLIF($6, '')::date ELSE value_ends_on END, updated_by = $7, updated_at = NOW()
			WHERE name = $1`,
			name, w.Description, pq.Array(w.AllowConnections), pq.Array(nonNil(w.AllowPersonas)), c.ValueEndsOn != nil, w.ValueEndsOn, c.Actor); err != nil {
			return fmt.Errorf("changing secret %q: %w", name, err)
		}
		after, err = get(ctx, on, name, "")
		return err
	})
	return before, after, err
}

func (c Change) over(s Secret) Write {
	w := Write{
		Name: s.Name, Description: s.Description, Kind: s.Kind, Waiting: s.Waiting,
		AllowConnections: s.AllowConnections, AllowPersonas: s.AllowPersonas, Actor: c.Actor,
	}
	if c.Description != nil {
		w.Description = *c.Description
	}
	if c.AllowConnections != nil {
		w.AllowConnections = *c.AllowConnections
	}
	if c.AllowPersonas != nil {
		w.AllowPersonas = *c.AllowPersonas
	}
	if c.ValueEndsOn != nil {
		w.ValueEndsOn = *c.ValueEndsOn
	}
	return w
}

// Dates are what is known of a secret's value and use.
type Dates struct {
	// ValueSetAt and ValueSetBy are when the value was entered and by whom;
	// absent for one entered before this was kept.
	ValueSetAt *time.Time `json:"value_set_at,omitempty"`
	ValueSetBy string     `json:"value_set_by,omitempty" example:"dana@example.com"`
	// ValueEndsOn is the last day the value works, when somebody said so.
	ValueEndsOn string     `json:"value_ends_on,omitempty" example:"2027-03-31"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	// UseKnownSince is from when uses are recorded: with no last use, an older
	// secret may still have been used before.
	UseKnownSince time.Time `json:"use_known_since"`
}

// Dates reads the dates of the administrators' secrets by name; of one when
// name is given.
func (s *Store) Dates(ctx context.Context, name string) (map[string]Dates, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, value_set_at, value_set_by, COALESCE(to_char(value_ends_on, 'YYYY-MM-DD'), ''), last_used_at, use_known_since
		FROM gateway_secrets WHERE application = '' AND ($1 = '' OR name = $1)`, name)
	if err != nil {
		return nil, fmt.Errorf("reading the dates of secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Dates{}
	for rows.Next() {
		var n string
		var d Dates
		if err := rows.Scan(&n, &d.ValueSetAt, &d.ValueSetBy, &d.ValueEndsOn, &d.LastUsedAt, &d.UseKnownSince); err != nil {
			return nil, fmt.Errorf("reading the dates of secrets: %w", err)
		}
		out[n] = d
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the dates of secrets: %w", err)
	}
	return out, nil
}

// AppNamed is an application's secret by name only: how many people saved
// their own is a number, never who.
type AppNamed struct {
	ApplicationID string
	Secret        string
	Kind          string
	// Own is whether the application keeps one for itself.
	Own        bool
	People     int
	SetAt      time.Time
	LastUsedAt *time.Time
	// UseKnownSince is from when uses are recorded.
	UseKnownSince time.Time
}

// AppNames is every application's secrets by name.
func (s *Store) AppNames(ctx context.Context) ([]AppNamed, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT application, app_secret, min(kind), bool_or(person = ''), count(*) FILTER (WHERE person <> ''),
			max(updated_at), max(last_used_at), max(use_known_since)
		FROM gateway_secrets WHERE application <> '' GROUP BY application, app_secret ORDER BY application, app_secret`)
	if err != nil {
		return nil, fmt.Errorf("listing the applications' secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []AppNamed{}
	for rows.Next() {
		var a AppNamed
		if err := rows.Scan(&a.ApplicationID, &a.Secret, &a.Kind, &a.Own, &a.People, &a.SetAt, &a.LastUsedAt, &a.UseKnownSince); err != nil {
			return nil, fmt.Errorf("listing the applications' secrets: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the applications' secrets: %w", err)
	}
	return out, nil
}

// CanSeal reports whether this deployment can store a value.
func (s *Store) CanSeal() bool { return s.seals() }
