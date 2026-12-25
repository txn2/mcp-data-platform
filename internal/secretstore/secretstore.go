// Package secretstore holds the secrets a request references by placeholder
// (#2051): the record an administrator writes, the rules it is held to, its
// PostgreSQL store with the value encrypted, and the lookup the api gateway
// fills a placeholder through.
//
// The value is write-only. No method returns it except the lookup, which the
// gateway calls as it sends a request, and the lookup reads it from the
// database on every call, so a rotated value is used from the next call on.
//
// A secret is one of two kinds (#2065): a value, sent where {{secret:<name>}}
// is written, or an authenticator seed, never sent, whose current one-time
// code is sent where {{totp:<name>}} is written.
package secretstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/platform/lastuse"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/totp"
)

// ErrNotFound is returned for a name no secret is stored under.
var ErrNotFound = errors.New("secret not found")

// ErrInvalid is wrapped by every refusal of a write.
var ErrInvalid = errors.New("invalid secret")

// The kinds a secret may be.
const (
	// KindValue is sent as written where {{secret:<name>}} is.
	KindValue = "value"
	// KindTOTP is an authenticator seed (RFC 6238): never sent, and its
	// current code is sent where {{totp:<name>}} is (#2065).
	KindTOTP = "totp"
)

// Limits on what a write may carry.
const (
	MaxValueBytes       = 64 * 1024
	MaxDescriptionRunes = 1000
)

