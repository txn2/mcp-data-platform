package sitegw

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

// The routes a site's own address keeps for itself. They are answered before
// any file, so a release holding one of these paths cannot stand in for them.
const (
	pathSiteAuth    = "/_auth"
	pathSiteSignIn  = "/_signin"
	pathSiteSignOut = "/_signout"
	// portalLogoutPath is the portal's own sign-out.
	portalLogoutPath = "/portal/auth/logout"
	// SiteHandoffPath is the portal route that hands a signed-in person to a
	// site's own address.
	SiteHandoffPath = "/sites/handoff"
)

const (
	siteViewerKeyLabel  = "site-viewer-v1"
	siteHandoffKeyLabel = "site-handoff-v1"
	cookieSiteViewer    = "site_viewer"
	cookieSiteState     = "site_state"
	siteViewerScope     = "site:"
	siteHandoffScope    = "site-handoff:"
	// siteViewerTTL is how long a sign-in lasts. Grants are read on every
	// request whatever this is; this bounds how long a role change at the
	// identity provider takes to be seen.
	siteViewerTTL = time.Hour

	hdrRobots  = "X-Robots-Tag"
	noIndex    = "noindex"
	hdrReferer = "Referrer-Policy"
	noReferrer = "no-referrer"

	// CachePrivate makes every reuse of a file come back and be checked, so
	// someone whose access was removed cannot keep reading from a cache.
	cachePrivate = "private, no-cache"
)

// AccessStore reads what decides whether someone may open an environment.
type AccessStore interface {
	SiteAccess(ctx context.Context, siteID, env, email, persona string) (*site.Access, error)
	UseHandoff(ctx context.Context, codeHash string, expires time.Time) (bool, error)
}

// SiteViewer is who a portal browser session belongs to.
type SiteViewer struct {
	UserID string
	Email  string
	// Persona is the persona their roles resolve to.
	Persona string
	// EmailUnverified is true when the identity provider said it has not
	// verified Email.
	EmailUnverified bool
	// Stated is the address they signed in with when it is not verified.
	Stated string
	// Roles are the roles the session holds, which the persona is worked out
	// from again on every request.
	Roles []string
	// Name is the display name the directory holds, "" for none.
	Name string
}

// Access guards every site's own address: a sign-in that hands a portal session
// to this one hostname, and a check on every request of who may open it.
type Access struct {
	Store AccessStore
	// Session reads the portal's browser session and nothing else, so an API
	// key never signs anyone in to a site. Nil with no error is nobody.
	Session func(r *http.Request) (*SiteViewer, error)
	// IsAdmin and IsExternal read the live persona registry.
	IsAdmin    func(persona string) bool
	IsExternal func(persona string) bool
	// PersonaFor works out the persona roles resolve to in the live registry;
	// nil keeps the persona the person signed in with.
	PersonaFor func(roles []string) string
	// MayManage reports whether the person at an address manages the site:
	// its owner or a manage grant (#2784, private source maps). Nil is no one
	// but an administrator.
	MayManage func(ctx context.Context, siteID, email string) bool
	// FormKey is what the two token keys derive from; nil signs nobody in.
	FormKey     []byte
	PortalURL   string
	PagesDomain func() string
	// PublicPort is the port the origins answer on, "" for the scheme's own.
	PublicPort string
	Secure     bool
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Asks is how somebody refused asks for access; nil offers none.
	Asks *Asks
	// cards are the pages, set by the gateway.
	cards *sitecards.Pages
	// resolve is what a hostname serves, set by the gateway; the handoff
	// reads where it may send someone through it.
	resolve func(ctx context.Context, host string) (*site.Route, error)
}

func (a *Access) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Access) cookieName(base string) string {
	if a.Secure {
		return securePrefix + base
	}
	return base
}

func (a *Access) viewerKey() []byte {
	if len(a.FormKey) == 0 {
		return nil
	}
	return shareguest.DeriveKey(a.FormKey, siteViewerKeyLabel)
}

