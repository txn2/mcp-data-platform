package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/auth"
)

// Store reads and writes the three tables the resolver holds.
type Store struct {
	db *sql.DB
}

// errReadingPeople is the error a failed read of the people tables names.
const errReadingPeople = "reading people: %w"

// NewStore returns the Postgres store over db.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// loadQuery reads the whole snapshot in one round trip, one row per fact.
const loadQuery = `
SELECT 'alias', alias, email FROM user_aliases
UNION ALL
SELECT 'person', lower(email), '' FROM users
UNION ALL
SELECT 'person', lower(primary_email), '' FROM users WHERE primary_email IS NOT NULL
UNION ALL
SELECT 'person', lower(alias), '' FROM user_aliases
UNION ALL
SELECT 'primary', email, primary_email FROM users WHERE primary_email IS NOT NULL
UNION ALL
SELECT 'assigned', email, persona FROM user_personas
UNION ALL
SELECT 'role', email, role FROM user_roles
UNION ALL
SELECT 'no_access', email, '' FROM users WHERE no_access
UNION ALL
SELECT 'no_access', s.address, '' FROM identity_subjects s
 WHERE s.stated <> '' AND EXISTS (SELECT 1 FROM users u WHERE u.no_access
   AND (u.email = s.stated OR u.email = (SELECT a.email FROM user_aliases a WHERE a.alias = s.stated)))
UNION ALL
SELECT 'no_access_subject', s.subject, '' FROM identity_subjects s JOIN users u ON u.email = s.address WHERE u.no_access AND s.stated <> ''
UNION ALL
SELECT 'no_run', COALESCE(a.email, s.stated), '' FROM identity_subjects s JOIN users u ON u.email = s.address
  LEFT JOIN user_aliases a ON a.alias = s.stated
 WHERE u.no_access AND s.stated <> '' AND NOT EXISTS (SELECT 1 FROM identity_subjects o
   WHERE o.from_person AND o.subject <> s.subject AND o.address IN (s.stated, a.email))
UNION ALL
SELECT 'doubted', subject, '' FROM identity_subjects WHERE doubted
UNION ALL
SELECT 'subject', s.address, s.subject FROM identity_subjects s
 WHERE s.from_person AND s.address IN (SELECT email FROM user_aliases)
UNION ALL
SELECT 'combine', '', COALESCE(value->>'combine', '') FROM platform_settings WHERE section = 'personas'`

