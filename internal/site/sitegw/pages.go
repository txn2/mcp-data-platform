package sitegw

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

// The routes of a page origin, and where the portal hands a person to one.
const (
	pathAuth     = "/_auth"
	pathViewer   = "/_viewer"
	prefixStatic = "/_static/"
	prefixEP     = "/endpoints/"
	// pathChallenge and pathSolver are the bot check's routes on a site
	// environment's own address (#3031).
	pathChallenge = "/botcheck/challenge"
	pathSolver    = "/botcheck/solver.js"
	// HandoffPath is the portal route that hands a signed-in person to a page
	// origin.
	HandoffPath = "/pages/handoff"
)

// Key labels, each separating a token's key from the form key it derives from.
const (
	viewerKeyLabel  = "page-viewer-v1"
	handoffKeyLabel = "page-handoff-v1"
)

const (
	cookieViewer    = "page_viewer"
	cookieState     = "page_state"
	securePrefix    = "__Host-"
	handoffTTL      = time.Minute
	stateTTLSeconds = 600
	viewerScope     = "app:"
	handoffScope    = "handoff:"
	staticPolicy    = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; sandbox"
	staticCache     = "public, max-age=60, must-revalidate"
	queryCode       = "code"
	queryPath       = "path"
	queryHost       = "host"
	// maxApps bounds the names held.
	maxApps = 1000
	appTTL  = 500 * time.Millisecond
	// missTTL is how long a name that is no application is remembered as
	// none, so requests for an unknown label read the store at most once in
	// that window.
	missTTL     = time.Second
	schemeHTTPS = "https"
	schemeHTTP  = "http"
	noStore     = "no-store"
)

var (
	stateShape = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// hostShape is what a Host a redirect is built from may be: a name and
	// a numeric port, so that nothing in it can read as a userinfo.
	hostShape = regexp.MustCompile(`^[a-z0-9.-]+(:\d{1,5})?$`)
)

// AppStore reads an application and its parts.
type AppStore interface {
	GetByName(ctx context.Context, name string) (*application.Application, error)
}

// Assets reads an application's asset parts.
type Assets interface {
	Get(ctx context.Context, id string) (*portaldomain.Asset, error)
}

// PageServer answers an application's endpoints on its page origin.
type PageServer interface {
	ServePage(w http.ResponseWriter, r *http.Request, route ephttp.PageRoute)
	// ServeChallenge answers /botcheck/challenge for the application
	// environment route names (#3031).
	ServeChallenge(w http.ResponseWriter, r *http.Request, route ephttp.PageRoute)
}

// Authenticate is who a portal request is signed in as, ephttp.ErrForbidden
// for a person who may not reach pages.
type Authenticate func(r *http.Request) (*eprun.Caller, error)

// Pages serves an application's page origin and the handoff that signs a
// person in to it. A viewer is a signed token scoped to one application, in a
// cookie of that origin alone: the portal's session never crosses.
type Pages struct {
	Apps     AppStore
	Assets   Assets
	Versions portaldomain.VersionReader
	Server   PageServer
	// Authenticate reads the portal session on the handoff route.
	Authenticate Authenticate
	// Identity is an application environment's own sign-in (#2878): on the
	// page origin, the environment the origin runs; nil answers none.
	Identity AppIdentity
	// RouteHost says what an added hostname serves.
	RouteHost func(ctx context.Context, host string) (*site.Route, error)
	// UseHandoff records a code's hash and reports false when it was used.
	UseHandoff func(ctx context.Context, codeHash string, expires time.Time) (bool, error)
	// FormKey is what the two token keys derive from; nil signs nobody in.
	FormKey   []byte
	PortalURL string
	// PagesDomain is the pages domain in force.
	PagesDomain func() string
	// PublicPort is the port the origins answer on, "" for the scheme's own.
	PublicPort string
	// Secure is whether the origins are https, which their cookies follow.
	Secure bool
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	gateway *Gateway

	mu       sync.Mutex
	appCache map[string]appEntry
	// loads collapses the loads of one application that arrive together
	// into one.
	loads singleflight.Group
}

