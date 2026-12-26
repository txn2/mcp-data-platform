// Package endpointwire mounts endpoints (#2170) on the platform's mux: the
// /endpoints/{name}/... routes and the bot check's, which authenticate a
// signed-in caller the way the portal does (a browser session, CSRF-checked
// on a write, or an API key), and the bot check's settings behind the admin
// API.
package endpointwire

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/botcheckapi"
	"github.com/txn2/mcp-data-platform/internal/admin/endpointapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcall"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epformpage"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eppreview"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epsent"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/savegatewire"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// Mount registers the routes. A deployment with no database has no
// endpoints and mounts nothing. The settings routes are mounted where the
// admin API is on, behind adminAuth.
func Mount(mux *http.ServeMux, p *platform.Platform, adminAuth func() func(http.Handler) http.Handler, author func(*http.Request) string) {
	if p == nil {
		return
	}
	e := p.Endpoints()
	if e == nil {
		return
	}
	var opts []portal.AuthenticatorOption
	if p.BrowserSessionAuth() != nil {
		opts = append(opts, portal.WithBrowserAuth(p.BrowserSessionAuth()))
	}
	var settings func(http.Handler) http.Handler
	if p.Config().Admin.IsEnabled() {
		settings = adminAuth()
	}
	reg := p.PersonaRegistry()
	personas := Personas{
		External: reg.IsExternalRoles,
		Name: func(roles []string) string {
			if found, ok := reg.GetForRoles(roles); ok {
				return found.Name
			}
			return ""
		},
		Admin: reg.AdminRule(p.Config().Admin.Persona),
	}
	// An authenticated form opened directly sends a browser to sign in
	// (#2331), where the deployment has a browser sign-in.
	var signIn, otherAccount func(string) string
	if p.BrowserSessionFlow() != nil {
		signIn = epform.LoginURL
		otherAccount = func(returnTo string) string { return epform.LoginAs(returnTo, true) }
	}
	clients, err := ratelimit.NewResolver(p.Config().Server.TrustedProxies)
	if err != nil {
		slog.Error("endpoints: server.trusted_proxies does not parse; reading the peer's address", "error", logsan.SanitizeForLog(err.Error()))
		clients, _ = ratelimit.NewResolver(nil)
	}
	e.Commands.NoTrustedProxies = len(p.Config().Server.TrustedProxies) == 0
	mountOver(mux, e, identity{
		auth: Authenticator(portal.NewAuthenticator(p.Authenticator(), opts...), personas), person: personas.Caller,
		signIn: signIn, otherAccount: otherAccount, clients: clients, trail: adminchange.Trail{Audit: p.Audit().Logger()},
		titles: epsent.New(p.DB()).Title, from: func() pageframe.Deployment { return outsidebrand.Of(p, outsidebrand.Name(p)) },
	}, settings, author)
	mountPreviews(mux, p, e)
	if settings != nil && p.DB() != nil {
		scripts := scriptstore.New(p.DB())
		endpointapi.Register(mux, settings, endpointapi.Config{
			DB: p.DB(), Bindings: e.Bindings, Checks: e.Checker.Checks.List, Script: scripts.GetByID,
			BaseURL: p.Config().Portal.PublicBaseURL,
		})
		slog.Info("Endpoints admin API on /api/v1/admin/endpoints enabled")
	}
}

// mountPreviews mounts where a form's preview answers its spec and
// submissions (#2494), run as drafts on the portal's draft runner.
func mountPreviews(mux *http.ServeMux, p *platform.Platform, e *epwire.Endpoints) {
	if e.Previews == nil || p.DB() == nil {
		return
	}
	(&eppreview.Handler{
		Store: e.Previews.Store, Scripts: scriptstore.New(p.DB()), Runner: e.Runner,
		Drafts: savegatewire.Drafts(p, savegatewire.Gate(p)), ViewerKey: epform.ViewerKey(e.Runner.FormKey),
	}).Mount(mux)
}

// identity is how a request's caller is found: the authenticator, and where a
// browser signs in (nil with no browser sign-in).
type identity struct {
	auth func(r *http.Request) (*eprun.Caller, error)
	// person is who a tool call's person is to an endpoint (#3171).
	person func(epcall.Person) (*eprun.Caller, error)
	signIn func(string) string
	// otherAccount is signIn asking which account to use.
	otherAccount func(string) string
	// titles is the name a form last gave itself, and from who the pages of
	// forms are from (#3534); nil for neither.
	titles func(ctx context.Context, endpoint string) (string, error)
	from   func() pageframe.Deployment
	// clients reads a request's client address with server.trusted_proxies (#2556).
	clients *ratelimit.Resolver
	// trail records what an administrator tries (#3521).
	trail adminchange.Trail
}