// Load reads the snapshot.
func (s *Store) Load(ctx context.Context) (Snapshot, error) {
	snap := Snapshot{
		Aliases: map[string]string{}, Subjects: map[string]string{}, Primary: map[string]string{},
		Assigned: map[string][]string{}, Roles: map[string][]string{}, NoAccess: map[string]bool{}, People: map[string]bool{}, Doubted: map[string]bool{},
		NoAccessSubjects: map[string]bool{}, NoRuns: map[string]bool{},
	}
	rows, err := s.db.QueryContext(ctx, loadQuery)
	if err != nil {
		return Snapshot{}, fmt.Errorf(errReadingPeople, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, key, value string
		if err := rows.Scan(&kind, &key, &value); err != nil {
			return Snapshot{}, fmt.Errorf(errReadingPeople, err)
		}
		snap.add(kind, key, value)
	}
	if err := rows.Err(); err != nil {
		return Snapshot{}, fmt.Errorf(errReadingPeople, err)
	}
	return snap, nil
}

func (snap *Snapshot) add(kind, key, value string) {
	switch kind {
	case "alias":
		snap.Aliases[key] = value
	case "person":
		snap.People[key] = true
	case "primary":
		snap.Primary[key] = value
	case "assigned":
		snap.Assigned[key] = append(snap.Assigned[key], value)
	case "role":
		snap.Roles[key] = append(snap.Roles[key], value)
	case "no_access":
		snap.NoAccess[key] = true
	case "no_access_subject":
		snap.NoAccessSubjects[key] = true
	case "no_run":
		snap.NoRuns[key] = true
	case "doubted":
		snap.Doubted[key] = true
	case "subject":
		snap.Subjects[key] = value
	case "combine":
		snap.Combine = value
	}
}

// TrustAddresses forgets that an address was stated as not verified, for a
// deployment that trusts every address of its identity provider. An address the
// platform made keeps it.
func (s *Store) TrustAddresses(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET email_verified = NULL
 WHERE email_verified IS FALSE AND split_part(lower(email), '@', 2) <> $1`, auth.UnverifiedEmailDomain)
	if err != nil {
		return fmt.Errorf("trusting the recorded addresses: %w", err)
	}
	return nil
}

// Person is a directory row as the rules read it.
type Person struct {
	Email    string
	Roles    []string
	NoAccess bool
	// Unverified is set when the identity provider did not say the address is
	// verified at the last sign-in: nothing assigned applies to them (#3561).
	Unverified bool
	// NotYet is set for somebody who was added and has not signed in: whether
	// the address is right is not known.
	NotYet bool
}

// People reads every person in the directory with the roles their identity
// provider last stated.
func (s *Store) People(ctx context.Context) ([]Person, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT email, COALESCE(roles, '[]'::jsonb), no_access, email_verified IS FALSE, NOT confirmed FROM users`)
	if err != nil {
		return nil, fmt.Errorf(errReadingPeople, err)
	}
	defer func() { _ = rows.Close() }()
	out := []Person{}
	for rows.Next() {
		var p Person
		var roles []byte
		if err := rows.Scan(&p.Email, &roles, &p.NoAccess, &p.Unverified, &p.NotYet); err != nil {
			return nil, fmt.Errorf(errReadingPeople, err)
		}
		if err := json.Unmarshal(roles, &p.Roles); err != nil {
			return nil, fmt.Errorf("reading the roles of a person: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errReadingPeople, err)
	}
	return out, nil
}

// Exists reports whether the directory holds a person at email.
func (s *Store) Exists(ctx context.Context, email string) (bool, error) {
	var found bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1)`, email).Scan(&found); err != nil {
		return false, fmt.Errorf("reading a person: %w", err)
	}
	return found, nil
}

// SetPersonas makes personas the ones assigned to email. One they had keeps
// who assigned it and when.
func (s *Store) SetPersonas(ctx context.Context, email string, personas []string, by string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_personas WHERE email = $1 AND persona <> ALL($2)`, email, pq.Array(personas)); err != nil {
			return fmt.Errorf("assigning personas: %w", err)
		}
		for _, name := range personas {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO user_personas (email, persona, assigned_by) VALUES ($1, $2, $3) ON CONFLICT (email, persona) DO NOTHING`, email, name, by); err != nil {
				return fmt.Errorf("assigning personas: %w", err)
			}
		}
		return nil
	})
}

// ClearPersonas removes every persona assigned to email.
func (s *Store) ClearPersonas(ctx context.Context, email string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM user_personas WHERE email = $1`, email); err != nil {
		return fmt.Errorf("returning to identity provider roles: %w", err)
	}
	return nil
}

// SetNoAccess sets or clears No access on email. It reports false when the
// directory holds no such person.
func (s *Store) SetNoAccess(ctx context.Context, email string, on bool, by string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET no_access = $2,
		        no_access_by = CASE WHEN $2 THEN $3 ELSE NULL END,
		        no_access_at = CASE WHEN $2 THEN NOW() ELSE NULL END,
		        updated_at = NOW()
		  WHERE email = $1`, email, on, by)
	if err != nil {
		return false, fmt.Errorf("setting No access: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("setting No access: %w", err)
	}
	return n == 1, nil
}

// Seen is what the platform already knows about an address, each a reason it
// cannot become an alias.
type Seen struct {
	Person     bool       `json:"person"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	SignedIn   bool       `json:"signed_in"`
	Alias      bool       `json:"alias"`
	Primary    bool       `json:"primary"`
	BoundKeys  int        `json:"bound_keys"`
	Shares     int        `json:"shares"`
}

// Any reports whether the platform has seen the address at all.
func (s Seen) Any() bool {
	return s.Person || s.SignedIn || s.Alias || s.Primary || s.BoundKeys > 0 || s.Shares > 0
}

const seenQuery = `
SELECT EXISTS (SELECT 1 FROM users WHERE email = $1),
       (SELECT last_seen_at FROM users WHERE email = $1),
       EXISTS (SELECT 1 FROM identity_subjects WHERE address = $1),
       EXISTS (SELECT 1 FROM user_aliases WHERE alias = $1),
       EXISTS (SELECT 1 FROM users WHERE lower(primary_email) = $1),
       (SELECT COUNT(*) FROM api_keys WHERE lower(user_email) = $1),
       (SELECT COUNT(*) FROM portal_shares WHERE lower(shared_with_email) = $1
           AND NOT revoked AND (expires_at IS NULL OR expires_at > NOW()))`