// appEntry is an application as a page origin reads it, held a moment.
type appEntry struct {
	app    *application.Application // nil: the name is no application
	assets map[string]*portaldomain.Asset
	until  time.Time
	// gen is the generation it was read at.
	gen uint64
}

func (p *Pages) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Pages) viewerKey() []byte {
	if len(p.FormKey) == 0 {
		return nil
	}
	return shareguest.DeriveKey(p.FormKey, viewerKeyLabel)
}

func (p *Pages) handoffKey() []byte {
	if len(p.FormKey) == 0 {
		return nil
	}
	return shareguest.DeriveKey(p.FormKey, handoffKeyLabel)
}

func (p *Pages) cookieName(base string) string {
	if p.Secure {
		return securePrefix + base
	}
	return base
}

// application is the named application and its assets by name and id, held a
// moment; nil for none.
// The requests that arrive together for one application after its entry
// expired share one load, which runs on a context the first of them cannot
// cancel for the others. A name that is no application is held as none for
// missTTL.
func (p *Pages) application(ctx context.Context, name string) *appEntry {
	if entry, ok := p.cachedApp(name); ok {
		return entry.found()
	}
	// A load begun before a change is joined by nobody after it.
	v, _, _ := p.loads.Do(fmt.Sprintf("%d %s", p.generation(), name), func() (any, error) {
		if entry, ok := p.cachedApp(name); ok {
			return entry, nil
		}
		return p.loadApp(context.WithoutCancel(ctx), name), nil
	})
	entry, _ := v.(appEntry)
	return entry.found()
}

// found is the entry, or nil for one that names no application.
func (e appEntry) found() *appEntry {
	if e.app == nil {
		return nil
	}
	return &e
}

// generation counts the changes this replica knows of, an application's name
// among them.
func (p *Pages) generation() uint64 {
	if p.gateway == nil {
		return 0
	}
	return p.gateway.deps.Routes.Generation()
}

// cachedApp is the entry held for name while it is fresh. One read before a
// change is not: its name may be another application's by now, and a route
// read since would hand it that application's visitors (#2875).
func (p *Pages) cachedApp(name string) (appEntry, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.appCache[name]
	return entry, ok && entry.gen == p.generation() && p.now().Before(entry.until)
}

