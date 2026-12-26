package people

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// Access is everything an administrator set about what one person can do.
type Access struct {
	Email      string            `json:"email"`
	Personas   []AssignedPersona `json:"personas"`
	Roles      []AssignedRole    `json:"roles"`
	NoAccess   bool              `json:"no_access"`
	NoAccessBy string            `json:"no_access_by,omitempty"`
	NoAccessAt *time.Time        `json:"no_access_at,omitempty"`
}

func (a Access) personas() []string {
	out := make([]string, 0, len(a.Personas))
	for _, p := range a.Personas {
		out = append(out, p.Persona)
	}
	return out
}

func (a Access) roles() []string {
	out := make([]string, 0, len(a.Roles))
	for _, r := range a.Roles {
		out = append(out, r.Role)
	}
	return out
}

// Edit is one change of the access of people.
type Edit struct {
	People []string
	// Add and Remove are personas; NoAccess sets or clears it.
	Add         []string
	Remove      []string
	AddRoles    []string
	RemoveRoles []string
	NoAccess    *bool
	By          string
}

// Edited is what an Edit replaced, and what each person's access was based on
// after it: what an undo needs.
type Edited struct {
	Before []Access          `json:"before"`
	After  map[string]string `json:"after"`
}

// EditAccess changes the access of several people as one change: it is made
// for all of them, or refused for all when nobody could administer after it.
// The answer holds those it changed something for.
func (s *Service) EditAccess(ctx context.Context, e Edit) (Edited, error) {
	if err := s.checkEdit(ctx, &e); err != nil {
		return Edited{}, err
	}
	emails := make([]string, 0, len(e.People))
	for _, email := range e.People {
		if record := s.Resolver.RecordOf(email); !slices.Contains(emails, record) {
			emails = append(emails, record)
		}
	}
	return s.putAccess(ctx, emails, e.on)
}

// checkEdit refuses what cannot be given, and leaves an edit of what can.
func (s *Service) checkEdit(ctx context.Context, e *Edit) (err error) {
	if e.Add, err = s.checkPersonas(ctx, e.Add); err != nil {
		return err
	}
	roles := make([]string, 0, len(e.AddRoles))
	for _, raw := range e.AddRoles {
		role, err := checkRole(raw)
		if err != nil {
			return err
		}
		roles = append(roles, role)
	}
	e.AddRoles = roles
	return nil
}

// DraftEdit is the platform as an edit would leave it, for everyone it names.
// It is refused as EditAccess would refuse what cannot be given.
func (s *Service) DraftEdit(ctx context.Context, e Edit) (Draft, Change, error) {
	if err := s.checkEdit(ctx, &e); err != nil {
		return Draft{}, Change{}, err
	}
	change := Change{People: func(snap *Snapshot) {
		for _, email := range e.People {
			email = s.Resolver.RecordOf(email)
			a := Access{NoAccess: snap.NoAccess[email]}
			for _, name := range snap.Assigned[email] {
				a.Personas = append(a.Personas, AssignedPersona{Persona: name})
			}
			for _, role := range snap.Roles[email] {
				a.Roles = append(a.Roles, AssignedRole{Role: role})
			}
			a = e.on(a)
			snap.Assigned[email], snap.Roles[email], snap.NoAccess[email] = a.personas(), a.roles(), a.NoAccess
		}
	}}
	return s.Draft(ctx, change), change, nil
}

func (e Edit) on(a Access) Access {
	a.Personas = slices.DeleteFunc(slices.Clone(a.Personas), func(p AssignedPersona) bool { return slices.Contains(e.Remove, p.Persona) })
	now := time.Now().UTC()
	for _, name := range e.Add {
		if !slices.Contains(a.personas(), name) {
			a.Personas = append(a.Personas, AssignedPersona{Persona: name, By: e.By, At: &now})
		}
	}
	a.Roles = slices.DeleteFunc(slices.Clone(a.Roles), func(r AssignedRole) bool { return slices.Contains(e.RemoveRoles, r.Role) })
	for _, role := range e.AddRoles {
		if !slices.Contains(a.roles(), role) {
			a.Roles = append(a.Roles, AssignedRole{Role: role, By: e.By, At: &now})
		}
	}
	if e.NoAccess != nil && *e.NoAccess != a.NoAccess {
		a.NoAccess, a.NoAccessBy, a.NoAccessAt = *e.NoAccess, "", nil
		if a.NoAccess {
			a.NoAccessBy, a.NoAccessAt = e.By, &now
		}
	}
	return a
}

// putAccess gives each person the access edit makes of theirs.
func (s *Service) putAccess(ctx context.Context, emails []string, edit func(Access) Access) (Edited, error) {
	done := Edited{Before: []Access{}, After: map[string]string{}}
	before, err := s.Store.Access(ctx, emails)
	if err != nil {
		return done, err
	}
	if len(before) < len(emails) {
		return done, ErrNoPerson
	}
	next := make([]Access, 0, len(before))
	for _, a := range before {
		want := edit(a)
		if !sameAccess(a, want) {
			done.Before, next = append(done.Before, a), append(next, want)
		}
	}
	change := func(snap *Snapshot) {
		for _, a := range next {
			snap.Assigned[a.Email], snap.Roles[a.Email], snap.NoAccess[a.Email] = a.personas(), a.roles(), a.NoAccess
		}
	}
	err = s.KeepAnAdmin(ctx, Change{People: change}, func(ctx context.Context) error {
		if len(emails) == 1 {
			if err := s.checkVersion(ctx, emails[0]); err != nil {
				return err
			}
		}
		return s.Store.PutAccess(ctx, done.Before, next)
	})
	if err != nil {
		return Edited{Before: []Access{}}, err
	}
	for _, a := range next {
		done.After[a.Email] = s.Version(a.Email)
	}
	return done, nil
}