func scanSeen(row *sql.Row) (Seen, error) {
	var s Seen
	var last sql.NullTime
	if err := row.Scan(&s.Person, &last, &s.SignedIn, &s.Alias, &s.Primary, &s.BoundKeys, &s.Shares); err != nil {
		return Seen{}, fmt.Errorf("reading what the platform knows of an address: %w", err)
	}
	if last.Valid {
		s.LastSeenAt = &last.Time
	}
	return s, nil
}

// AliasCheck is what adding an address as a person's alias would find: why it
// is refused, or what moves to the person with it.
type AliasCheck struct {
	// SignedIn is set when someone signed in with the address, LastSeenAt to
	// when: it is a person of its own, never combined with another (#2883).
	SignedIn   bool       `json:"signed_in"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	// HeldBy is the person whose primary address or alias it already is.
	HeldBy string `json:"held_by,omitempty"`
	// Moves is what is addressed to it and follows the person.
	Moves AliasMoves `json:"moves"`
}

// AliasMoves counts what follows a person when an address becomes their
// alias (#2894).
type AliasMoves struct {
	// Shares are active asset, collection, prompt, resource and folder shares.
	Shares int `json:"shares"`
	// ViewShares are saved views shared to the address.
	ViewShares int `json:"view_shares"`
	// SiteGrants are sites shared to the address.
	SiteGrants int `json:"site_grants"`
	// Addresses are aliases the directory entry for the address held.
	Addresses int `json:"addresses"`
	// DirectoryEntry is set when an entry an administrator added for the
	// address, never signed in, is removed: the person stands for it now.
	DirectoryEntry bool `json:"directory_entry"`
}

// Refused reports whether the address cannot become an alias.
func (c AliasCheck) Refused() bool { return c.SignedIn || c.HeldBy != "" }

// aliasRefusalQuery reads why an address cannot become an alias: when it was
// signed in with (a sign-in of the person themselves, never a key's use), and
// whose address it already is.
const aliasRefusalQuery = `
SELECT (SELECT last_seen_at FROM users WHERE email = $1),
       EXISTS (SELECT 1 FROM identity_subjects WHERE address = $1 AND from_person),
       COALESCE((SELECT email FROM user_aliases WHERE alias = $1),
                (SELECT email FROM users WHERE lower(primary_email) = $1 LIMIT 1), '')`

// AddAlias adds alias to the person at email and moves what is addressed to
// it to them, in one transaction holding a lock that serializes alias
// additions. It refuses an address someone signed in with and one that is
// another person's, and then changes nothing.
func (s *Store) AddAlias(ctx context.Context, alias, email, by string) (AliasCheck, error) {
	return s.alias(ctx, alias, email, by, true)
}

// CheckAlias is what AddAlias would find and move, changing nothing.
func (s *Store) CheckAlias(ctx context.Context, alias, email string) (AliasCheck, error) {
	return s.alias(ctx, alias, email, "", false)
}

// errCheckOnly rolls back the transaction a check made its moves in.
var errCheckOnly = errors.New("check only")

// alias adds alias to the person at email, and keeps it when keep is set.
// A check makes the same moves and rolls them back, so what it reports is
// what an add would move, counted by the one statement that moves it.
func (s *Store) alias(ctx context.Context, alias, email, by string, keep bool) (AliasCheck, error) {
	var check AliasCheck
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('user_aliases'))`); err != nil {
			return fmt.Errorf("adding an address: %w", err)
		}
		var last sql.NullTime
		if err := tx.QueryRowContext(ctx, aliasRefusalQuery, alias).Scan(&last, &check.SignedIn, &check.HeldBy); err != nil {
			return fmt.Errorf("reading what the platform knows of an address: %w", err)
		}
		if last.Valid {
			check.SignedIn, check.LastSeenAt = true, &last.Time
		}
		if check.Refused() {
			return nil
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_aliases (alias, email, added_by) VALUES ($1, $2, $3)`, alias, email, by); err != nil {
			return fmt.Errorf("adding an address: %w", err)
		}
		m := &check.Moves
		if err := tx.QueryRowContext(ctx, `SELECT shares, view_shares, site_grants, addresses, directory_entry FROM people_move_address($1, $2)`,
			alias, email).Scan(&m.Shares, &m.ViewShares, &m.SiteGrants, &m.Addresses, &m.DirectoryEntry); err != nil {
			return fmt.Errorf("moving what was addressed to an address: %w", err)
		}
		if !keep {
			return errCheckOnly
		}
		return nil
	})
	if errors.Is(err, errCheckOnly) {
		err = nil
	}
	return check, err
}

// RemoveAlias removes alias from the person at email. It reports false when
// email holds no such alias.
func (s *Store) RemoveAlias(ctx context.Context, alias, email string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM user_aliases WHERE alias = $1 AND email = $2`, alias, email)
	if err != nil {
		return false, fmt.Errorf("removing an address: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("removing an address: %w", err)
	}
	return n == 1, nil
}