// loadApp reads the application and its assets and holds the entry; a name
// the store does not hold is held as none, and a failed read is not held.
func (p *Pages) loadApp(ctx context.Context, name string) appEntry {
	gen := p.generation()
	a, err := p.Apps.GetByName(ctx, name)
	var built appEntry
	switch {
	case errors.Is(err, application.ErrNotFound):
		built = appEntry{until: p.now().Add(missTTL)}
	case err != nil:
		slog.WarnContext(ctx, "pages: reading an application failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return appEntry{}
	default:
		built = appEntry{app: a, assets: p.loadAssets(ctx, a), until: p.now().Add(appTTL)}
	}
	built.gen = gen
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.appCache == nil {
		p.appCache = map[string]appEntry{}
	}
	if len(p.appCache) >= maxApps {
		// Any one of them: each lasts a moment, and a flood of names that are
		// no application must not empty the table.
		for held := range p.appCache {
			delete(p.appCache, held)
			break
		}
	}
	p.appCache[name] = built
	return built
}

// loadAssets reads the application's asset parts as they are served. Two
// parts sharing a name answer to neither name: which one a page got would
// depend on the order they were read in. Each still answers to its id.
func (p *Pages) loadAssets(ctx context.Context, a *application.Application) map[string]*portaldomain.Asset {
	out := map[string]*portaldomain.Asset{}
	shared := map[string]bool{}
	for _, part := range a.Parts {
		if part.Kind != application.KindAsset {
			continue
		}
		as, err := p.Assets.Get(ctx, part.ID)
		if err != nil || as == nil || as.DeletedAt != nil {
			continue
		}
		served, err := portaldomain.Served(ctx, p.Versions, as)
		if err != nil {
			slog.WarnContext(ctx, "pages: reading a served asset failed", logKeyError, logsan.SanitizeForLog(err.Error()))
			continue
		}
		out[served.ID] = served
		if _, dup := out[served.Name]; dup {
			shared[served.Name] = true
		}
		out[served.Name] = served
	}
	for name := range shared {
		delete(out, name)
	}
	return out
}

// serve answers a request on an application's page origin.
func (p *Pages) serve(w http.ResponseWriter, r *http.Request, appName string) {
	entry := p.application(r.Context(), appName)
	if entry == nil {
		p.gateway.nothingFor(w, r)
		return
	}
	w.Header().Set(hdrNosniff, nosniff)
	if p.botCheck(w, r, entry) {
		return
	}
	switch {
	case appidentity.Handles(r.URL.Path):
		p.serveAppSignIn(w, r, entry)
	case r.URL.Path == pathAuth:
		p.auth(w, r, entry.app)
	case r.URL.Path == pathViewer:
		p.viewer(w, r, entry.app)
	case strings.HasPrefix(r.URL.Path, prefixStatic):
		p.static(w, r, entry, strings.TrimPrefix(r.URL.Path, prefixStatic))
	case strings.HasPrefix(r.URL.Path, prefixEP):
		name, rest, found := strings.Cut(strings.TrimPrefix(r.URL.Path, prefixEP), "/")
		if found {
			rest = pathSep + rest
		}
		p.endpoint(w, r, entry.app, name, rest)
	default:
		p.endpoint(w, r, entry.app, appName, strings.TrimSuffix(r.URL.Path, pathSep))
	}
}

// botCheck answers the bot check's two routes on an application's page origin
// (#3125), as a site environment's address answers them (#3031): the solver
// script, and a challenge for an endpoint of this application, resolved where
// this origin's /endpoints/ calls resolve. A challenge for another
// application's endpoint answers as one that does not exist. It reports
// whether it answered.
func (p *Pages) botCheck(w http.ResponseWriter, r *http.Request, entry *appEntry) bool {
	switch r.URL.Path {
	case pathSolver:
		ephttp.ServeSolver(w, r)
	case pathChallenge:
		p.Server.ServeChallenge(w, r, ephttp.PageRoute{Application: entry.app.ID})
	default:
		return false
	}
	return true
}

func (p *Pages) endpoint(w http.ResponseWriter, r *http.Request, a *application.Application, name, rest string) {
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		http.Error(w, "the page could not be served", http.StatusInternalServerError)
		return
	}
	p.Server.ServePage(w, r, ephttp.PageRoute{
		Application: a.ID, Name: name, Rest: rest, Nonce: base64.RawStdEncoding.EncodeToString(raw[:]),
		Caller: func(req *http.Request) (*eprun.Caller, error) { return p.caller(req, a.ID) },
		SignIn: func(rw http.ResponseWriter, req *http.Request) {
			p.signIn(rw, req, a.Name, signInAsk{target: req.URL.RequestURI()})
		},
		Refuse: p.refusePage(a),
		// The application's own cookies (#2555), withheld from a request that
		// changes something and does not prove it came from this origin:
		// sibling page origins are one site, so SameSite cannot tell them apart.
		CookiePrefix: p.cookiePrefix(), Secure: p.Secure,
		CookiesWithheld: r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r),
	})
}

// cookiePrefix is what an application's cookies are written under on its
// origins: __Host- over https, which no sibling origin can set.
func (p *Pages) cookiePrefix() string {
	if p.Secure {
		return eprun.CookiePrefixSecure
	}
	return eprun.CookiePrefixPlain
}

// caller is who the origin's cookie names, nil for nobody. A request that
// changes something must prove it came from this origin: a sibling page
// origin under one pages domain is same-site, so SameSite alone would let one
// application's script act as a visitor to another.
func (p *Pages) caller(r *http.Request, appID string) (*eprun.Caller, error) {
	v, ok := p.openViewer(r, appID)
	if !ok {
		return nil, nil //nolint:nilnil // a nil visitor is somebody not signed in, which is no failure
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
		return nil, ephttp.ErrForbidden
	}
	return &eprun.Caller{UserID: v.UserID, Email: v.Email, AuthType: v.AuthType, Admin: v.Admin, Persona: v.Persona}, nil
}

