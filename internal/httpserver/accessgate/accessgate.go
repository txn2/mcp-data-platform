// Package accessgate refuses portal requests from callers whose roles map to no
// persona.
//
// Authenticating proves who a caller is; it does not decide what they may
// reach. The portal's authenticator admits any identity the configured
// providers accept, so on its own it would hand a session — and with it every
// org-shared knowledge page and the whole federated search surface — to any
// account an identity provider will issue a token for. This package is the
// authorization half: it resolves the caller's persona and refuses the request
// when there is none.
//
// It lives outside pkg/portal so the refusal, its branded page, and its tests
// stay one cohesive unit that the portal handler composes rather than embeds.
package accessgate

import (
	"cmp"
	_ "embed"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/buildinfo"
	"github.com/txn2/mcp-data-platform/internal/httpserver/instanceheader"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

//go:embed templates/access_denied.html
var deniedCard string

var deniedPage = pageframe.New(deniedCard)

// PersonaResolver reports the persona a set of roles maps to, or nil when the
// roles map to none. It is satisfied by portal.PersonaResolver.
type PersonaResolver func(roles []string) *portal.PersonaInfo

// Brand is the chrome the denial page renders with, mirroring the share-guest
// landing page so a refusal reads as the same product as an admission.
type Brand struct {
	Name                string
	LogoHTML            string
	URL                 string
	ImplementorName     string
	ImplementorLogoHTML string
	ImplementorURL      string
	// ImageSources are the origins the page's Content-Security-Policy must
	// admit for the brand markup to load: a logo the operator hosts elsewhere
	// is an image request, not markup. Empty leaves the policy at its default,
	// which loads no remote image at all.
	ImageSources []string
}

// Gate authorizes authenticated portal callers by persona.
type Gate struct {
	resolve PersonaResolver
	isAdmin func(roles []string) bool
	brand   Brand
	csp     string
}

// New creates a Gate. A nil resolver denies every caller: the gate is the
// portal's authorization boundary, and a boundary that cannot evaluate its
// input refuses rather than admits.
func New(resolve PersonaResolver, brand Brand) *Gate {
	return &Gate{resolve: resolve, brand: brand, csp: deniedCSP(brand.ImageSources)}
}

// WithAdmin sets the platform's administrator rule (#2228). An administrator
// has every portal area whatever their persona sets (#2225); without a rule,
// every caller is held to their persona's portal permissions.
func (g *Gate) WithAdmin(isAdmin func(roles []string) bool) *Gate {
	g.isAdmin = isAdmin
	return g
}

// deniedCSPBase locks the denial page to its own inline style. The page has no
// script, no form, and no remote asset but the brand logo, which is linked
// rather than embedded; img-src covers the data: favicon, and deniedCSP adds
// the origins that logo is hosted at.
const deniedCSPBase = "default-src 'none'; style-src 'unsafe-inline'; img-src data:"

// deniedCSP returns the page policy with the brand's own image origins admitted
// under img-src. Each origin is named rather than opening the directive to
// every host, and a deployment that configures no logo keeps a policy that
// loads no remote image.
func deniedCSP(imageSources []string) string {
	if len(imageSources) == 0 {
		return deniedCSPBase
	}
	return deniedCSPBase + " " + strings.Join(imageSources, " ")
}

// deniedMessage is the plain-text refusal, used verbatim for non-navigation
// callers (the SPA's fetches, API clients) and as the page's body copy.
const deniedMessage = "Your account is not assigned to a persona. " +
	"Ask an administrator to grant your account access."

// Allows reports whether roles map to a persona. Exported so a caller that has
// already authenticated — the SPA shell gate — can ask the same question the
// middleware asks without producing a response.
func (g *Gate) Allows(roles []string) bool {
	return g.persona(roles) != nil
}

// Require returns middleware that refuses callers whose roles map to no
// persona. It must be composed INSIDE the portal's authentication middleware:
// it reads the authenticated user that middleware puts on the context, and
// treats a missing user as unauthenticated (401) rather than silently allowing
// the request through.
func (g *Gate) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := portal.GetUser(r.Context())
		if user == nil {
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		info := g.persona(user.Roles)
		if info == nil {
			// Logged at warn like the MCP authorizer's denial: a refusal here is
			// either an account that needs granting or someone probing, and an
			// operator asked "why can't they get in" needs the roles they
			// actually presented.
			slog.Warn("portal access denied: no persona for roles",
				"user_id", logsan.SanitizeForLog(user.UserID),
				"email", logsan.SanitizeForLog(user.Email),
				"roles", logsan.SanitizeForLog(strings.Join(user.Roles, ",")),
				"path", logsan.SanitizeForLog(r.URL.Path),
			)
			g.Deny(w, r, cmp.Or(user.UnverifiedEmail, user.Email))
			return
		}
		perms := info.Portal.Resolve(info.Tools)
		admin := g.isAdmin != nil && g.isAdmin(user.Roles)
		if admin {
			perms = persona.FullPortalAccess()
		}
		if area := portalperm.Refused(perms, r.Method, r.URL.Path); area != "" {
			deny(w, problemDetail{Detail: areaDenial(area), Area: area})
			return
		}
		if tool := portalperm.Tool(r.Method, r.URL.Path); tool != "" && !admin && !slices.Contains(info.Tools, tool) {
			deny(w, problemDetail{Detail: "Your persona does not let you create or change automations. It needs the tool " + tool + ".", Tool: tool})
			return
		}
		// A share addressed to a persona is matched against the persona the
		// caller resolves to now (#2089).
		// An admitted caller is told the build that answered, which an open
		// portal page moves to when it is new (#2727). Only here: an anonymous
		// caller is not told the platform's version.
		w.Header().Set(instanceheader.BuildHeader, buildinfo.Build())
		// The permissions travel with the request, so a handler can ask whether
		// the caller reaches another area before naming something in it (#2735).
		ctx := portalperm.WithAccess(portaldomain.WithCallerPersona(r.Context(), info.Name), perms)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// persona resolves the caller's persona, nil when the roles map to none or the
// gate cannot evaluate them.
func (g *Gate) persona(roles []string) *portal.PersonaInfo {
	if g == nil || g.resolve == nil {
		return nil
	}
	return g.resolve(roles)
}

// areaDenial is the sentence a refusal of a portal area reads.
func areaDenial(area string) string {
	if area == portalperm.AreaExternal {
		return "That is not available to an external account."
	}
	return "Your persona does not include " + strings.ReplaceAll(area, "_", " ") + " in the portal."
}

// deny is the 403 for a route the caller's persona does not include (#2225), in
// the Problem Details body the portal's errors use.
func deny(w http.ResponseWriter, why problemDetail) {
	why.Type, why.Title, why.Status = "about:blank", http.StatusText(http.StatusForbidden), http.StatusForbidden
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_ = wirejson.Encode(w, why)
}

// problemDetail is the RFC 9457 body the portal's own handlers return, extended
// with the refused account so a client that never got as far as /me can still
// name who it is signed in as. The status is fixed at 403 by the one caller.
type problemDetail struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
	Email  string `json:"email,omitempty"`
	// Area is the portal area a refusal names (#2225), absent when the
	// caller has no persona at all.
	Area string `json:"area,omitempty"`
	// Tool is the tool the persona lacks, for a refusal that is for want of
	// one.
	Tool string `json:"tool,omitempty"`
}

// Deny writes the 403. A top-level browser navigation gets the branded page so
// the person reading it learns which account was refused and what to do about
// it; everything else gets the Problem Details body the portal's other errors
// use, so the SPA can tell "no access" apart from "signed out" and render the
// refusal in place instead of bouncing back through the identity provider.
func (g *Gate) Deny(w http.ResponseWriter, r *http.Request, email string) {
	if !isHTMLNavigation(r) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_ = wirejson.Encode(w, problemDetail{
			Type:   "about:blank",
			Title:  http.StatusText(http.StatusForbidden),
			Status: http.StatusForbidden,
			Detail: deniedMessage,
			Email:  email,
		})
		return
	}
	w.Header().Set("Content-Security-Policy", g.csp)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_ = deniedPage.Execute(w, g.page(email))
}