// SetPrimary makes address the one shown and emailed for email; empty makes
// the record address primary again.
func (s *Store) SetPrimary(ctx context.Context, email, address string) error {
	var value any
	if address != "" {
		value = address
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE users SET primary_email = $2, updated_at = NOW() WHERE email = $1`, email, value); err != nil {
		return fmt.Errorf("making an address primary: %w", err)
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting a transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	return nil
}

// Entry is one person as Admin > Users lists them.
type Entry struct {
	Email      string
	FirstName  string
	LastName   string
	Roles      []string
	Confirmed  bool
	LastSeenAt *time.Time
	Primary    string
	NoAccess   bool
	NoAccessBy string
	NoAccessAt *time.Time
	NotifyTo   string
	// EmailVerified is what the last sign-in said of the address; nil when
	// none has recorded it.
	EmailVerified *bool
}

// Person is the entry as the rules read it.
func (e Entry) Person() Person {
	return Person{
		Email: e.Email, Roles: e.Roles, NoAccess: e.NoAccess,
		Unverified: e.EmailVerified != nil && !*e.EmailVerified, NotYet: !e.Confirmed,
	}
}

const directoryQuery = `
SELECT u.email, u.first_name, u.last_name, COALESCE(u.roles, '[]'::jsonb), u.confirmed, u.last_seen_at,
       COALESCE(u.primary_email, ''), u.no_access, COALESCE(u.no_access_by, ''), u.no_access_at,
       COALESCE(p.notify_email, ''), u.email_verified
  FROM users u LEFT JOIN user_notification_prefs p ON p.email = u.email`

// Directory reads every person, ordered by last name, first name, address;
// with email set, that person alone.
func (s *Store) Directory(ctx context.Context, email string) ([]Entry, error) {
	q, args := directoryQuery+` ORDER BY u.last_name, u.first_name, u.email`, []any{}
	if email != "" {
		q, args = directoryQuery+` WHERE u.email = $1`, []any{email}
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf(errReadingPeople, err)
	}
	defer func() { _ = rows.Close() }()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var roles []byte
		var seen, noAt sql.NullTime
		var verified sql.NullBool
		if err := rows.Scan(&e.Email, &e.FirstName, &e.LastName, &roles, &e.Confirmed, &seen,
			&e.Primary, &e.NoAccess, &e.NoAccessBy, &noAt, &e.NotifyTo, &verified); err != nil {
			return nil, fmt.Errorf(errReadingPeople, err)
		}
		if err := json.Unmarshal(roles, &e.Roles); err != nil {
			return nil, fmt.Errorf("reading the roles of a person: %w", err)
		}
		e.LastSeenAt, e.NoAccessAt = timePtr(seen), timePtr(noAt)
		if verified.Valid {
			e.EmailVerified = &verified.Bool
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errReadingPeople, err)
	}
	return out, nil
}

// Address is one address that signs in as a person, with when it last did.
type Address struct {
	Address  string     `json:"address"`
	AddedBy  string     `json:"added_by,omitempty"`
	AddedAt  *time.Time `json:"added_at,omitempty"`
	SignedIn *time.Time `json:"signed_in_at,omitempty"`
}

// Addresses reads the aliases of the person at email with when each was
// added and last signed in.
func (s *Store) Addresses(ctx context.Context, email string) ([]Address, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT a.alias, a.added_by, a.added_at, s.seen_at
  FROM user_aliases a LEFT JOIN identity_subjects s ON s.address = a.alias
 WHERE a.email = $1 ORDER BY a.alias`, email)
	if err != nil {
		return nil, fmt.Errorf("reading addresses: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Address{}
	for rows.Next() {
		var a Address
		var added time.Time
		var seen sql.NullTime
		if err := rows.Scan(&a.Address, &a.AddedBy, &added, &seen); err != nil {
			return nil, fmt.Errorf("reading addresses: %w", err)
		}
		a.AddedAt, a.SignedIn = &added, timePtr(seen)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading addresses: %w", err)
	}
	return out, nil
}

// AddPerson adds a person before their first sign-in, with the personas
// assigned to them. It refuses an address that already signs in as someone.
func (s *Store) AddPerson(ctx context.Context, p NewPerson) (Seen, error) {
	var seen Seen
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('user_aliases'))`); err != nil {
			return fmt.Errorf("adding a person: %w", err)
		}
		found, err := addPerson(ctx, tx, p)
		seen = found
		return err
	})
	return seen, err
}

// SetNotifyTo records the address the person at email chose for their
// notifications; empty is the primary.
func (s *Store) SetNotifyTo(ctx context.Context, email, address string) error {
	var value any
	if address != "" {
		value = address
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO user_notification_prefs (email, notify_email) VALUES ($1, $2)
ON CONFLICT (email) DO UPDATE SET notify_email = EXCLUDED.notify_email, updated_at = NOW()`, email, value); err != nil {
		return fmt.Errorf("choosing where notifications go: %w", err)
	}
	return nil
}