// openViewer reads the origin's viewer cookie. Its scope is the
// application's id, never its name (#2875): a name is freed by a rename or a
// delete and can be taken by another application, which must not open the
// cookies the first one's visitors still hold.
func (p *Pages) openViewer(r *http.Request, appID string) (epform.Viewer, bool) {
	c, err := r.Cookie(p.cookieName(cookieViewer))
	if err != nil {
		return epform.Viewer{}, false
	}
	v, err := epform.OpenViewer(p.viewerKey(), viewerScope+appID, c.Value, p.now())
	return v, err == nil
}

// sameOrigin reports whether the browser says the request came from the
// origin it is sent to.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

// viewer tells a page's script who is signed in on this origin: a portal
// person handed over, or a person the application's own provider signed in
// (#2878).
func (p *Pages) viewer(w http.ResponseWriter, r *http.Request, app *application.Application) {
	w.Header().Set(hdrCache, noStore)
	v, ok := p.openViewer(r, app.ID)
	if !ok {
		if person := p.appPerson(r, app.Name); person != nil {
			writeAppViewer(w, person)
			return
		}
		httpjson.WriteError(w, http.StatusUnauthorized, "nobody is signed in on this origin")
		return
	}
	w.Header().Set(hdrType, "application/json")
	httpjson.WriteJSON(w, http.StatusOK, map[string]string{"email": v.Email, "user_id": v.UserID, "persona": v.Persona})
}

// signIn starts the handoff for a browser with no viewer: a state cookie on
// this origin, and a redirect to the portal naming only its digest, so the
// value that proves this browser started the handoff is never in a URL.
func (p *Pages) signIn(w http.ResponseWriter, r *http.Request, app string, ask signInAsk) {
	if p.PortalURL == "" || len(p.FormKey) == 0 {
		p.cannotSignIn(w, r, site.NormalizeHost(r.Host), denial{app, http.StatusUnauthorized, "this page needs a signed-in viewer, and this deployment cannot sign one in"})
		return
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "the sign-in could not be started")
		return
	}
	state := hex.EncodeToString(raw[:])
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the origins' scheme
		Name: p.cookieName(cookieState), Value: state, Path: pathSep, MaxAge: stateTTLSeconds,
		HttpOnly: true, Secure: p.Secure, SameSite: http.SameSiteLaxMode,
	})
	q := url.Values{
		"application": {app}, "host": {r.Host}, queryPath: {ask.target}, "state": {digest(state)},
	}
	if ask.account != "" {
		q.Set(sitecards.AccountParam, ask.account)
	}
	w.Header().Set(hdrCache, noStore)
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, strings.TrimSuffix(p.PortalURL, pathSep)+HandoffPath+"?"+q.Encode(), http.StatusFound)
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// isLocalURL reports whether a redirect to p stays on the origin it is sent
// from: an absolute path whose second character cannot make a browser read it
// as a host, with nothing in it that could end the header.
func isLocalURL(p string) bool {
	if p == "" || p[0] != '/' {
		return false
	}
	if len(p) > 1 && (p[1] == '/' || p[1] == '\\') {
		return false
	}
	return !strings.ContainsAny(p, "\\\r\n\t")
}

// originHost is the host to send a person back to for an application, read
// from the stored application or hostname and the configured port and never
// from the request, which only selects it, and the application's id, which the
// handoff is scoped to. Empty when host is not one of that application's
// origins.
func (p *Pages) originHost(ctx context.Context, host, app string) (origin, appID string) {
	if !hostShape.MatchString(host) || app == "" {
		return "", ""
	}
	entry := p.application(ctx, app)
	if entry == nil {
		return "", ""
	}
	stored := p.storedHost(ctx, site.NormalizeHost(host), entry.app.Name)
	if stored == "" || p.PublicPort == "" {
		return stored, entry.app.ID
	}
	return stored + ":" + p.PublicPort, entry.app.ID
}

