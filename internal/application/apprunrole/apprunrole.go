// Package apprunrole answers what the application database toolkit asks
// about the applications holding its schemas (#2539): which application
// holds a schema, and an application's run role with its password, opened
// from the sealed value the platform stored when the schema was added, for
// the pool the toolkit builds and nowhere else.
package apprunrole

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appmove"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Lookups are the two the toolkit's SetApplications takes and the one its
// SetMigrationReaders does; all nil without a database or an encryption key,
// which governs no schema.
type Lookups struct {
	Holder  func(ctx context.Context, connection, schema string) (string, error)
	RunRole func(ctx context.Context, connection, application, environment string) (role, password string, err error)
	// Reads reports whether ctx's caller may read a schema's migrations as
	// whoever may edit the application holding it does (#3180).
	Reads func(ctx context.Context, connection, schema string) bool
}

// New is the lookups over store, opening passwords with sealer.
func New(store application.Store, sealer appsvc.Sealer) Lookups {
	if store == nil || sealer == nil {
		return Lookups{}
	}
	h := hooks{store: store, sealer: sealer}
	return Lookups{Holder: h.holder, RunRole: h.runRole, Reads: h.reads}
}

// Over is New over the platform's database; empty without one.
func Over(db *sql.DB, sealer *fieldcrypt.RestFieldEncryptor) Lookups {
	if db == nil || sealer == nil {
		return Lookups{}
	}
	return New(appstore.New(db), sealer)
}

// Moves holds the application a schema belongs to while its migrations are
// applied or taken back by whichever way, one with the application's own
// releases, promotions and rollbacks (#3584).
func Moves(db *sql.DB) postgreskit.Moves {
	h := hooks{store: appstore.New(db)}
	return postgreskit.Moves{
		Hold: appmove.Over(db).Governing(func(ctx context.Context, connection, schema string) (string, error) {
			a, err := h.holding(ctx, connection, schema)
			return a.ID, err
		}),
		Still:   appmove.StillHeld,
		Schemas: h.schemas,
	}
}

type hooks struct {
	store  application.Store
	sealer appsvc.Sealer
}

// holding is the application holding schema on connection, an empty one for
// none.
func (h hooks) holding(ctx context.Context, connection, schema string) (*application.Application, error) {
	a, err := h.store.Holding(ctx, connection, schema)
	if errors.Is(err, application.ErrNotFound) {
		return &application.Application{}, nil
	}
	if err != nil {
		return &application.Application{}, err
	}
	return a, nil
}

// holder is the name of the application holding schema on connection.
func (h hooks) holder(ctx context.Context, connection, schema string) (string, error) {
	a, err := h.holding(ctx, connection, schema)
	return a.Name, err
}

// schemas is every schema the application holding schema applies its
// migrations to, the one they are kept under first; none for a schema no
// application holds.
func (h hooks) schemas(ctx context.Context, connection, schema string) ([]string, error) {
	a, err := h.holding(ctx, connection, schema)
	if err != nil || a.Schema == "" {
		return nil, err
	}
	out := []string{a.Schema}
	for i := range a.Environments {
		if s := application.EnvironmentSchema(a, &a.Environments[i]); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// reads reports whether the caller may edit the application holding schema
// on connection, which shows its migrations to whoever may. A holder that
// cannot be read is nobody's.
func (h hooks) reads(ctx context.Context, connection, schema string) bool {
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok {
		return false
	}
	a, err := h.store.Holding(ctx, connection, schema)
	return err == nil && a.MayEdit(application.Actor{Email: caller.Email, Admin: caller.IsAdmin})
}

// runRole is the run role of the schema the application's environment env
// runs in on connection ("" for the last, #2709), its password opened only
// for the binding it was sealed under; role "" for none.
func (h hooks) runRole(ctx context.Context, connection, applicationID, env string) (role, password string, err error) {
	rr, err := h.store.RunRoleIn(ctx, applicationID, env)
	if errors.Is(err, application.ErrNoRunRole) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if rr.Connection != connection {
		return "", "", nil
	}
	password, err = h.sealer.OpenBound(appsvc.RunRoleBinding(applicationID, rr.Connection, rr.Schema, rr.Role), rr.SealedPassword)
	if err != nil {
		return "", "", fmt.Errorf("opening the run role's password: %w", err)
	}
	return rr.Role, password, nil
}

// ReachVia is the application database connections an actor may hold a schema
// on: the appdb connections their persona reaches, every one for an
// administrator.
func ReachVia(lister *connreach.Lister, personaOf func(roles []string) string) func(ctx context.Context, actor application.Actor) ([]string, error) {
	if lister == nil {
		return nil
	}
	return func(ctx context.Context, actor application.Actor) ([]string, error) {
		out := []string{}
		for _, c := range lister.ForPersona(ctx, personaOf(actor.Roles), actor.Admin) {
			if c.Kind == postgreskit.Kind {
				out = append(out, c.Name)
			}
		}
		return out, nil
	}
}

// Reach is ReachVia over the live toolkits, the persona registry and the
// stored connections.
func Reach(toolkits *registry.Registry, personas *persona.Registry, stored connview.StoreLister) func(ctx context.Context, actor application.Actor) ([]string, error) {
	lister := connreach.New(connreach.Deps{Toolkits: toolkits, Personas: personas, Stored: stored})
	return ReachVia(lister, func(roles []string) string {
		if personas == nil {
			return ""
		}
		if p, ok := personas.GetForRoles(roles); ok && p != nil {
			return p.Name
		}
		return ""
	})
}

// SessionApplications is what a script session asks about applications
// (#2539): the application whose run role a script's statements log in as,
// and the application holding a schema. Its zero value without a database.
func SessionApplications(db *sql.DB) scriptsession.Applications {
	if db == nil {
		return scriptsession.Applications{}
	}
	store := appstore.New(db)
	return scriptsession.Applications{
		RunAs: func(ctx context.Context, scriptID, connection string) (string, error) {
			a, err := store.Owning(ctx, application.KindScript, scriptID)
			if errors.Is(err, application.ErrNotFound) {
				return "", nil
			}
			if err != nil {
				return "", fmt.Errorf("reading the application of script %q: %w", scriptID, err)
			}
			if a.Connection != connection {
				return "", nil
			}
			return a.ID, nil
		},
		Schema: func(ctx context.Context, applicationID, environment, connection string) (string, error) {
			return environmentSchema(ctx, store, applicationID, environment, connection)
		},
		Holder: func(ctx context.Context, connection, schema string) (id, name string) {
			a, err := store.Holding(ctx, connection, schema)
			if err != nil {
				return "", ""
			}
			return a.ID, a.Name
		},
	}
}

// environmentSchema is the schema the application's environment runs in on
// connection, the one its run role reads and writes (#3164); "" for none.
func environmentSchema(ctx context.Context, store interface {
	RunRoleIn(ctx context.Context, applicationID, env string) (*application.RunRole, error)
}, applicationID, environment, connection string,
) (string, error) {
	rr, err := store.RunRoleIn(ctx, applicationID, environment)
	if errors.Is(err, application.ErrNoRunRole) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the schema of application %q: %w", applicationID, err)
	}
	if rr.Connection != connection {
		return "", nil
	}
	return rr.Schema, nil
}