func timePtr(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// AssignedRole is a role an administrator assigned to a person (#2902).
type AssignedRole struct {
	Role string     `json:"role" example:"finance-reports"`
	By   string     `json:"assigned_by" example:"admin@example.com"`
	At   *time.Time `json:"assigned_at,omitempty"`
}

// AssignedPersona is a persona an administrator assigned to a person.
type AssignedPersona struct {
	Persona string     `json:"persona" example:"analyst"`
	By      string     `json:"assigned_by" example:"admin@example.com"`
	At      *time.Time `json:"assigned_at,omitempty"`
}

// AssignedRoles reads the roles assigned to the person at email, by name.
func (s *Store) AssignedRoles(ctx context.Context, email string) ([]AssignedRole, error) {
	return readAssigned(ctx, s.db, `SELECT role, assigned_by, assigned_at FROM user_roles WHERE email = $1 ORDER BY role`, email,
		func(name, by string, at *time.Time) AssignedRole { return AssignedRole{Role: name, By: by, At: at} })
}

// AssignedPersonas reads the personas assigned to the person at email, by
// name.
func (s *Store) AssignedPersonas(ctx context.Context, email string) ([]AssignedPersona, error) {
	return readAssigned(ctx, s.db, `SELECT persona, assigned_by, assigned_at FROM user_personas WHERE email = $1 ORDER BY persona`, email,
		func(name, by string, at *time.Time) AssignedPersona {
			return AssignedPersona{Persona: name, By: by, At: at}
		})
}

// readAssigned reads what is assigned to the person at email: a name, who
// assigned it and when, [] for nothing.
func readAssigned[T any](ctx context.Context, db *sql.DB, query, email string, build func(name, by string, at *time.Time) T) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, email)
	if err != nil {
		return nil, fmt.Errorf(errReadingPeople, err)
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		var name, by string
		var at sql.NullTime
		if err := rows.Scan(&name, &by, &at); err != nil {
			return nil, fmt.Errorf(errReadingPeople, err)
		}
		out = append(out, build(name, by, timePtr(at)))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errReadingPeople, err)
	}
	return out, nil
}

// AddRole assigns role to the person at email; false when they held it.
func (s *Store) AddRole(ctx context.Context, email, role, by string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO user_roles (email, role, assigned_by) VALUES ($1, $2, $3) ON CONFLICT (email, role) DO NOTHING`,
		email, role, by)
	if err != nil {
		return false, fmt.Errorf("assigning a role: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("assigning a role: %w", err)
	}
	return n > 0, nil
}

// RemoveRole takes role from the person at email; false when they did not
// hold it.
func (s *Store) RemoveRole(ctx context.Context, email, role string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM user_roles WHERE email = $1 AND role = $2`, email, role)
	if err != nil {
		return false, fmt.Errorf("removing a role: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("removing a role: %w", err)
	}
	return n > 0, nil
}