func (a *Access) handoffKey() []byte {
	if len(a.FormKey) == 0 {
		return nil
	}
	return shareguest.DeriveKey(a.FormKey, siteHandoffKeyLabel)
}

// allow answers a request to a private environment and reports whether it
// may go on, with the viewer it may go on as. Every path and method comes
// through here, and nothing it writes holds any of the release.
func (a *Access) allow(w http.ResponseWriter, r *http.Request, route *site.Route) (epform.Viewer, bool) {
	h := w.Header()
	h.Set(hdrRobots, noIndex)
	h.Set(hdrNosniff, nosniff)
	switch r.URL.Path {
	case pathSiteAuth:
		a.completeHandoff(w, r, route)
		return epform.Viewer{}, false
	case pathSiteSignIn:
		a.signIn(w, r, route)
		return epform.Viewer{}, false
	case pathSiteSignOut:
		a.leave(w, r)
		return epform.Viewer{}, false
	case pathSiteSignedOut:
		a.signedOut(w, r, route)
		return epform.Viewer{}, false
	case pathSiteAsk:
		a.ask(w, r, route)
		return epform.Viewer{}, false
	}
	v, ok := a.openViewer(r, route)
	if !ok {
		a.noSignIn(w, r, route)
		return epform.Viewer{}, false
	}
	v.Persona = a.livePersona(v)
	verdict, err := a.decide(r.Context(), route, v)
	if err != nil {
		a.unreadable(w, r, "sites: reading access failed", err)
		return epform.Viewer{}, false
	}
	if verdict != verdictOpen {
		a.refuse(w, r, route, v, refusal{verdict: verdict, target: sitecards.Back(r)})
		return epform.Viewer{}, false
	}
	h.Add(hdrVary, "Cookie")
	// Set before anything is answered, so a redirect, a 404 and a refused
	// method are held to it as a file is.
	h.Set(hdrCache, cachePrivate)
	return v, true
}

// siteViewerScopeFor binds a sign-in to one site and one hostname, so a token taken
// from one environment's address opens no other.
func siteViewerScopeFor(siteID, host string) string { return siteViewerScope + siteID + ":" + host }

func (a *Access) openViewer(r *http.Request, route *site.Route) (epform.Viewer, bool) {
	c, err := r.Cookie(a.cookieName(cookieSiteViewer))
	if err != nil {
		return epform.Viewer{}, false
	}
	v, err := epform.OpenViewer(a.viewerKey(), siteViewerScopeFor(route.SiteID, site.NormalizeHost(r.Host)), c.Value, a.now())
	return v, err == nil
}

// livePersona is the persona the viewer's roles resolve to now, so a change
// to a persona applies on their next request.
func (a *Access) livePersona(v epform.Viewer) string {
	if a.PersonaFor == nil {
		return v.Persona
	}
	return a.PersonaFor(v.Roles)
}

type verdict int

const (
	verdictRefused verdict = iota
	verdictOpen
	verdictUnverified
)

// decide reads, fresh, whether the person may open the environment.
// Administrator, external and persona grants are read against v.Persona,
// worked out from the live registry, never from the cookie.
func (a *Access) decide(ctx context.Context, route *site.Route, v epform.Viewer) (verdict, error) {
	if a.IsAdmin != nil && a.IsAdmin(v.Persona) {
		return verdictOpen, nil
	}
	access, err := a.Store.SiteAccess(ctx, route.SiteID, route.Environment, v.Email, v.Persona)
	if err != nil {
		return verdictRefused, err
	}
	if access.ByPersona {
		return verdictOpen, nil
	}
	if access.InternalView && a.IsExternal != nil && v.Persona != "" && !a.IsExternal(v.Persona) {
		return verdictOpen, nil
	}
	return byGrant(access, v), nil
}

// byGrant is the verdict of a grant to the person's email, or ownership.
func byGrant(access *site.Access, v epform.Viewer) verdict {
	matched := access.ByEmail || (v.Email != "" && strings.EqualFold(v.Email, access.OwnerEmail))
	switch {
	case v.EmailUnverified:
		// Whether anything is shared with the address is not theirs to learn.
		return verdictUnverified
	case !matched:
		return verdictRefused
	}
	return verdictOpen
}