// deniedView is what the refusal's card shows.
type deniedView struct{ Title, Message, Email, SignOutURL string }

// page assembles the page for one refusal.
func (g *Gate) page(email string) pageframe.Page {
	const title = "You do not have access yet"
	return pageframe.Page{
		Title: title + " - " + g.brandName(),
		Brand: pageframe.Brand{
			Name:      g.brandName(),
			URL:       g.brand.URL,
			Logo:      pageframe.Markup(g.brand.LogoHTML),
			RunBy:     g.brand.ImplementorName,
			RunByURL:  g.brand.ImplementorURL,
			RunByLogo: pageframe.Markup(g.brand.ImplementorLogoHTML),
		},
		Body: deniedView{Title: title, Message: deniedMessage, Email: email, SignOutURL: "/portal/auth/logout"},
	}
}

// brandName returns the configured brand, defaulting to the platform name the
// public viewer and share-guest pages use.
func (g *Gate) brandName() string {
	if g.brand.Name == "" {
		return "MCP Data Platform"
	}
	return g.brand.Name
}

// isHTMLNavigation reports whether the request is a top-level browser
// navigation that should receive a page rather than a bare status.
func isHTMLNavigation(r *http.Request) bool {
	return r.Method == http.MethodGet &&
		strings.Contains(r.Header.Get("Accept"), "text/html")
}
