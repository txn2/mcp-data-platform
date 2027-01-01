// Package applicationwire mounts applications on the portal (#2411, #2412):
// the service and bundler assembled from the platform's stores, behind the
// portal's authentication, with the caller read from the portal session.
package applicationwire

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/apppages"
	"github.com/txn2/mcp-data-platform/internal/application/apprunrole"
	"github.com/txn2/mcp-data-platform/internal/application/appsecretpage"
	"github.com/txn2/mcp-data-platform/internal/application/appsignin"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/appwire"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epaddr"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/site/sitepart"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// errNoKit is a schema read with no application database toolkit registered.
var errNoKit = errors.New("no application database toolkit is registered")

// Mount registers the portal application routes behind wrap. Nothing without
// a database.
// gate is the save gate the portal's script editor saves through, which an
// import puts each script through (#2476).
func Mount(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler, isAdmin func([]string) bool, gate *scriptsave.Gate) {
	if p == nil || p.DB() == nil {
		return
	}
	d := appwire.Deps{
		DB: p.DB(), Toolkits: p.ToolkitRegistry(), Bucket: p.Config().Portal.S3Bucket, Prefix: p.Config().Portal.S3Prefix,
	}
	if s := p.PortalAssetStore(); s != nil {
		d.Assets = s
	}
	if v := p.PortalVersionStore(); v != nil {
		d.AssetVersions = v
	}
	if c := p.PortalS3Client(); c != nil {
		d.Blobs = c
	}
	var commands *epcmd.Handler
	if e := p.Endpoints(); e != nil {
		commands = e.Commands
	}
	d.Handlers = scripthandler.New(p.DB(), commands, scriptstore.New(p.DB()), connid.CallNamesOver(p.ToolkitRegistry()))
	// The site service manage_application reads, so a site part added here
	// is checked, listed, pinned and released as it is there (#2613).
	if e := p.Endpoints(); e != nil && e.Sites != nil {
		d.Sites = sitepart.Sites{Service: e.Sites.Service}
		d.Contracts = e.Sites.Contracts()
	}
	if gate != nil {
		d.SaveGate, d.Recordings = gate, gate.Recordings
	}
	if enc := p.RestEncryptor(); enc != nil {
		d.Sealer = enc
	}
	lister := connreach.New(connreach.Deps{Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(), Stored: platform.StoredConnections(p)})
	src := databaseSources{
		reach:   lister.ForPersona,
		persona: func(roles []string) string { return personaOf(p, roles) },
		schemas: readSchemas(func() *postgreskit.Toolkit { return appwire.Live(p.ToolkitRegistry()) }),
		held:    appstore.New(p.DB()).List,
	}
	d.Reach = apprunrole.ReachVia(lister, func(roles []string) string { return personaOf(p, roles) })
	if e := p.Endpoints(); e != nil && e.Identity != nil {
		d.Identity, d.IdentityApprovals = e.Identity, e.Approvals
		d.PersonaOf = func(roles []string) string { return personaOf(p, roles) }
	}
	if e := p.Endpoints(); e != nil && e.Approvals != nil {
		d.RenameApprovals = e.Approvals
	}
	d.Audit = p.Audit().Logger()
	register(mux, wrap, d, routes{
		isAdmin: isAdmin, audit: p.Audit().Logger(), databases: src.choices,
		viewAsset: assetViewer(p.PortalShareStore(), isAdmin), endpoints: endpointsOf(p), secrets: secretsOf(p.Endpoints()),
		reaches:   reaches(lister, func(roles []string) string { return personaOf(p, roles) }),
		origins:   originsOf(p.Endpoints()),
		personaOf: func(roles []string) string { return personaOf(p, roles) },
	})
}

// secretsOf is the Secrets panel's service, nil without endpoints: a typed
// nil would answer the panel's routes with a panic.
func secretsOf(e *epwire.Endpoints) apphttp.Secrets {
	if e != nil && e.AppSecrets != nil {
		return e.AppSecrets
	}
	return nil
}

// endpointsOf is, by environment, the endpoints an application's environments
// serve and every URL each answers at (#2822), read through epaddr, the one
// computation manage_script handler_list's url reads; nil without endpoints.
func endpointsOf(p *platform.Platform) func(context.Context, *application.Application) map[string][]epaddr.Endpoint {
	e := p.Endpoints()
	if e == nil {
		return nil
	}
	scripts := scriptstore.New(p.DB())
	return endpointSource(e, func(ctx context.Context, id string) string {
		if sc, err := scripts.GetByID(ctx, id); err == nil {
			return sc.Name
		}
		return ""
	})
}