// noSignIn answers a request that carries no valid sign-in for this site. A GET
// or HEAD goes straight into the sign-in, so someone already signed in to the
// portal never stops here. Any other method cannot be carried across a redirect
// and gets the page.
func (a *Access) noSignIn(w http.ResponseWriter, r *http.Request, route *site.Route) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		a.startSignIn(w, r, route, signInAsk{target: r.URL.RequestURI()})
		return
	}
	a.cards.Show(w, http.StatusUnauthorized, a.cards.NotSaved(site.NormalizeHost(r.Host), sitecards.SignIn(pathSiteSignIn, r.URL.RequestURI(), "")))
}

// unreadable answers a fault of the platform's.
func (a *Access) unreadable(w http.ResponseWriter, r *http.Request, what string, err error) {
	w.Header().Set(hdrCache, noStore)
	a.cards.Fault(w, r, sitecards.Failure{Status: http.StatusServiceUnavailable, What: what, Err: err}, func() {
		http.Error(w, "this site could not be read", http.StatusServiceUnavailable)
	})
}

// signIn is the /_signin route: the sign-in, back to the path the query names.
func (a *Access) signIn(w http.ResponseWriter, r *http.Request, route *site.Route) {
	q := r.URL.Query()
	a.startSignIn(w, r, route, signInAsk{target: q.Get(queryPath), account: q.Get(sitecards.AccountParam)})
}

// signInAsk is what a sign-in is started with: the page to return to, and
// whether another account is wanted (sitecards.AccountParam).
type signInAsk struct{ target, account string }

// startSignIn starts the handoff: a state cookie on this hostname and a
// redirect to the portal naming only its digest. A target that would leave the
// site returns to its root.
func (a *Access) startSignIn(w http.ResponseWriter, r *http.Request, route *site.Route, ask signInAsk) {
	h, target := w.Header(), ask.target
	h.Set(hdrCache, noStore)
	h.Set(hdrReferer, noReferrer)
	if !isLocalURL(target) {
		target = pathSep
	}
	if a.PortalURL == "" || len(a.FormKey) == 0 {
		a.cards.Refuse(w, r, http.StatusServiceUnavailable, a.cards.NoSignIn(site.NormalizeHost(r.Host)), func() {
			http.Error(w, "this deployment cannot sign anyone in to a site", http.StatusServiceUnavailable)
		})
		return
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		http.Error(w, "the sign-in could not be started", http.StatusInternalServerError)
		return
	}
	state := hex.EncodeToString(raw[:])
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the origins' scheme
		Name: a.cookieName(cookieSiteState), Value: state, Path: pathSep, MaxAge: stateTTLSeconds,
		HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode,
	})
	q := url.Values{"site": {route.Site}, queryHost: {site.NormalizeHost(r.Host)}, queryPath: {target}, "state": {digest(state)}}
	if ask.account != "" {
		q.Set(sitecards.AccountParam, ask.account)
	}
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, strings.TrimSuffix(a.PortalURL, pathSep)+SiteHandoffPath+"?"+q.Encode(), http.StatusFound)
}