// Secret is a stored secret as every reader but the gateway sees it: what it
// is for and where it may go, never its value.
type Secret struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Kind is "value" or "totp".
	Kind string `json:"kind" enums:"value,totp"`
	// Waiting is whether an administrator created it with no value yet: every
	// use of it is refused until one is entered (#3199).
	Waiting bool `json:"waiting"`
	// TOTP is a totp secret's code parameters, read from the otpauth URI it
	// was saved as; absent for a value secret and for a seed not entered
	// yet. The seed is never returned.
	TOTP             *totp.Params `json:"totp,omitempty"`
	AllowConnections []string     `json:"allow_connections"`
	AllowPersonas    []string     `json:"allow_personas"`
	CreatedBy        string       `json:"created_by"`
	// CreatedByAgent is whether an agent created it for CreatedBy.
	CreatedByAgent bool      `json:"created_by_agent"`
	UpdatedBy      string    `json:"updated_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Write is one create or update. Value nil on an update keeps the stored
// value, so an administrator can rescope a secret without retyping it. Kind
// empty is a value secret on a create and the stored kind on an update; a
// totp secret's Value is an otpauth://totp URI or a bare base32 seed.
type Write struct {
	Name        string
	Description string
	Kind        string
	Value       *string
	// Waiting creates the secret with no value, or changes one that still has
	// none (#3199).
	Waiting          bool
	AllowConnections []string
	AllowPersonas    []string
	Actor            string
	// ValueEndsOn is the last day the value works, as 2027-03-31, "" when it
	// is not known. It belongs to the value, so it counts only with one.
	ValueEndsOn string
}

// Outcome is what a write did.
type Outcome struct {
	// Created is whether no secret was stored under the name before.
	Created bool
	// Filled is whether the write gave a waiting secret its value, so the
	// connections that name it can be put into service.
	Filled bool
}

// Validate refuses a write the store would hold wrongly. creating says
// whether no secret is stored under the name yet, in which case a value is
// required unless the write says the secret waits for one.
func Validate(w Write, creating bool) error {
	switch w.Kind {
	case "", KindValue, KindTOTP:
	default:
		return fmt.Errorf("kind %q is not value or totp: %w", w.Kind, ErrInvalid)
	}
	if err := validateValue(w, creating); err != nil {
		return err
	}
	if err := validateEnd(w); err != nil {
		return err
	}
	switch {
	case !secretref.ValidName(w.Name):
		return fmt.Errorf("name %q must be lower case letters, digits, '.', '_' and '-', starting with a letter or digit, at most 63 characters: %w", w.Name, ErrInvalid)
	case utf8.RuneCountInString(w.Description) > MaxDescriptionRunes:
		return fmt.Errorf("description is longer than %d characters: %w", MaxDescriptionRunes, ErrInvalid)
	case len(w.AllowConnections) == 0:
		return fmt.Errorf("allow_connections must name at least one connection, since a secret is only ever sent through the connections it names: %w", ErrInvalid)
	}
	for _, list := range [][]string{w.AllowConnections, w.AllowPersonas} {
		if slices.ContainsFunc(list, func(s string) bool { return strings.TrimSpace(s) == "" }) {
			return fmt.Errorf("allow_connections and allow_personas may not hold an empty name: %w", ErrInvalid)
		}
	}
	return nil
}

// validateValue refuses a write's value: an authenticator seed that does not
// parse, or a value secret's value outside its bounds.
func validateValue(w Write, creating bool) error {
	if w.Waiting {
		if w.Value != nil {
			return fmt.Errorf("send a value, or waiting to enter it later, not both: %w", ErrInvalid)
		}
		return nil
	}
	if w.Kind != KindTOTP {
		if problem := invalidValue(w.Value, creating); problem != "" {
			return fmt.Errorf("the value is refused, %s: %w", problem, ErrInvalid)
		}
		return nil
	}
	if w.Value == nil {
		if creating {
			return fmt.Errorf("the authenticator seed is required when a totp secret is created; send waiting to enter it later: %w", ErrInvalid)
		}
		return nil
	}
	if _, _, err := totp.Parse(*w.Value); err != nil {
		return fmt.Errorf("the authenticator seed is refused, %w: %w", err, ErrInvalid)
	}
	return nil
}

// invalidValue is what is wrong with a write's value, or "".
func invalidValue(value *string, creating bool) string {
	switch {
	case value == nil && creating:
		return "value is required when a secret is created; send waiting to enter it later"
	case value == nil:
		return ""
	case len(*value) < secretref.MinValueLength:
		return fmt.Sprintf("value must be at least %d characters, since every occurrence of it is redacted from responses and a shorter one would rewrite ordinary text", secretref.MinValueLength)
	case len(*value) > MaxValueBytes:
		return fmt.Sprintf("value is longer than %d bytes", MaxValueBytes)
	}
	return ""
}

// Encryptor seals and opens one value. fieldcrypt.RestFieldEncryptor
// satisfies it. Seal always encrypts what it is given, whatever it holds, and
// fails with no key; Decrypt reads a value Seal wrote, and passes through a
// value an earlier release stored as written.
type Encryptor interface {
	Seal(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
	Enabled() bool
}

// ErrCannotEncrypt refuses a write that carries a value on a deployment with
// no ENCRYPTION_KEY: a stored secret is write-only and encrypted at rest, and
// with no key it would be stored as written. It wraps ErrInvalid, so a surface
// answers it as a bad request naming the key.
var ErrCannotEncrypt = fmt.Errorf("a stored secret's value is encrypted at rest, and this deployment has no ENCRYPTION_KEY: %w", ErrInvalid)

// Store persists secrets in gateway_secrets.
type Store struct {
	db  *sql.DB
	enc Encryptor
	// admin reports whether a persona is the administrator persona, which
	// allow_personas never refuses: the administrator is not limited
	// (WithAdmin).
	admin func(persona string) bool
	// now and sleep are the clock a one-time code is issued by and the wait
	// for the next period (WithClock).
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	// apps tells a call which application run it is in (WithAppRuns).
	apps AppRuns
	// uses keeps when each secret was last used (#3488).
	uses *lastuse.Noter
}

// NewStore creates a store. enc may be nil, which stores no value.
func NewStore(db *sql.DB, enc Encryptor) *Store {
	return &Store{db: db, enc: enc, now: time.Now, sleep: sleepCtx, uses: &lastuse.Noter{}}
}

// WithClock replaces the clock and the wait a one-time code is issued by,
// and returns the store. A test passes a clock it moves itself, so no test
// waits out a period.
func (s *Store) WithClock(now func() time.Time, sleep func(ctx context.Context, d time.Duration) error) *Store {
	s.now, s.sleep = now, sleep
	return s
}

// sleepCtx waits d, or until ctx ends.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the next one-time code period: %w", ctx.Err())
	}
}

// WithAdmin installs the rule for the administrator persona the lookup lets
// through allow_personas, and returns the store. It is the persona
// registry's rule, never a name alone: an external persona carrying the
// administrator's name is held to allow_personas like any other (#2257).
func (s *Store) WithAdmin(isAdmin func(persona string) bool) *Store {
	s.admin = isAdmin
	return s
}

// metaColumns are every column but the value, and whether there is one.
const metaColumns = `name, description, allow_connections, allow_personas, created_by, updated_by, created_at, updated_at, kind, totp_algorithm, totp_digits, totp_period, value IS NULL, created_by_agent`

// scanner is a *sql.Row or *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

// scanMeta reads the metaColumns.
func scanMeta(row scanner, extra ...any) (Secret, error) {
	var s Secret
	var conns, personas pq.StringArray
	var p totp.Params
	dest := append([]any{
		&s.Name, &s.Description, &conns, &personas, &s.CreatedBy, &s.UpdatedBy, &s.CreatedAt, &s.UpdatedAt,
		&s.Kind, &p.Algorithm, &p.Digits, &p.Period, &s.Waiting, &s.CreatedByAgent,
	}, extra...)
	if err := row.Scan(dest...); err != nil {
		return Secret{}, err
	}
	s.AllowConnections = append(make([]string, 0, len(conns)), conns...)
	s.AllowPersonas = append(make([]string, 0, len(personas)), personas...)
	if s.Kind == KindTOTP && !s.Waiting {
		s.TOTP = &p
	}
	return s, nil
}

// List returns every secret an administrator stored, in name order, without
// values: an application's own (#3116) are listed on the application.
func (s *Store) List(ctx context.Context) ([]Secret, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+metaColumns+` FROM gateway_secrets WHERE application = '' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("listing secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Secret, 0)
	for rows.Next() {
		sec, err := scanMeta(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a secret: %w", err)
		}
		out = append(out, sec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating secrets: %w", err)
	}
	return out, nil
}

// Waiting returns the names of the secrets an administrator created and has
// not entered a value for (#3199), in name order.
func (s *Store) Waiting(ctx context.Context) ([]string, error) {
	var names pq.StringArray
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(array_agg(name ORDER BY name), '{}') FROM gateway_secrets WHERE application = '' AND value IS NULL`).Scan(&names)
	if err != nil {
		return nil, fmt.Errorf("listing the secrets with no value yet: %w", err)
	}
	return append(make([]string, 0, len(names)), names...), nil
}

// Get returns one secret without its value, or ErrNotFound.
func (s *Store) Get(ctx context.Context, name string) (Secret, error) {
	return get(ctx, s.db, name, "")
}

// get reads one secret on on; lock is "" or a row lock.
func get(ctx context.Context, on runner, name, lock string) (Secret, error) {
	sec, err := scanMeta(on.QueryRowContext(ctx, `SELECT `+metaColumns+` FROM gateway_secrets WHERE name = $1 AND application = ''`+lock, name))
	if errors.Is(err, sql.ErrNoRows) {
		return Secret{}, ErrNotFound
	}
	if err != nil {
		return Secret{}, fmt.Errorf("reading secret %q: %w", name, err)
	}
	return sec, nil
}

// Put creates or updates a secret and returns it as stored, and what the
// write did.
func (s *Store) Put(ctx context.Context, w Write) (sec Secret, out Outcome, err error) {
	err = s.based(ctx, func(on runner, lock string) error {
		sec, out, err = s.putOn(ctx, on, lock, w)
		return err
	})
	return sec, out, err
}

func (s *Store) putOn(ctx context.Context, on runner, lock string, w Write) (Secret, Outcome, error) {
	stored, err := get(ctx, on, w.Name, lock)
	creating := errors.Is(err, ErrNotFound)
	if err != nil && !creating {
		return Secret{}, Outcome{}, err
	}
	if err := checkVersion(ctx, stored, creating); err != nil {
		return Secret{}, Outcome{}, err
	}
	if w, err = s.settle(w, stored, creating); err != nil {
		return Secret{}, Outcome{}, err
	}
	value, params, err := s.storedForm(w)
	if err != nil {
		return Secret{}, Outcome{}, err
	}
	if err := write(ctx, on, w, sealed{value, params}, creating); err != nil {
		return Secret{}, Outcome{}, err
	}
	sec, err := get(ctx, on, w.Name, "")
	return sec, Outcome{Created: creating, Filled: !creating && stored.Waiting && w.Value != nil}, err
}

// settle is w with its kind resolved against what is stored, or its refusal.
func (s *Store) settle(w Write, stored Secret, creating bool) (Write, error) {
	switch {
	case w.Kind == "" && creating:
		w.Kind = KindValue
	case w.Kind == "":
		w.Kind = stored.Kind
	case !creating && w.Kind != stored.Kind && w.Value == nil && !stored.Waiting:
		return w, fmt.Errorf("changing secret %q from %s to %s needs a new value, since the stored one is a %s: %w", w.Name, stored.Kind, w.Kind, stored.Kind, ErrInvalid)
	}
	if err := Validate(w, creating); err != nil {
		return w, err
	}
	return w, s.mayWait(w, stored, creating)
}

// mayWait refuses a settled write that asks to wait for a value it cannot.
func (s *Store) mayWait(w Write, stored Secret, creating bool) error {
	if !w.Waiting {
		return nil
	}
	if !creating && !stored.Waiting {
		return fmt.Errorf("secret %q already has a value, so it cannot wait for one; leave waiting out to change the rest and keep the value: %w", w.Name, ErrInvalid)
	}
	if !s.seals() {
		// Refused now rather than when somebody comes to enter the value.
		return ErrCannotEncrypt
	}
	return nil
}

// sealed is a value as it is stored, with the parameters of its codes.
type sealed struct {
	value  sql.NullString
	params totp.Params
}

// write stores a settled write.
func write(ctx context.Context, on runner, w Write, form sealed, creating bool) error {
	value, params := form.value, form.params
	var err error
	if creating {
		_, err = on.ExecContext(ctx,
			`INSERT INTO gateway_secrets (name, description, value, allow_connections, allow_personas, created_by, updated_by,
			 kind, totp_algorithm, totp_digits, totp_period, created_by_agent, value_ends_on)
			 VALUES ($1, $2, $3, $4, $5, $6, $6, $7, $8, $9, $10, $11, NULLIF($12, '')::date)`,
			w.Name, w.Description, value, pq.Array(w.AllowConnections), pq.Array(nonNil(w.AllowPersonas)), w.Actor,
			w.Kind, params.Algorithm, params.Digits, params.Period, producedby.ByAgent(ctx), w.ValueEndsOn)
	} else {
		// A new value replaces the kind and the code parameters with it, and
		// a new seed starts its own count of issued periods; a rescope keeps
		// all three. A secret with no value yet has only its kind to change.
		_, err = on.ExecContext(ctx,
			`UPDATE gateway_secrets SET description = $2, value = COALESCE($3, value), allow_connections = $4,
			 allow_personas = $5, updated_by = $6, updated_at = NOW(),
			 kind = CASE WHEN $3::text IS NULL AND value IS NOT NULL THEN kind ELSE $7 END,
			 totp_algorithm = CASE WHEN $3::text IS NULL THEN totp_algorithm ELSE $8 END,
			 totp_digits = CASE WHEN $3::text IS NULL THEN totp_digits ELSE $9 END,
			 totp_period = CASE WHEN $3::text IS NULL THEN totp_period ELSE $10 END,
			 totp_last_period = CASE WHEN $3::text IS NULL THEN totp_last_period ELSE 0 END,
			 value_ends_on = CASE WHEN $3::text IS NULL THEN value_ends_on ELSE NULLIF($11, '')::date END
			 WHERE name = $1`,
			w.Name, w.Description, value, pq.Array(w.AllowConnections), pq.Array(nonNil(w.AllowPersonas)), w.Actor,
			w.Kind, params.Algorithm, params.Digits, params.Period, w.ValueEndsOn)
	}
	if err != nil {
		return fmt.Errorf("writing secret %q: %w", w.Name, err)
	}
	return nil
}

// storedForm is the encrypted value a write stores, and its code parameters:
// a totp secret stores its seed in canonical base32, whatever form it was
// pasted in. A write that keeps the stored value stores neither.
func (s *Store) storedForm(w Write) (sql.NullString, totp.Params, error) {
	if w.Value == nil {
		return sql.NullString{}, totp.Params{}, nil
	}
	plain, params := *w.Value, totp.Params{}
	if w.Kind == KindTOTP {
		var err error
		if plain, params, err = totp.Parse(*w.Value); err != nil {
			return sql.NullString{}, totp.Params{}, fmt.Errorf("reading the authenticator seed: %w: %w", err, ErrInvalid)
		}
	}
	enc, err := s.encrypt(plain)
	if err != nil {
		return sql.NullString{}, totp.Params{}, err
	}
	return sql.NullString{String: enc, Valid: true}, params, nil
}

// nonNil is list, or an empty list for nil, so an absent persona list is
// stored as '{}' and not NULL.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// Delete removes a secret, or returns ErrNotFound.
func (s *Store) Delete(ctx context.Context, name string) error {
	return s.based(ctx, func(on runner, lock string) error {
		if lock != "" {
			stored, err := get(ctx, on, name, lock)
			if err != nil {
				return err
			}
			if err := checkVersion(ctx, stored, false); err != nil {
				return err
			}
		}
		res, err := on.ExecContext(ctx, `DELETE FROM gateway_secrets WHERE name = $1 AND application = ''`, name)
		if err != nil {
			return fmt.Errorf("deleting secret %q: %w", name, err)
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// encrypt seals a value, refusing with ErrCannotEncrypt when there is no key:
// a value is never stored as written, and one that happens to read "enc:..."
// is sealed like any other.
func (s *Store) encrypt(v string) (string, error) {
	if !s.seals() {
		return "", ErrCannotEncrypt
	}
	out, err := s.enc.Seal(v)
	if err != nil {
		return "", fmt.Errorf("encrypting secret value: %w", err)
	}
	return out, nil
}

// seals reports whether this deployment can store a value: it has a key.
func (s *Store) seals() bool { return s.enc != nil && s.enc.Enabled() }

// ResealPlaintext seals every stored value an earlier release wrote as
// written (one that does not read "enc:..."), so a deployment that ran with
// no ENCRYPTION_KEY holds its secrets encrypted from its first start with
// one. Each row is replaced only while it still holds the value read, so
// replicas starting together seal it once. It returns how many it sealed;
// with no key it does nothing.
func (s *Store) ResealPlaintext(ctx context.Context) (int, error) {
	if !s.seals() {
		return 0, nil
	}
	found, err := s.storedAsWritten(ctx)
	if err != nil {
		return 0, err
	}
	sealed := 0
	for _, p := range found {
		enc, err := s.enc.Seal(p.value)
		if err != nil {
			return sealed, fmt.Errorf("sealing secret %q: %w", p.name, err)
		}
		res, err := s.db.ExecContext(ctx, `UPDATE gateway_secrets SET value = $3 WHERE name = $1 AND value = $2`, p.name, p.value, enc)
		if err != nil {
			return sealed, fmt.Errorf("sealing secret %q: %w", p.name, err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			sealed++
		}
	}
	return sealed, nil
}

// plainSecret is a stored value an earlier release wrote as written.
type plainSecret struct{ name, value string }

// storedAsWritten lists the stored values that are not sealed.
func (s *Store) storedAsWritten(ctx context.Context) ([]plainSecret, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, value FROM gateway_secrets WHERE value NOT LIKE 'enc:%'`)
	if err != nil {
		return nil, fmt.Errorf("listing secrets stored as written: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	var found []plainSecret
	for rows.Next() {
		var p plainSecret
		if err := rows.Scan(&p.name, &p.value); err != nil {
			return nil, fmt.Errorf("reading a secret stored as written: %w", err)
		}
		found = append(found, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing secrets stored as written: %w", err)
	}
	return found, nil
}

// Values is every stored secret's value, decrypted, for a content check that
// refuses text holding one (#2820): an agent's platform feedback post. The
// values are compared in process and never returned to a caller, stored or
// logged; a value that does not decrypt is skipped rather than failing the
// check, since it cannot be one a caller holds in clear either.
func (s *Store) Values(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT value FROM gateway_secrets WHERE value IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("reading secret values: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var stored string
		if err := rows.Scan(&stored); err != nil {
			return nil, fmt.Errorf("scanning a secret value: %w", err)
		}
		value := stored
		if s.enc != nil {
			if value, err = s.enc.Decrypt(stored); err != nil {
				continue
			}
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading secret values: %w", err)
	}
	return out, nil
}

// withValue reads a secret and its decrypted value. A secret waiting for its
// value answers Waiting and "", which every caller refuses before it uses the
// value (#3199).
func (s *Store) withValue(ctx context.Context, name string) (Secret, string, error) {
	var stored sql.NullString
	sec, err := scanMeta(s.db.QueryRowContext(ctx, `SELECT `+metaColumns+`, value FROM gateway_secrets WHERE name = $1 AND application = ''`, name), &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return Secret{}, "", ErrNotFound
	}
	if err != nil {
		return Secret{}, "", fmt.Errorf("reading secret %q: %w", name, err)
	}
	if s.enc == nil || !stored.Valid {
		return sec, stored.String, nil
	}
	value, err := s.enc.Decrypt(stored.String)
	if err != nil {
		return Secret{}, "", fmt.Errorf("decrypting secret %q: %w", name, err)
	}
	return sec, value, nil
}