func sameAccess(a, b Access) bool {
	return a.NoAccess == b.NoAccess && sameSet(a.personas(), b.personas()) && sameSet(a.roles(), b.roles())
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// UndoAccess gives people the access they had before an edit, unless somebody
// changed one of them since: that is a basedon.StaleError.
func (s *Service) UndoAccess(ctx context.Context, e Edited) error {
	was := make(map[string]Access, len(e.Before))
	emails := make([]string, 0, len(e.Before))
	for _, a := range e.Before {
		if s.Version(a.Email) != e.After[a.Email] {
			return &basedon.StaleError{}
		}
		was[a.Email], emails = a, append(emails, a.Email)
	}
	_, err := s.putAccess(basedon.Without(ctx), emails, func(a Access) Access { return was[a.Email] })
	return err
}

// ErrAccessChanged is answered when the access of a person changed while an
// edit of it was being made.
var ErrAccessChanged = &basedon.StaleError{}

// Access reads what administrators set for the people at emails; one the
// directory does not hold is left out.
func (s *Store) Access(ctx context.Context, emails []string) ([]Access, error) {
	return readAccess(ctx, s.db, emails, "")
}

// querier is the database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readAccess(ctx context.Context, on querier, emails []string, lock string) ([]Access, error) {
	out := []Access{}
	index := map[string]int{}
	err := eachRow(ctx, on, `SELECT email, no_access, COALESCE(no_access_by, ''), no_access_at FROM users
		WHERE email = ANY($1) ORDER BY email`+lock, emails, func(rows *sql.Rows) error {
		a := Access{Personas: []AssignedPersona{}, Roles: []AssignedRole{}}
		var at sql.NullTime
		if err := rows.Scan(&a.Email, &a.NoAccess, &a.NoAccessBy, &at); err != nil {
			return fmt.Errorf("a row: %w", err)
		}
		a.NoAccessAt = timePtr(at)
		index[a.Email] = len(out)
		out = append(out, a)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = eachRow(ctx, on, `SELECT email, 'persona', persona, assigned_by, assigned_at FROM user_personas WHERE email = ANY($1)
		UNION ALL SELECT email, 'role', role, assigned_by, assigned_at FROM user_roles WHERE email = ANY($1) ORDER BY 1, 2, 3`, emails,
		func(rows *sql.Rows) error {
			var email, kind, name, by string
			var at sql.NullTime
			if err := rows.Scan(&email, &kind, &name, &by, &at); err != nil {
				return fmt.Errorf("a row: %w", err)
			}
			i, known := index[email]
			switch {
			case !known:
			case kind == "role":
				out[i].Roles = append(out[i].Roles, AssignedRole{Role: name, By: by, At: timePtr(at)})
			default:
				out[i].Personas = append(out[i].Personas, AssignedPersona{Persona: name, By: by, At: timePtr(at)})
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func eachRow(ctx context.Context, on querier, query string, emails []string, scan func(*sql.Rows) error) error {
	rows, err := on.QueryContext(ctx, query, pq.Array(emails))
	if err != nil {
		return fmt.Errorf(errReadingPeople, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf(errReadingPeople, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf(errReadingPeople, err)
	}
	return nil
}

// PutAccess replaces the access before by the access next, for all people or
// for none: it is refused when one of them no longer has what before says.
func (s *Store) PutAccess(ctx context.Context, before, next []Access) error {
	emails := make([]string, 0, len(before))
	for _, a := range before {
		emails = append(emails, a.Email)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		now, err := readAccess(ctx, tx, emails, " FOR UPDATE")
		if err != nil {
			return err
		}
		if !slices.EqualFunc(now, before, func(a, b Access) bool { return a.Email == b.Email && sameAccess(a, b) }) {
			return ErrAccessChanged
		}
		for _, table := range []string{`DELETE FROM user_personas WHERE email = ANY($1)`, `DELETE FROM user_roles WHERE email = ANY($1)`} {
			if _, err := tx.ExecContext(ctx, table, pq.Array(emails)); err != nil {
				return fmt.Errorf("changing access: %w", err)
			}
		}
		return putAll(ctx, tx, next)
	})
}

func putAll(ctx context.Context, tx *sql.Tx, all []Access) error {
	for _, a := range all {
		if err := putOne(ctx, tx, a); err != nil {
			return fmt.Errorf("changing access: %w", err)
		}
	}
	return nil
}

func putOne(ctx context.Context, tx *sql.Tx, a Access) error {
	if _, err := tx.ExecContext(ctx, `UPDATE users SET no_access = $2, no_access_by = NULLIF($3, ''), no_access_at = $4, updated_at = NOW()
		WHERE email = $1`, a.Email, a.NoAccess, a.NoAccessBy, a.NoAccessAt); err != nil {
		return fmt.Errorf("setting No access: %w", err)
	}
	for _, p := range a.Personas {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_personas (email, persona, assigned_by, assigned_at)
			VALUES ($1, $2, $3, COALESCE($4, NOW()))`, a.Email, p.Persona, p.By, p.At); err != nil {
			return fmt.Errorf("assigning a persona: %w", err)
		}
	}
	for _, r := range a.Roles {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_roles (email, role, assigned_by, assigned_at)
			VALUES ($1, $2, $3, COALESCE($4, NOW()))`, a.Email, r.Role, r.By, r.At); err != nil {
			return fmt.Errorf("assigning a role: %w", err)
		}
	}
	return nil
}