// Handoff is the portal route: it reads the person's portal session and sends
// them back to the hostname the sign-in started on, with a one-time code. The
// hostname in the request only chooses: it must be one the store says serves
// a private environment of the named site, on the pages domain or an added
// domain, or nothing is sent anywhere. Having a session is all it needs:
// whether the person may open the environment is decided on every request
// there, which is what lets an external person with no Sites area in.
func (a *Access) Handoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(hdrCache, noStore)
	w.Header().Set(hdrReferer, noReferrer)
	q := r.URL.Query()
	name, target, state := q.Get("site"), q.Get(queryPath), q.Get("state")
	if !isLocalURL(target) || !stateShape.MatchString(state) {
		a.badLink(w, r)
		return
	}
	host, route := a.handoffHost(r.Context(), name, q.Get(queryHost))
	if route == nil {
		a.badLink(w, r)
		return
	}
	if account := q.Get(sitecards.AccountParam); account != "" {
		q.Del(sitecards.AccountParam)
		again := (&url.URL{Path: SiteHandoffPath, RawQuery: q.Encode()}).String()
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, epform.LoginAs(again, account == sitecards.OtherAccount), http.StatusFound) // #nosec G710 -- the portal's fixed login path; the handoff's own address is only its URL-encoded return_to value
		return
	}
	viewer, err := a.Session(r)
	if err != nil || viewer == nil {
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, epform.LoginURL(r.URL.RequestURI()), http.StatusFound) // #nosec G710 -- the portal's fixed login path; the request URI is only its URL-encoded return_to value
		return
	}
	code, err := epform.SignViewerFor(a.handoffKey(), siteHandoffScopeFor(route.SiteID, host, state), epform.Viewer{
		UserID: viewer.UserID, Email: viewer.Email, Persona: viewer.Persona, EmailUnverified: viewer.EmailUnverified, Stated: viewer.Stated,
		Roles: viewer.Roles, Name: viewer.Name,
	}, a.now(), handoffTTL)
	if err != nil {
		a.cannotSignIn(w, r, site.NormalizeHost(host))
		return
	}
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, a.backTo(host, code, target), http.StatusFound) // #nosec G710 -- the host resolved, through the store, to a private environment of the named site, and target passed isLocalURL above
}

// handoffHost is the hostname a sign-in may return to and what it serves, or
// nil when the hostname is not a private environment of the named site.
func (a *Access) handoffHost(ctx context.Context, siteName, host string) (string, *site.Route) {
	host = site.NormalizeHost(host)
	if a.resolve == nil || siteName == "" || site.ValidateHostname(host) != nil {
		return "", nil
	}
	route, err := a.resolve(ctx, host)
	if err != nil || route == nil || route.Application != "" || !route.Private || route.Site != siteName {
		return "", nil
	}
	return host, route
}

// siteHandoffScopeFor binds a code to the site, the hostname and the browser that
// started the sign-in.
func siteHandoffScopeFor(siteID, host, state string) string {
	return siteHandoffScope + siteID + ":" + host + ":" + state
}

func (a *Access) backTo(host, code, target string) string {
	return a.at(host, pathSiteAuth, url.Values{queryCode: {code}, queryPath: {target}})
}

// at is an address on one of the sites' hostnames.
func (a *Access) at(host, path string, query url.Values) string {
	if a.PublicPort != "" {
		host += ":" + a.PublicPort
	}
	scheme := "http"
	if a.Secure {
		scheme = schemeHTTPS
	}
	back := url.URL{Scheme: scheme, Host: host, Path: path, RawQuery: query.Encode()}
	return back.String()
}

// completeHandoff trades a code for this hostname's cookie. A code opens only
// for this site, only in the browser holding the state it was issued for, and
// only once.
func (a *Access) completeHandoff(w http.ResponseWriter, r *http.Request, route *site.Route) {
	h := w.Header()
	h.Set(hdrCache, noStore)
	h.Set(hdrReferer, noReferrer)
	q := r.URL.Query()
	code, target := q.Get(queryCode), q.Get(queryPath)
	state, err := r.Cookie(a.cookieName(cookieSiteState))
	if err != nil || code == "" || !isLocalURL(target) {
		a.onceMore(w, r, target, "this sign-in could not be completed; open the page again")
		return
	}
	host := site.NormalizeHost(r.Host)
	v, err := epform.OpenViewer(a.handoffKey(), siteHandoffScopeFor(route.SiteID, host, digest(state.Value)), code, a.now())
	if err != nil {
		a.onceMore(w, r, target, "this sign-in could not be completed; open the page again")
		return
	}
	fresh, err := a.Store.UseHandoff(r.Context(), digest(code), a.now().Add(2*handoffTTL))
	if err != nil || !fresh {
		a.onceMore(w, r, target, "this sign-in was already used; open the page again")
		return
	}
	token, err := epform.SignViewerFor(a.viewerKey(), siteViewerScopeFor(route.SiteID, host), v, a.now(), siteViewerTTL)
	if err != nil {
		a.cannotSignIn(w, r, site.NormalizeHost(host))
		return
	}
	a.setCookie(w, cookieSiteViewer, token, int(siteViewerTTL.Seconds()))
	a.setCookie(w, cookieSiteState, "", -1)
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, target, http.StatusFound) // #nosec G710 -- target passed isLocalURL above, so it stays on this origin
}

