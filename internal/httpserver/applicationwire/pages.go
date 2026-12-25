package applicationwire

import (
	"context"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appjobs"
	"github.com/txn2/mcp-data-platform/internal/application/apppages"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/appsecretpage"
	"github.com/txn2/mcp-data-platform/internal/application/appsignin"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/appwire"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epaddr"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/migrationstore"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// jobsOf runs the long requests of applications as jobs, their answers sealed
// with the platform's key.
func jobsOf(d appwire.Deps, actor func(*http.Request) *application.Actor) *appjobs.Runner {
	store := appjobs.Postgres{DB: d.DB}
	if s, ok := d.Sealer.(appjobs.Sealer); ok {
		store.Sealer = s
	}
	return appjobs.New(store, func(r *http.Request) string {
		if a := actor(r); a != nil {
			return a.Email
		}
		return ""
	})
}

// administrator tells an administrator's request.
func administrator(actor func(*http.Request) *application.Actor) func(*http.Request) bool {
	return func(r *http.Request) bool {
		a := actor(r)
		return a != nil && a.Admin
	}
}

// pagesOf is what the application pages read.
func pagesOf(svc *appsvc.Service, d appwire.Deps, r routes) apppages.Config {
	cfg := apppages.Config{
		DB: d.DB, Service: svc, Actor: Actor(r.isAdmin), Audit: r.audit,
		Names: user.NewPostgresStore(d.DB).Names, NameHeld: appstore.New(d.DB).NameHeld,
		Schema:  &appschema.Schema{Kit: appwire.Kit(d.Toolkits), Store: migrationstore.New(d.DB)},
		Reaches: r.reaches, Origins: r.origins,
	}
	if d.Contracts != nil {
		cfg.Serves = func(ctx context.Context, site, env string) (int, error) {
			n, _, err := d.Contracts.ServedContract(ctx, site, env)
			return n, err
		}
	}
	return cfg
}

// reaches is the names of the connections a caller may use.
func reaches(lister *connreach.Lister, personaOf func(roles []string) string) func(context.Context, application.Actor) []string {
	return func(ctx context.Context, actor application.Actor) []string {
		conns := lister.ForPersona(ctx, personaOf(actor.Roles), actor.Admin)
		out := make([]string, 0, len(conns))
		for _, c := range conns {
			out = append(out, c.Name)
		}
		return out
	}
}

// signInOf is what the sign-in of an environment reads.
func signInOf(svc *appsvc.Service, d appwire.Deps, r routes) appsignin.Config {
	return appsignin.Config{
		DB: d.DB, Actor: Actor(r.isAdmin), Audit: r.audit, Find: svc.Find, Service: d.Identity,
		Origins: r.origins, Secrets: secretstore.NewStore(d.DB, nil).List, PersonaOf: d.PersonaOf,
	}
}

// originsOf is where people open an environment of an application: the sites
// that call it, and for the last one the application's own addresses.
func originsOf(e *epwire.Endpoints) func(ctx context.Context, a *application.Application, env string) []string {
	return func(ctx context.Context, a *application.Application, env string) []string {
		if e == nil || e.Sites == nil {
			return nil
		}
		return originsIn(e.Sites.EndpointHosts(ctx, a), env, env == application.LastName(a))
	}
}

func originsIn(h epaddr.Hosts, env string, last bool) []string {
	out := []string{}
	add := func(origins []string) {
		for _, o := range origins {
			if !slices.Contains(out, o) {
				out = append(out, o)
			}
		}
	}
	if last {
		add(h.PageOrigins)
	}
	add(h.Sites[env])
	return out
}

// secretsPageOf is what the list of an application's secrets reads.
func secretsPageOf(d appwire.Deps, r routes) appsecretpage.Config {
	cfg := appsecretpage.Config{
		Actor: Actor(r.isAdmin), Names: user.NewPostgresStore(d.DB).Names, Reaches: r.reaches,
		Stored: secretstore.NewStore(d.DB, nil).List, PersonaOf: r.personaOf,
	}
	if r.secrets != nil {
		cfg.Panel = r.secrets.List
	}
	return cfg
}
