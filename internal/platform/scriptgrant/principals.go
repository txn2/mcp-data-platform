package scriptgrant

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
)

// ErrNoSuchPrincipal refuses access for a name nothing has.
var ErrNoSuchPrincipal = errors.New("nothing has this name")

// Principal is a persona, an API key or a role that can be given access.
type Principal struct {
	Kind string `json:"principal_kind" example:"persona"`
	Name string `json:"principal" example:"store-managers"`
	// DisplayName is a persona's name for people.
	DisplayName string `json:"display_name,omitempty" example:"Store managers"`
	// People is how many hold the persona, or had the role when they last
	// signed in. A key has none.
	People *int `json:"people,omitempty" example:"12"`
	// Note says which key is meant where the configuration file has another one
	// of the same name.
	Note string `json:"note,omitempty" example:"The configuration file has a key of this name too. Access goes to the key that was made in the portal."`
	// LastUsedAt is when a key last made a call that the platform recorded.
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Persona is one persona, as the platform's registry has it.
type Persona struct {
	Name, DisplayName string
	People            int
}

// Directory knows who can be given access. Its answer names every persona, key
// and role, so it is for a person who may give access to an automation.
type Directory struct {
	DB *sql.DB
	// Personas are the personas there are, each with its number of people.
	Personas func(ctx context.Context) []Persona
	// FileKeys are the names of the keys in the configuration file.
	FileKeys []string
}

const (
	// keysSQL reads the keys that are nobody's own: a person's key acts as that
	// person, so access given to the key would never be used.
	keysSQL = `SELECT k.name, k.stored AND k.name = ANY($1::text[]), seen.last_active_at FROM (
		SELECT name, bool_or(stored) AS stored, COALESCE(max(acts_as) FILTER (WHERE stored), name) AS acts_as
		  FROM (SELECT name, TRUE AS stored, acts_as FROM api_keys WHERE user_email = ''
			UNION ALL SELECT unnest($1::text[]), FALSE, NULL) every GROUP BY name) k
		LEFT JOIN LATERAL (SELECT last_active_at FROM audit_sessions WHERE user_id = 'apikey:' || k.acts_as
			ORDER BY last_active_at DESC LIMIT 1) seen ON TRUE ORDER BY k.name`
	rolesSQL = `SELECT role, count(DISTINCT email) FROM (
		SELECT u.email, r.role FROM users u CROSS JOIN LATERAL jsonb_array_elements_text(u.roles) r(role)
		UNION ALL SELECT email, role FROM user_roles) held WHERE role <> '' GROUP BY role ORDER BY role`
)

// All is every persona, key and role, in that order and each by name.
func (d Directory) All(ctx context.Context) ([]Principal, error) {
	var personas, keys, roles []Principal
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		for _, p := range d.Personas(gctx) {
			personas = append(personas, Principal{Kind: KindPersona, Name: p.Name, DisplayName: p.DisplayName, People: &p.People})
		}
		return nil
	})
	g.Go(func() (err error) {
		keys, err = d.read(gctx, keysSQL, []any{pq.Array(slices.Concat([]string{}, d.FileKeys))}, func(rows *sql.Rows) (Principal, error) {
			p := Principal{Kind: KindAPIKey}
			var both bool
			if err := rows.Scan(&p.Name, &both, &p.LastUsedAt); err != nil {
				return p, fmt.Errorf("a key: %w", err)
			}
			if both {
				p.Note = "The configuration file has a key of this name too. Access goes to the key that was made in the portal."
			}
			return p, nil
		})
		return err
	})
	g.Go(func() (err error) {
		roles, err = d.read(gctx, rolesSQL, nil, func(rows *sql.Rows) (Principal, error) {
			p := Principal{Kind: KindRole, People: new(int)}
			if err := rows.Scan(&p.Name, p.People); err != nil {
				return p, fmt.Errorf("a role: %w", err)
			}
			return p, nil
		})
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading who can be given access: %w", err)
	}
	slices.SortFunc(personas, func(a, b Principal) int { return cmp.Compare(a.label(), b.label()) })
	return slices.Concat([]Principal{}, personas, keys, roles), nil
}

func (p Principal) label() string { return strings.ToLower(cmp.Or(p.DisplayName, p.Name)) }

func (d Directory) read(ctx context.Context, query string, args []any, scan func(*sql.Rows) (Principal, error)) ([]Principal, error) {
	rows, err := d.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Principal
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading: %w", err)
	}
	return out, nil
}

// Check refuses a grant to something that does not exist.
func Check(known []Principal, grants []Grant) error {
	for _, g := range grants {
		if Find(known, g) == nil {
			return fmt.Errorf("there is no %s named %q, so nobody was given access: %w", kindName(g.Kind), g.Principal, ErrNoSuchPrincipal)
		}
	}
	return nil
}

// Find is the principal a grant names, nil when it no longer exists.
func Find(known []Principal, g Grant) *Principal {
	i := slices.IndexFunc(known, func(p Principal) bool { return p.Kind == g.Kind && p.Name == g.Principal })
	if i < 0 {
		return nil
	}
	return &known[i]
}

func kindName(kind string) string {
	if kind == KindAPIKey {
		return "API key"
	}
	return kind
}