func (a *Access) setCookie(w http.ResponseWriter, base, value string, maxAge int) {
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the origins' scheme
		Name: a.cookieName(base), Value: value, Path: pathSep, MaxAge: maxAge, HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode,
	})
}

// badLink refuses a sign-in link that names no site.
func (a *Access) badLink(w http.ResponseWriter, r *http.Request) {
	a.cards.Refuse(w, r, http.StatusBadRequest, a.cards.BadLink(), func() {
		httpjson.WriteError(w, http.StatusBadRequest, "this sign-in link is not valid")
	})
}

// cannotSignIn is a deployment without what a sign-in takes.
func (a *Access) cannotSignIn(w http.ResponseWriter, r *http.Request, host string) {
	a.cards.Refuse(w, r, http.StatusServiceUnavailable, a.cards.NoSignIn(host), func() {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "this deployment cannot sign anyone in to a site")
	})
}

// onceMore refuses a sign-in that cannot be finished, and leads to the page
// it was for, where another one begins.
func (a *Access) onceMore(w http.ResponseWriter, r *http.Request, target, plain string) {
	if !isLocalURL(target) {
		target = pathSep
	}
	a.cards.Refuse(w, r, http.StatusBadRequest, a.cards.OnceMore(site.NormalizeHost(r.Host), target), func() {
		httpjson.WriteError(w, http.StatusBadRequest, plain)
	})
}

// writeSiteViewer tells an environment's script who is signed in: the person
// a private environment let in, or nobody on a public one. It never carries
// the cookie or anything signed.
func writeSiteViewer(w http.ResponseWriter, v *epform.Viewer) {
	w.Header().Set(hdrCache, noStore)
	if v == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "nobody is signed in on this site")
		return
	}
	w.Header().Set(hdrType, "application/json")
	httpjson.WriteJSON(w, http.StatusOK, map[string]any{"email": v.Email, "user_id": v.UserID, "persona": v.Persona, "name": v.Name})
}

// notPublished is the answer for a hostname that serves nothing: a site's main
// address given to no environment, or an environment that does not exist. It
// says nothing about what the site has.
func (g *Gateway) notPublished(w http.ResponseWriter, host string) {
	w.Header().Set(hdrRobots, noIndex)
	g.deps.Cards.Show(w, http.StatusNotFound, g.deps.Cards.Nothing(host))
}

// nothingFor is notPublished to a browser, and to a program the plain answer.
func (g *Gateway) nothingFor(w http.ResponseWriter, r *http.Request) {
	g.deps.Cards.Refuse(w, r, http.StatusNotFound, g.deps.Cards.Nothing(site.NormalizeHost(r.Host)), func() { http.NotFound(w, r) })
}

// unread answers a fault of the platform's, with text for a program.
func (g *Gateway) unread(w http.ResponseWriter, r *http.Request, what, text string, err error) {
	g.deps.Cards.Fault(w, r, sitecards.Failure{Status: http.StatusServiceUnavailable, What: what, Err: err}, func() { http.Error(w, text, http.StatusServiceUnavailable) })
}

// AppIdentity is an application environment's own sign-in (#2878,
// appidentity.Service): its paths on the application's addresses, and who
// is signed in there.
type AppIdentity interface {
	Serve(w http.ResponseWriter, r *http.Request, t appidentity.Target)
	Session(r *http.Request, appID, env string) (*appidentity.Person, error)
	ServeCapture(w http.ResponseWriter, r *http.Request, t appidentity.Target, user appidentity.PlatformUser, person *appidentity.Person)
	Ended(w http.ResponseWriter, r *http.Request, t appidentity.Target)
}