// storedHost is the record naming h as an origin of the application, "" for
// none.
func (p *Pages) storedHost(ctx context.Context, h, app string) string {
	if pageHost := app + "." + p.PagesDomain(); h == pageHost {
		return pageHost
	}
	if p.RouteHost == nil {
		return ""
	}
	route, err := p.RouteHost(ctx, h)
	if err != nil || route.Application != app {
		return ""
	}
	return route.Hostname
}

// Handoff is the portal route that hands a signed-in person to a page origin:
// a code good for a minute, once, by the browser holding the state it names.
func (p *Pages) Handoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(hdrCache, noStore)
	w.Header().Set("Referrer-Policy", "no-referrer")
	q := r.URL.Query()
	app, host, target, state := q.Get("application"), strings.ToLower(q.Get("host")), q.Get(queryPath), q.Get("state")
	if !isLocalURL(target) {
		p.badLink(w, r)
		return
	}
	origin, appID := p.originHost(r.Context(), host, app)
	if !stateShape.MatchString(state) || origin == "" {
		p.badLink(w, r)
		return
	}
	if q.Get(sitecards.AccountParam) == sitecards.OtherAccount {
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, epform.LoginAs(handoffAgain(q), true), http.StatusFound) // #nosec G710 -- the portal's fixed login path; the handoff's own address is only its URL-encoded return_to value
		return
	}
	caller, err := p.Authenticate(r)
	switch {
	case errors.Is(err, ephttp.ErrForbidden):
		who, _ := errors.AsType[ephttp.PersonRefusedError](err)
		p.say(w, r, denial{app, http.StatusForbidden, "this account does not reach this application"}, func(a sitecards.App) pageframe.Card {
			q.Set(sitecards.AccountParam, sitecards.OtherAccount)
			return a.NoAccess(host, who.Email, HandoffPath+"?"+q.Encode())
		})
		return
	case err != nil || caller == nil:
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, epform.LoginURL(r.URL.RequestURI()), http.StatusFound) // #nosec G710 -- the portal's fixed login path; the request URI is only its URL-encoded return_to value
		return
	}
	code, err := epform.SignViewerFor(p.handoffKey(), handoffScope+appID+":"+state, epform.Viewer{
		UserID: caller.UserID, Email: caller.Email, AuthType: caller.AuthType, Admin: caller.Admin, Persona: caller.Persona,
	}, p.now(), handoffTTL)
	if err != nil {
		p.cannotSignIn(w, r, host, denial{app, http.StatusServiceUnavailable, "this deployment cannot sign a viewer in"})
		return
	}
	scheme := "http"
	if p.Secure {
		scheme = schemeHTTPS
	}
	back := url.URL{Scheme: scheme, Host: origin, Path: pathAuth, RawQuery: url.Values{queryCode: {code}, queryPath: {target}}.Encode()}
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, back.String(), http.StatusFound) // #nosec G710 -- origin is read from stored records, and target passed isLocalURL above
}

// handoffAgain is the handoff q asked for, without asking for an account
// again.
func handoffAgain(q url.Values) string {
	again := maps.Clone(q)
	again.Del(sitecards.AccountParam)
	return HandoffPath + "?" + again.Encode()
}

// auth answers the origin's own sign-in address: a code to trade, or somebody
// who wants another account.
func (p *Pages) auth(w http.ResponseWriter, r *http.Request, app *application.Application) {
	q := r.URL.Query()
	target := q.Get(queryPath)
	if q.Get(queryCode) == "" && q.Get(sitecards.AccountParam) == sitecards.OtherAccount && isLocalURL(target) {
		p.signIn(w, r, app.Name, signInAsk{target: target, account: sitecards.OtherAccount})
		return
	}
	p.completeHandoff(w, r, app)
}

