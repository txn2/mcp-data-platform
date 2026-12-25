// Package apiwire composes the operation browser's read surface from the
// registries a deployment holds: which connections a caller reaches, which
// toolkit answers for one, and how a caller's identity reaches the route
// policy.
//
// It is a package of its own rather than another file in the composition root
// because that root is at its size budget, and it takes the registries and the
// portal's already-built auth chain as inputs rather than the platform facade,
// which is the boundary every other adapter under internal/httpserver keeps.
package apiwire

import (
	"context"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/apidocs"
	"github.com/txn2/mcp-data-platform/internal/apireference"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apishttp"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// Deps are what the browser needs to answer for one caller. The registries are
// held rather than snapshotted, so a connection added or a persona edited
// through the admin API takes effect on the next request.
type Deps struct {
	// Toolkits is the live toolkit registry. Nil leaves the routes unmounted.
	Toolkits *registry.Registry
	// Personas resolves a persona's connection rules. Nil denies every named
	// connection, matching the fail-closed action path.
	Personas *persona.Registry
	// Resolver maps a caller's roles to their persona. Nil leaves every caller
	// without one, which reaches nothing.
	Resolver portal.PersonaResolver
	// AdminRoles are the roles the admin persona is granted, read only when
	// IsAdmin is nil.
	AdminRoles []string
	// IsAdmin is the platform's one administrator rule (#2228), which makes a
	// caller's reach over this surface unrestricted.
	IsAdmin func(roles []string) bool
	// Stored is the connection store, which is what says a connection exists.
	// Nil lists what this process serves, which in a multi-replica deployment
	// is a different answer per replica (#1757).
	Stored connview.StoreLister
	// Pages serves the pages of operations (#3424, #3425): what it runs calls
	// with and where it reads catalogs. AdminWrap is nil without the
	// administration.
	Pages     *apibrowse.API
	AdminWrap func(http.Handler) http.Handler
}

// Mount registers the browser's routes on mux behind the portal's own
// authentication and persona gate.
//
// The routes are mounted whether or not an api-gateway toolkit is loaded. An
// absent route under /api/v1 falls through to the MCP root handler, which
// answers 401 to a browser fetch carrying only a session cookie, and the portal
// client turns a 401 into a redirect to the login screen. A deployment with no
// api connections must answer "you reach none", which is the empty state the
// page renders, rather than throwing its reader out of the portal.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, deps Deps) {
	lister := connreach.New(connreach.Deps{
		Toolkits: deps.Toolkits, Personas: deps.Personas, Stored: deps.Stored,
	})
	if lister == nil {
		return
	}
	apireference.Mount(mux, wrap, apidocs.SwaggerJSON) // the portal's own routes (#3460)
	apishttp.New(apishttp.Deps{
		Caller:      callerResolver(deps),
		Connections: connectionEnumerator(lister),
		Locate:      browserLocator(deps.Toolkits),
		Elevate:     elevate,
	}).Register(mux, wrap)
	if deps.Pages != nil {
		pagesFor(deps, lister).Mount(mux, wrap, deps.AdminWrap)
	}
}

// pagesFor is the pages of operations over what a caller reaches.
func pagesFor(deps Deps, lister *connreach.Lister) *apibrowse.API {
	caller, enumerate, out := callerResolver(deps), connectionEnumerator(lister), deps.Pages
	out.Reach = func(r *http.Request) (context.Context, []apibrowse.Connection, bool) {
		c := caller(r)
		if c == nil {
			return nil, nil, false
		}
		conns := []apibrowse.Connection{}
		for _, conn := range enumerate(r.Context(), c) {
			if conn.Kind == apigatewaykit.Kind || conn.Kind == graphqlkit.Kind {
				conns = append(conns, apibrowse.Connection{Name: conn.Name, Kind: conn.Kind, Description: conn.Description})
			}
		}
		return elevate(r.Context(), c), conns, true
	}
	out.Open = func(ctx context.Context, c apibrowse.Connection) (apibrowse.Reader, bool) {
		if kit := serving[*graphqlkit.Toolkit](ctx, deps.Toolkits, graphqlkit.Kind, c); kit != nil {
			return apibrowse.GraphQL{Kit: kit, Name: c.Name}, true
		}
		if kit := serving[*apigatewaykit.Toolkit](ctx, deps.Toolkits, apigatewaykit.Kind, c); kit != nil {
			return apibrowse.REST{Kit: kit, Name: c.Name}, true
		}
		return nil, false
	}
	out.Fill = func(ctx context.Context, c *apibrowse.Connection) bool { return fill(ctx, deps.Toolkits, c) }
	out.Whole = func(ctx context.Context, c *apibrowse.Connection) (context.Context, apibrowse.Reader, bool) {
		return whole(ctx, deps, out.Catalogs, c)
	}
	return out
}