// appTarget is the application environment a site environment's host signs
// people in to, false when it is part of none or the application has no
// environment of its name.
func appTarget(route *site.Route, host string) (appidentity.Target, bool) {
	if route.PartOfID == "" || route.PartOfEnvironment == "" {
		return appidentity.Target{}, false
	}
	return appidentity.Target{
		ApplicationID: route.PartOfID, Application: route.PartOf, Environment: route.PartOfEnvironment, Host: host, SiteID: route.SiteID,
	}, true
}

// serveAppSignIn answers the application sign-in's own paths on a site
// environment's host, before any access check, and reports whether it did.
func (g *Gateway) serveAppSignIn(w http.ResponseWriter, r *http.Request, route *site.Route, host string) bool {
	if g.deps.Identity == nil || !appidentity.Handles(r.URL.Path) {
		return false
	}
	t, ok := appTarget(route, host)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	if r.URL.Path == appidentity.PathCapture {
		g.serveCaptureAccount(w, r, route, t)
		return true
	}
	g.deps.Identity.Serve(w, r, t)
	return true
}

// serveCaptureAccount answers the page a person confirms, in one browser,
// that an application account and a platform account are both theirs (#3006),
// for an environment opened to its application's people. Both are proven here:
// the application's session first, then a platform sign-in handed over by the
// portal as it is for a private address, and forgotten once the account is
// confirmed. Neither sign-in opens anything else on this address.
func (g *Gateway) serveCaptureAccount(w http.ResponseWriter, r *http.Request, route *site.Route, t appidentity.Target) {
	h := w.Header()
	h.Set(hdrCache, noStore)
	h.Set(hdrRobots, noIndex)
	h.Set(hdrReferer, noReferrer)
	if !route.Private || !route.ApplicationAccess || g.deps.Access == nil {
		http.NotFound(w, r)
		return
	}
	person, err := g.deps.Identity.Session(r, t.ApplicationID, t.Environment)
	if err != nil && !errors.Is(err, appidentity.ErrNoSession) {
		g.appUnread(w, r, t, err)
		return
	}
	viewer, ok := g.deps.Access.openViewer(r, route)
	if person == nil || !ok {
		g.startCaptureSignIn(w, r, route, t, person == nil)
		return
	}
	g.deps.Identity.ServeCapture(w, r, t, appidentity.PlatformUser{
		ID: viewer.UserID, Email: viewer.Email, Forget: func() { g.deps.Access.setCookie(w, cookieSiteViewer, "", -1) },
	}, person)
}

// startCaptureSignIn sends a browser missing one of the confirm page's two
// sign-ins to it, the application's first.
func (g *Gateway) startCaptureSignIn(w http.ResponseWriter, r *http.Request, route *site.Route, t appidentity.Target, application bool) {
	switch {
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		// The page's form may post to this address alone, so a browser would
		// not follow it into a sign-in.
		g.deps.Identity.Ended(w, r, t)
	case application:
		http.Redirect(w, r, appidentity.StartURL(appidentity.PathCapture), http.StatusFound)
	default:
		g.deps.Access.startSignIn(w, r, route, signInAsk{target: appidentity.PathCapture})
	}
}

// completeCaptureSignIn finishes the platform sign-in serveCaptureAccount
// began, and reports whether the request was one: on an environment opened to
// its application's people a platform sign-in is taken for that page alone.
func (g *Gateway) completeCaptureSignIn(w http.ResponseWriter, r *http.Request, route *site.Route) bool {
	if r.URL.Path != pathSiteAuth || !route.Private || !route.ApplicationAccess || g.deps.Access == nil ||
		r.URL.Query().Get(queryPath) != appidentity.PathCapture {
		return false
	}
	w.Header().Set(hdrRobots, noIndex)
	g.deps.Access.completeHandoff(w, r, route)
	return true
}