// completeHandoff trades a code for the origin's viewer cookie. A code opens
// only for this application, only in the browser holding the state it was
// issued for, and only once.
func (p *Pages) completeHandoff(w http.ResponseWriter, r *http.Request, app *application.Application) {
	w.Header().Set(hdrCache, noStore)
	w.Header().Set("Referrer-Policy", "no-referrer")
	q := r.URL.Query()
	code, target := q.Get(queryCode), q.Get(queryPath)
	state, err := r.Cookie(p.cookieName(cookieState))
	if err != nil || code == "" || !isLocalURL(target) {
		p.onceMore(w, r, app.Name, target, "this sign-in could not be completed; open the page again")
		return
	}
	v, err := epform.OpenViewer(p.handoffKey(), handoffScope+app.ID+":"+digest(state.Value), code, p.now())
	if err != nil {
		p.onceMore(w, r, app.Name, target, "this sign-in could not be completed; open the page again")
		return
	}
	fresh, err := p.UseHandoff(r.Context(), digest(code), p.now().Add(2*handoffTTL))
	if err != nil || !fresh {
		p.onceMore(w, r, app.Name, target, "this sign-in was already used; open the page again")
		return
	}
	token, err := epform.SignViewer(p.viewerKey(), viewerScope+app.ID, v, p.now())
	if err != nil {
		p.cannotSignIn(w, r, site.NormalizeHost(r.Host), denial{app.Name, http.StatusServiceUnavailable, "this deployment cannot sign a viewer in"})
		return
	}
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the origins' scheme
		Name: p.cookieName(cookieViewer), Value: token, Path: pathSep, MaxAge: int(epform.ViewerTTL.Seconds()),
		HttpOnly: true, Secure: p.Secure, SameSite: http.SameSiteLaxMode,
	})
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the origins' scheme
		Name: p.cookieName(cookieState), Value: "", Path: pathSep, MaxAge: -1, HttpOnly: true, Secure: p.Secure, SameSite: http.SameSiteLaxMode,
	})
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, target, http.StatusFound) // #nosec G710 -- target passed isLocalURL above, so it stays on this origin
}

// static serves one of the application's assets at the version its release
// pins, under a sandbox policy: as a subresource it loads normally, and opened
// directly it runs nothing on the origin.
func (p *Pages) static(w http.ResponseWriter, r *http.Request, entry *appEntry, name string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "a static file answers GET and HEAD", http.StatusMethodNotAllowed)
		return
	}
	as := entry.assets[name]
	if as == nil {
		cards := p.cards().Of(entry.app.Name)
		cards.Refuse(w, r, http.StatusNotFound, cards.NoPage(site.NormalizeHost(r.Host)), func() { http.NotFound(w, r) })
		return
	}
	cacheKey := fmt.Sprintf("asset/%s/%d", as.ID, as.CurrentVersion)
	body, held, err := p.gateway.bytesFrom(r.Context(), p.gateway.deps.Objects, object{site: kindPages + pathSep + entry.app.Name, bucket: as.S3Bucket, key: as.S3Key}, cacheKey)
	if err != nil {
		p.gateway.unreadable(w, r, err)
		return
	}
	if held {
		fromCache(w)
	}
	h := w.Header()
	h.Set(hdrType, as.ContentType)
	h.Set("Content-Security-Policy", staticPolicy)
	h.Set(hdrCache, staticCache)
	h.Set("ETag", fmt.Sprintf(`"%s-%d"`, as.ID, as.CurrentVersion))
	serveBytes(w, r, body)
}

// siteEndpoint answers an application's endpoint on the host of a site
// environment that is a part of it (#2604), run as the person the environment
// let in, or as nobody on a public environment. Every request that names the
// viewer must come from this origin, whatever its method: every site and
// environment under the pages domain is one site to a browser, so a sibling's
// page could otherwise fire this environment's endpoints as its viewer.
//
// The endpoint runs in the application environment of the site
// environment's name (#2709), so a site's dev reads and writes dev's data. An
// application with no environment of that name answers 404 saying so; it
// never falls back to another environment.
func (p *Pages) siteEndpoint(w http.ResponseWriter, r *http.Request, route *site.Route, viewer *epform.Viewer, access *Access) {
	p.runSiteEndpoint(w, r, route, func(req *http.Request) (*eprun.Caller, error) { return siteCaller(req, viewer, access) },
		r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r))
}