// mountOver registers the routes over the assembled feature; the settings
// routes only when settings, the admin API's authentication, is not nil.
func mountOver(mux *http.ServeMux, e *epwire.Endpoints, id identity, settings func(http.Handler) http.Handler, author func(*http.Request) string) {
	viewerKey := epform.ViewerKey(e.Runner.FormKey)
	h := &ephttp.Handler{Runner: e.Runner, Checker: e.Checker, Authenticate: id.auth, ViewerKey: viewerKey, Clients: id.clients}
	if e.Refusals != nil {
		h.Refused = e.Refusals.Refused
	}
	if e.IdentityCaller != nil {
		h.Identity = e.IdentityCaller
	}
	h.Mount(mux)
	e.Handler, e.PortalCaller = h, id.auth // an application's page origin answers through it (#2517)
	if e.Calls != nil {
		e.Calls.Serve(h, id.person)
	}
	if e.Sites != nil {
		h.SiteOrigins = e.Sites.SiteOrigins
	}
	// The page a form is rendered on (#2177, #2331). It reads the session only
	// to sign a viewer token for an authenticated form opened directly.
	page := &epformpage.Handler{Runner: e.Runner, BaseURL: e.Commands.BaseURL, ViewerKey: viewerKey, Session: id.auth, SignIn: id.signIn, OtherAccount: id.otherAccount, SiteOrigins: h.SiteOrigins, Title: id.titles, From: id.from}
	if e.Previews != nil {
		page.Previews = previewOwners{e.Previews.Store}
	}
	page.Mount(mux)
	if settings == nil {
		return
	}
	botcheckapi.Register(mux, settings, botcheckapi.Config{
		Checks: e.Checker.Checks, KeyAvailable: e.Checker.Key != nil, Secret: e.Checker.Secret, Author: author,
		Trier: botcheckapi.Trier{Trial: e.Checker.Trial, Try: botcheck.NewVerifier().Try}, Trail: id.trail,
	})
	slog.Info("Endpoints on /endpoints/ and the bot checks admin API on /api/v1/admin/bot-checks enabled")
}

// Raw routes a request under /endpoints/ with an empty or dot segment to the
// endpoint router before next (the mux) would redirect it (#2628); next alone
// where the deployment has no endpoints.
func Raw(p *platform.Platform, next http.Handler) http.Handler {
	if p == nil || p.Endpoints() == nil || p.Endpoints().Handler == nil {
		return next
	}
	return p.Endpoints().Handler.Raw(next)
}

// previewOwners reads who opened a preview, for its page.
type previewOwners struct{ store *eppreview.Store }

// Owner is the person who opened the preview, and the automation it is of.
func (o previewOwners) Owner(ctx context.Context, id string) (epformpage.Opened, error) {
	rec, err := o.store.Get(ctx, id)
	switch {
	case errors.Is(err, eppreview.ErrNotFound):
		return epformpage.Opened{}, epformpage.ErrNoPreview
	case err != nil:
		return epformpage.Opened{}, fmt.Errorf("reading a preview: %w", err)
	}
	return epformpage.Opened{Email: rec.CreatedBy, Script: rec.ScriptID}, nil
}

// portalAuth is the portal's authentication of a request.
type portalAuth interface {
	Authenticate(r *http.Request) (*portal.User, error)
}

// Personas resolves a caller's roles: whether they are an external persona's,
// the name of the persona they resolve to ("" for none), and whether the
// platform's one administrator rule says they administer it. A nil function
// answers no.
type Personas struct {
	External func(roles []string) bool
	Name     func(roles []string) string
	Admin    func(roles []string) bool
}

// Authenticator adapts the portal's authentication to an endpoint's caller,
// with whether they administer the platform, the persona their roles resolve
// to and the API key's name, which an authenticated endpoint admits by
// (#2259). The portal reports an
// error only for a browser session refused its CSRF token, which is the
// caller's credential refused rather than absent. A person of an external
// persona is refused too (#2290): an authenticated endpoint runs a script,
// which reaches far more than what is shared with them.
func Authenticator(a portalAuth, personas Personas) func(r *http.Request) (*eprun.Caller, error) {
	return func(r *http.Request) (*eprun.Caller, error) {
		u, err := a.Authenticate(r)
		if errors.Is(err, middleware.ErrValidationUnavailable) {
			return nil, errors.Join(ephttp.ErrUnavailable, err)
		}
		if err != nil {
			return nil, errors.Join(ephttp.ErrForbidden, err)
		}
		if u == nil {
			return nil, nil
		}
		return personas.Caller(epcall.Person{UserID: u.UserID, Email: u.Email, AuthType: u.AuthType, APIKey: u.APIKeyName, APIKeyID: u.APIKeyID, KeyEmail: u.EndpointEmail, Roles: u.Roles, Stated: u.UnverifiedEmail})
	}
}

// Caller is who a signed-in person is to an endpoint: the same for a request
// they send and a tool call they make (#3171).
func (p Personas) Caller(u epcall.Person) (*eprun.Caller, error) {
	if p.External != nil && p.External(u.Roles) {
		return nil, ephttp.PersonRefusedError{Email: cmp.Or(u.Stated, u.Email), Why: "an external persona reaches no endpoint"}
	}
	caller := &eprun.Caller{UserID: u.UserID, Email: cmp.Or(u.KeyEmail, u.Email), AuthType: u.AuthType, KeyName: u.APIKey, APIKeyID: u.APIKeyID}
	if p.Name != nil {
		caller.Persona = p.Name(u.Roles)
	}
	caller.Admin = p.Admin != nil && p.Admin(u.Roles)
	return caller, nil
}