// appAllow answers a request to an environment opened to its application's
// people (#2878): the person the application environment's provider signed
// in on this host, or a sign-in. No platform session is read, and the
// person is never a platform user.
func (g *Gateway) appAllow(w http.ResponseWriter, r *http.Request, route *site.Route, host string) (*appidentity.Person, bool) {
	h := w.Header()
	h.Set(hdrRobots, noIndex)
	h.Set(hdrNosniff, nosniff)
	t, ok := appTarget(route, host)
	if g.deps.Identity == nil || !ok {
		h.Set(hdrCache, noStore)
		app := g.deps.Cards.Of(cmp.Or(route.PartOf, route.Site))
		app.Refuse(w, r, http.StatusNotFound, app.NoSignIn(host), func() {
			http.Error(w, "this environment opens to its application's people, and it is not part of an application environment that signs anyone in", http.StatusNotFound)
		})
		return nil, false
	}
	p, err := g.deps.Identity.Session(r, t.ApplicationID, t.Environment)
	switch {
	case errors.Is(err, appidentity.ErrNoSession):
		h.Set(hdrCache, noStore)
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			// The target is always the application's own sign-in path; only the
			// escaped return_to comes from the request.
			// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
			http.Redirect(w, r, appidentity.StartURL(r.URL.RequestURI()), http.StatusFound) // #nosec G710 -- the fixed sign-in path; the request URI is only its URL-encoded return_to
			return nil, false
		}
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in through this application first: "+appidentity.PathStart)
		return nil, false
	case err != nil:
		h.Set(hdrCache, noStore)
		g.appUnread(w, r, t, err)
		return nil, false
	}
	h.Add(hdrVary, "Cookie")
	h.Set(hdrCache, cachePrivate)
	return p, true
}

// appUnread answers an application session that could not be read.
func (g *Gateway) appUnread(w http.ResponseWriter, r *http.Request, t appidentity.Target, err error) {
	failure := sitecards.Failure{Status: http.StatusServiceUnavailable, What: "sites: reading an application session failed", Err: err}
	g.deps.Cards.Of(t.Application).Fault(w, r, failure, func() {
		http.Error(w, textUnread, http.StatusServiceUnavailable)
	})
}

// appPerson is who is signed in on a host through its application
// environment's provider, nil for nobody: what /_viewer answers on a public
// domain or beside a platform session.
func (g *Gateway) appPerson(r *http.Request, route *site.Route, host string) *appidentity.Person {
	t, ok := appTarget(route, host)
	if g.deps.Identity == nil || !ok {
		return nil
	}
	p, err := g.deps.Identity.Session(r, t.ApplicationID, t.Environment)
	if err != nil {
		return nil
	}
	return p
}

// writeAppViewer answers /_viewer for an application's person.
func writeAppViewer(w http.ResponseWriter, p *appidentity.Person) {
	w.Header().Set(hdrCache, noStore)
	w.Header().Set(hdrType, "application/json")
	httpjson.WriteJSON(w, http.StatusOK, appidentity.ViewerJSON(p))
}

// serveAppSignIn answers the application sign-in's paths on the page origin,
// for the environment the origin runs.
func (p *Pages) serveAppSignIn(w http.ResponseWriter, r *http.Request, entry *appEntry) {
	env := entry.app.Last()
	if p.Identity == nil || env == nil {
		http.NotFound(w, r)
		return
	}
	p.Identity.Serve(w, r, appidentity.Target{
		ApplicationID: entry.app.ID, Application: entry.app.Name, Environment: env.Name, Host: site.NormalizeHost(r.Host),
	})
}

// appPerson is who the application's own provider signed in on the page
// origin, nil for nobody.
func (p *Pages) appPerson(r *http.Request, app string) *appidentity.Person {
	if p.Identity == nil {
		return nil
	}
	entry := p.application(r.Context(), app)
	if entry == nil {
		return nil
	}
	env := entry.app.Last()
	if env == nil {
		return nil
	}
	person, err := p.Identity.Session(r, entry.app.ID, env.Name)
	if err != nil {
		return nil
	}
	return person
}