// whole reads what a connection describes without the rules of a persona: the
// schema a GraphQL connection holds, and the catalog of an API. An API without
// a catalog has them in its settings, and is read as the administrators' persona.
func whole(ctx context.Context, deps Deps, catalogs *apibrowse.Catalogs, c *apibrowse.Connection) (context.Context, apibrowse.Reader, bool) {
	toolkits := deps.Toolkits
	ctx = elevate(ctx, &apishttp.Caller{Roles: deps.AdminRoles, IsAdmin: true})
	if !fill(ctx, toolkits, c) {
		return nil, nil, false
	}
	if kit := serving[*graphqlkit.Toolkit](ctx, toolkits, graphqlkit.Kind, *c); kit != nil {
		held, err := kit.Held(ctx, c.Name)
		if err != nil || held.Schema == nil {
			return ctx, apibrowse.None{}, err == nil
		}
		return ctx, apibrowse.OfSchema(held), true
	}
	kit := serving[*apigatewaykit.Toolkit](ctx, toolkits, apigatewaykit.Kind, *c)
	if kit == nil {
		return nil, nil, false
	}
	if id := kit.CatalogOf(ctx, c.Name); id != "" && catalogs != nil {
		if r, err := catalogs.Open(ctx, id); err == nil {
			return ctx, r, true
		}
	}
	return ctx, apibrowse.REST{Kit: kit, Name: c.Name}, true
}

// serving is the live toolkit of a kind that serves c, nil when c is of
// another kind or none does.
func serving[T interface {
	comparable
	ServesConnection(ctx context.Context, name string) bool
}](ctx context.Context, toolkits *registry.Registry, kind string, c apibrowse.Connection) (none T) {
	if c.Kind != kind {
		return none
	}
	for _, tk := range toolkits.GetByKind(kind) {
		if kit, ok := tk.(T); ok && kit.ServesConnection(ctx, c.Name) {
			return kit
		}
	}
	return none
}

func fill(ctx context.Context, toolkits *registry.Registry, c *apibrowse.Connection) bool {
	if kit := serving[*graphqlkit.Toolkit](ctx, toolkits, graphqlkit.Kind, *c); kit != nil {
		b, err := kit.Browse(ctx, c.Name)
		if err != nil {
			return false
		}
		c.URL, c.Listed, c.Operations = b.Endpoint, b.Schema != nil, len(b.Operations)
		return true
	}
	kit := serving[*apigatewaykit.Toolkit](ctx, toolkits, apigatewaykit.Kind, *c)
	if kit == nil {
		return false
	}
	b, err := kit.BrowseConnection(ctx, c.Name)
	if err != nil {
		return false
	}
	c.URL, c.Listed, c.Operations = b.BaseURL, b.CatalogID != "", b.OperationCount
	return true
}

// callerResolver turns the portal user the auth chain left on the context into
// the caller a listing is narrowed to.
func callerResolver(deps Deps) func(*http.Request) *apishttp.Caller {
	return func(r *http.Request) *apishttp.Caller {
		user := portal.GetUser(r.Context())
		if user == nil {
			return nil
		}
		c := &apishttp.Caller{
			UserID: user.UserID, Email: user.Email, Roles: user.Roles,
			IsAdmin: deps.adminRule()(user.Roles),
		}
		if deps.Resolver != nil {
			if info := deps.Resolver(user.Roles); info != nil {
				c.Persona = info.Name
			}
		}
		return c
	}
}

// adminRule is IsAdmin, or holding one of AdminRoles when none is wired.
func (d Deps) adminRule() func([]string) bool {
	if d.IsAdmin != nil {
		return d.IsAdmin
	}
	return func(roles []string) bool { return rolesIntersect(roles, d.AdminRoles) }
}

// rolesIntersect reports whether any of the caller's roles is an admin role.
func rolesIntersect(userRoles, adminRoles []string) bool {
	return slices.ContainsFunc(userRoles, func(role string) bool {
		return slices.Contains(adminRoles, role)
	})
}

// connectionEnumerator adapts the shared connection enumeration. It is
// connreach's, which is also what a script's connection picker is filled from,
// so one question about what a caller reaches has one answer.
func connectionEnumerator(
	lister *connreach.Lister,
) func(context.Context, *apishttp.Caller) []apishttp.Connection {
	return func(ctx context.Context, caller *apishttp.Caller) []apishttp.Connection {
		conns := lister.ForPersona(ctx, caller.Persona, caller.IsAdmin)
		out := make([]apishttp.Connection, 0, len(conns))
		for _, c := range conns {
			out = append(out, apishttp.Connection{
				Name: c.Name, Kind: c.Kind, Description: c.Description,
			})
		}
		return out
	}
}

// browserLocator finds the live api-gateway toolkit serving one connection. The
// registry is read per request rather than snapshotted, so a connection added
// through the admin API is browsable without a restart.
func browserLocator(toolkits *registry.Registry) func(string) apishttp.OperationBrowser {
	return func(connection string) apishttp.OperationBrowser {
		for _, tk := range toolkits.GetByKind(apigatewaykit.Kind) {
			api, ok := tk.(*apigatewaykit.Toolkit)
			// ServesConnection, not HasConnection: a connection saved on
			// another replica is in the connection store before that save
			// returns and reaches this one over the reload bus some time
			// after, and this answers from the store in between (#1746).
			// The locator carries no context of its own, and the read it
			// may make is a primary-key lookup shared across callers.
			if ok && api.ServesConnection(context.Background(), connection) {
				return api
			}
		}
		return nil
	}
}

// elevate puts the caller on the context the route policy reads roles from, so
// an operation this surface shows is one that caller's tool call could also
// reach.
func elevate(ctx context.Context, c *apishttp.Caller) context.Context {
	return middleware.WithPreAuthenticatedUser(ctx, &middleware.UserInfo{
		UserID: c.UserID, Email: c.Email, Roles: c.Roles,
	})
}