// endpointSource reads an application's endpoints from the platform's
// bindings, on the platform host the endpoint commands report and the site
// runtime's hosts; nil without bindings.
func endpointSource(e *epwire.Endpoints, scriptName func(context.Context, string) string) func(context.Context, *application.Application) map[string][]epaddr.Endpoint {
	if e.Bindings == nil {
		return nil
	}
	baseURL := ""
	if e.Commands != nil {
		baseURL = e.Commands.BaseURL
	}
	src := epaddr.Source{
		ByScript:   e.Bindings.ByScript,
		ScriptName: scriptName,
		Hosts: func(ctx context.Context, a *application.Application) epaddr.Hosts {
			h := epaddr.Hosts{}
			if e.Sites != nil {
				h = e.Sites.EndpointHosts(ctx, a)
			}
			h.BaseURL = baseURL
			return h
		},
	}
	return func(ctx context.Context, a *application.Application) map[string][]epaddr.Endpoint {
		return epaddr.ForApplication(ctx, src, a)
	}
}

// routes is what the routes are mounted with besides the stores.
type routes struct {
	isAdmin   func([]string) bool
	audit     middleware.AuditLogger
	databases func(*http.Request, application.Actor) []apphttp.DatabaseChoice
	viewAsset appsvc.AssetViewer
	endpoints func(context.Context, *application.Application) map[string][]epaddr.Endpoint
	secrets   apphttp.Secrets
	reaches   func(context.Context, application.Actor) []string
	personaOf func(roles []string) string
	origins   func(ctx context.Context, a *application.Application, env string) []string
}

// assetViewer reports whether the portal caller on ctx opens an asset, by
// the portal's own view rule (#2527): its owner, an administrator, or a person
// a share or a shared collection reaches. With no share store, only the first
// two.
func assetViewer(shares portaldomain.ShareStore, isAdmin func([]string) bool) appsvc.AssetViewer {
	c := access.New(access.Config{Shares: shares, AdminRule: isAdmin})
	return func(ctx context.Context, asset *portaldomain.Asset) bool {
		user := portal.GetUser(ctx)
		if user == nil || asset == nil {
			return false
		}
		if shares == nil {
			return c.CanManageAsset(asset, user)
		}
		return c.CanViewAsset(ctx, asset.ID, asset, user)
	}
}

// personaOf is the persona a caller's roles resolve to, "" for none.
func personaOf(p *platform.Platform, roles []string) string {
	if pr := p.PersonaRegistry(); pr != nil {
		if per, ok := pr.GetForRoles(roles); ok && per != nil {
			return per.Name
		}
	}
	return ""
}

// register assembles the service and bundler over d and mounts the routes.
func register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d appwire.Deps, r routes) {
	svc := appwire.Service(d)
	if svc == nil {
		return
	}
	actor := Actor(r.isAdmin)
	jobs := jobsOf(d, actor)
	jobs.Mount(mux, wrap, administrator(actor))
	apppages.Mount(mux, wrap, pagesOf(svc, d, r))
	appsignin.Mount(mux, wrap, signInOf(svc, d, r))
	appsecretpage.Mount(mux, wrap, secretsPageOf(d, r))
	long := func(h http.Handler) http.Handler { return wrap(jobs.Async(h)) }
	apphttp.Register(mux, long, apphttp.Config{
		Service: svc, Bundles: appwire.Bundler(svc, d), Actor: actor, Audit: r.audit, Databases: r.databases,
		ViewAsset: r.viewAsset, Endpoints: r.endpoints, Renamer: appwire.Renamer(svc, d), Secrets: r.secrets,
	})
}

// Actor is the portal caller as an application actor, nil when signed out.
func Actor(isAdmin func([]string) bool) func(r *http.Request) *application.Actor {
	return func(r *http.Request) *application.Actor {
		user := portal.GetUser(r.Context())
		if user == nil {
			return nil
		}
		return &application.Actor{Email: user.Email, Admin: isAdmin(user.Roles), Subject: user.UserID, Roles: user.Roles}
	}
}