// runSiteEndpoint runs the endpoint r names in the application environment of
// route's name as the caller caller answers. withheld keeps the request's
// application cookies from the handler.
func (p *Pages) runSiteEndpoint(w http.ResponseWriter, r *http.Request, route *site.Route, caller func(*http.Request) (*eprun.Caller, error), withheld bool) {
	entry := p.application(r.Context(), route.PartOf)
	if entry == nil {
		http.NotFound(w, r)
		return
	}
	if route.PartOfEnvironment == "" {
		httpjson.WriteError(w, http.StatusNotFound, noEnvironment(route.PartOf, route.Environment))
		return
	}
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		http.Error(w, "the page could not be served", http.StatusInternalServerError)
		return
	}
	name, rest, found := strings.Cut(strings.TrimPrefix(r.URL.Path, prefixEP), "/")
	if found {
		rest = pathSep + rest
	}
	p.Server.ServePage(w, r, ephttp.PageRoute{
		Application: entry.app.ID, Environment: route.PartOfEnvironment, Name: name, Rest: rest, Nonce: base64.RawStdEncoding.EncodeToString(raw[:]),
		Caller: caller,
		SignIn: func(rw http.ResponseWriter, _ *http.Request) {
			httpjson.WriteError(rw, http.StatusUnauthorized, "this endpoint needs a signed-in person, and this site is public; make the environment private to sign people in")
		},
		// The application's own cookies (#2555) on the site's address too, so a
		// site calling its application's JSON endpoints keeps a session: the
		// same prefix and the same refusal of a cross-origin write as on the
		// application's page origin.
		CookiePrefix: p.cookiePrefix(), Secure: p.Secure,
		CookiesWithheld: withheld,
	})
}

// siteChallenge issues the bot check challenge for an endpoint of the
// application route is a part of, resolved where this address's /endpoints/
// calls run: the application environment of the site environment's name
// (#3031). An application with no environment of that name answers 404
// saying so, as its endpoints do.
func (p *Pages) siteChallenge(w http.ResponseWriter, r *http.Request, route *site.Route) {
	entry := p.application(r.Context(), route.PartOf)
	if entry == nil {
		http.NotFound(w, r)
		return
	}
	if route.PartOfEnvironment == "" {
		httpjson.WriteError(w, http.StatusNotFound, noEnvironment(route.PartOf, route.Environment))
		return
	}
	p.Server.ServeChallenge(w, r, ephttp.PageRoute{Application: entry.app.ID, Environment: route.PartOfEnvironment})
}

// siteCaller is who a site environment's endpoint runs as. Administrator is
// read from the live persona, never from the cookie.
func siteCaller(r *http.Request, viewer *epform.Viewer, access *Access) (*eprun.Caller, error) {
	if viewer == nil {
		return nil, nil //nolint:nilnil // a nil visitor is somebody not signed in, which is no failure
	}
	if !fromThisOrigin(r) {
		return nil, ephttp.ErrForbidden
	}
	admin := access != nil && access.IsAdmin != nil && access.IsAdmin(viewer.Persona)
	return &eprun.Caller{UserID: viewer.UserID, Email: viewer.Email, AuthType: "browser_session", Admin: admin, Persona: viewer.Persona}, nil
}

// fromThisOrigin reports whether the browser says the request came from this
// origin, or was typed or bookmarked by the person.
func fromThisOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		return sameOrigin(r)
	}
	return false
}

// noEnvironment is what a site environment's endpoint answers when its
// application has no environment of its name (#2709).
func noEnvironment(app, env string) string {
	return fmt.Sprintf("application %s has no environment named %s; add one to run this site environment's endpoints", app, env)
}
