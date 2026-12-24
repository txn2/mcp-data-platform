package sitegw

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestatus"
)

// hdrRetryAfter is the header an offline answer says when to come back with.
const hdrRetryAfter = "Retry-After"

// serveStatus answers a request to an environment that is offline or
// redirecting (#2631, #2632), in place of its release and its endpoints, and
// reports whether it answered. It runs after the access check, so on a
// private address only someone who may open the environment learns its
// status or where it points.
func (g *Gateway) serveStatus(w http.ResponseWriter, r *http.Request, route *site.Route) bool {
	switch route.Status.Status {
	case site.StatusOffline:
		serveOffline(w, r, route, g.now())
		return true
	case site.StatusRedirect:
		target, err := url.Parse(route.Status.RedirectTo)
		if err != nil || target.Scheme != "https" || target.Host == "" {
			// Checked when it was set; a row that no longer parses is
			// answered as unavailable rather than followed.
			serveOffline(w, r, route, g.now())
			return true
		}
		h := w.Header()
		h.Set(hdrCache, noStore)
		h.Set(hdrRobots, noIndex)
		h.Set("Location", sitestatus.RedirectLocation(target, route.Status.KeepPath, r.URL.Path, r.URL.RawQuery))
		w.WriteHeader(http.StatusFound)
		return true
	}
	return false
}

// now is the gateway's clock.
func (g *Gateway) now() time.Time {
	if g.deps.Now != nil {
		return g.deps.Now()
	}
	return time.Now()
}

// serveOffline answers 503 with the platform's offline page: the site's name
// and the message, as text. Retry-After is sent while the expected-back time
// is ahead; a 503 tells a search engine the outage is temporary.
func serveOffline(w http.ResponseWriter, r *http.Request, route *site.Route, now time.Time) {
	h := w.Header()
	h.Set(hdrRobots, noIndex)
	h.Set(hdrNosniff, nosniff)
	if after := sitestatus.RetryAfter(route.Status.BackAt, now); after != "" {
		h.Set(hdrRetryAfter, after)
	}
	view := offlineView{Site: route.Site, Message: route.Status.Message}
	if view.Message == "" {
		view.Message = sitestatus.DefaultOfflineMessage
	}
	if b := route.Status.BackAt; b != nil && b.After(now) {
		view.BackAt = b.UTC().Format("Mon 2 Jan 2006, 15:04 UTC")
	}
	(*Access)(nil).page(w, r, http.StatusServiceUnavailable, view)
}

// Tile answers a request the page an environment's tile is drawn from makes
// (#2658), by the rules the environment's own address serves its release
// with: the file, a directory's index, the release's redirects and rewrites,
// its mounted media and its 404 page.
//
// The page is drawn as the site's owner (#2747), resolved from the live
// directory and persona registry for the draw: /_viewer names them, and an
// application endpoint runs as them, as it does when they open the
// environment. A pages address has no signed-out visitor, so the tile shows
// a page someone sees. With no owner (removed from the directory, or holding
// no persona) /_viewer names nobody and an endpoint answers 401. Only GET and
// HEAD reach an endpoint: any other method answers 405 without running a
// script. The run's caller is marked eprun.AuthTypeSiteTile, which its audit
// row records, and the request's application cookies are withheld. Nothing is
// counted as the site's traffic.
//
// A page captured on an environment opened to its application's people is
// drawn as the person the capture names (#3006): /_viewer names them, and an
// endpoint answering the application's people runs as them, read from the
// request's context alone.
func (g *Gateway) Tile(w http.ResponseWriter, r *http.Request, route *site.Route, owner *epform.Viewer) {
	person := appidentity.Captured(r.Context(), route.PartOfID, route.PartOfEnvironment)
	switch {
	case r.URL.Path == pathViewer && person != nil:
		writeAppViewer(w, person)
	case r.URL.Path == pathViewer:
		writeSiteViewer(w, owner)
	case strings.HasPrefix(r.URL.Path, prefixEP):
		g.tileEndpoint(w, r, route, owner)
	default:
		g.serveSite(w, r, route, nil)
	}
}

// tileEndpoint answers an application endpoint for a tile's page.
func (g *Gateway) tileEndpoint(w http.ResponseWriter, r *http.Request, route *site.Route, owner *epform.Viewer) {
	w.Header().Set(hdrCache, noStore)
	switch {
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.WriteError(w, http.StatusMethodNotAllowed, "a page being drawn for a tile reads and changes nothing")
	case route.PartOf == "" || g.deps.Pages == nil:
		g.serveSite(w, r, route, nil)
	case scriptsession.NoWrites(r.Context()):
		g.captureEndpoint(w, r, route, owner)
	case owner == nil:
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to use this endpoint")
	default:
		caller := &eprun.Caller{UserID: owner.UserID, Email: owner.Email, AuthType: eprun.AuthTypeSiteTile, Admin: owner.Admin, Persona: owner.Persona}
		g.deps.Pages.runSiteEndpoint(w, r, route, func(*http.Request) (*eprun.Caller, error) { return caller, nil }, true)
	}
}

// captureEndpoint answers an application endpoint for a page being captured
// (#2949), as the person asking, or as a visitor who is not signed in for
// someone who sees only what the environment shows anyone. The request's
// context has the run write nothing.
func (g *Gateway) captureEndpoint(w http.ResponseWriter, r *http.Request, route *site.Route, viewer *epform.Viewer) {
	var caller *eprun.Caller
	if viewer != nil {
		caller = &eprun.Caller{UserID: viewer.UserID, Email: viewer.Email, AuthType: eprun.AuthTypeSiteCapture, Admin: viewer.Admin, Persona: viewer.Persona}
	}
	g.deps.Pages.runSiteEndpoint(w, r, route, func(*http.Request) (*eprun.Caller, error) { return caller, nil }, true)
}

// CaptureWrite answers a write a page being captured makes to an endpoint of
// its own environment's application (#3113), with allow_writes on the site's
// default environment: run as the person capturing, as their own call there
// would run, and audited as their endpoint call. Anything but such an
// endpoint, a capture with nobody signed in, and a request whose context
// still refuses writes are not run.
func (g *Gateway) CaptureWrite(w http.ResponseWriter, r *http.Request, route *site.Route, viewer *epform.Viewer) {
	w.Header().Set(hdrCache, noStore)
	switch {
	case route.PartOf == "" || g.deps.Pages == nil || !strings.HasPrefix(r.URL.Path, prefixEP) || strings.HasPrefix(r.URL.Path+"/", prefixEP+"_preview/"):
		httpjson.WriteError(w, http.StatusNotFound, "a page being captured writes only to its environment's own application endpoints")
	case viewer == nil:
		httpjson.WriteError(w, http.StatusUnauthorized, "a page being captured writes only as a signed-in person")
	case scriptsession.NoWrites(r.Context()):
		w.Header().Set("Allow", "GET, HEAD")
		httpjson.WriteError(w, http.StatusMethodNotAllowed, "a page being captured writes nothing without allow_writes")
	default:
		caller := &eprun.Caller{UserID: viewer.UserID, Email: viewer.Email, AuthType: eprun.AuthTypeSiteCapture, Admin: viewer.Admin, Persona: viewer.Persona}
		g.deps.Pages.runSiteEndpoint(w, r, route, func(*http.Request) (*eprun.Caller, error) { return caller, nil }, true)
	}
}

// SiteOf is the site host serves, and whether the platform answers host at
// all: a site's address or domain names its site, and an application's page
// origin, the pages domain and any hostname under it are the platform's with
// no site. A host the platform does not answer is false.
func (g *Gateway) SiteOf(ctx context.Context, host string) (siteID string, served bool) {
	if host == "" {
		return "", false
	}
	if domain := g.pagesDomain(); domain != "" && (host == domain || strings.HasSuffix(host, "."+domain)) {
		served = true
	}
	route, err := g.route(ctx, host)
	if err != nil || route == nil {
		return "", served
	}
	return route.SiteID, true
}

// sitePage is one of the pages a site's own address answers in place of the
// site: to someone it does not open for, and for a site that is not there.
// Each is headed by the address it is served on, or the site's name.
type sitePage interface {
	framed() (*pageframe.Frame, pageframe.Page)
}

// signInView asks for a sign-in, then goes back to Target.
type signInView struct{ Host, Target string }

var signInPage = pageframe.New(`<h1>Sign in to open this site</h1>
<p>This site is private. Sign in with your platform account; you come back here afterwards.</p>
<div class="actions"><a class="btn primary" href="` + pathSiteSignIn + `?path={{.Target}}">Sign in</a></div>
`)

func (v signInView) framed() (*pageframe.Frame, pageframe.Page) {
	return signInPage, hostPage("Sign in to open this site", v.Host, v)
}

// noAccessView refuses someone who is signed in.
type noAccessView struct {
	Host, Email string
	Unverified  bool
}

var noAccessPage = pageframe.New(`<h1>You don't have access to this site</h1>
{{if .Unverified}}<p>You are signed in as {{.Email}}, and your sign-in provider has not verified that email address. Ask your administrator to verify it, then sign in again.</p>
{{else}}<p>You are signed in as {{.Email}}, and this address is not shared with you. Ask the person who sent you the link to share it with this account.</p>{{end}}
<div class="actions"><form method="post" action="` + pathSiteSignOut + `"><button type="submit" class="btn">Use another account</button></form></div>
`)

func (v noAccessView) framed() (*pageframe.Frame, pageframe.Page) {
	return noAccessPage, hostPage("No access to this site", v.Host, v)
}

// signedOutView names where the page goes next, read from configuration and
// never from the request.
type signedOutView struct{ Next string }

var signedOutPage = pageframe.New(`{{define "head"}}<meta http-equiv="refresh" content="0;url={{.Next}}">{{end}}<h1>Signing out</h1>
<p>This site has forgotten your sign-in.</p>
<div class="actions"><a class="btn primary" href="{{.Next}}">Continue</a></div>
`)

func (v signedOutView) framed() (*pageframe.Frame, pageframe.Page) {
	return signedOutPage, hostPage("Signing out", "", v)
}

// notFoundView is a hostname that serves nothing.
type notFoundView struct{ Host string }

var notFoundPage = pageframe.New(`<h1>Nothing is published here</h1>
<p>Check the address, or ask whoever sent it for the current link.</p>
`)

func (v notFoundView) framed() (*pageframe.Frame, pageframe.Page) {
	return notFoundPage, hostPage("Nothing is published here", v.Host, v)
}

// offlineView is what the offline page shows. Every field is written as text
// by html/template: no markup or link comes from the message.
type offlineView struct{ Site, Message, BackAt string }

var offlinePage = pageframe.New(`<h1>{{.Site}} is offline</h1>
<p class="lines">{{.Message}}</p>
{{if .BackAt}}<p>Expected back {{.BackAt}}</p>{{end}}
`)

func (v offlineView) framed() (*pageframe.Frame, pageframe.Page) {
	return offlinePage, hostPage(v.Site+" is offline", "", v)
}

// hostPage is a card headed by the address it is served on.
func hostPage(title, host string, body any) pageframe.Page {
	return pageframe.Page{Title: title, Brand: pageframe.Brand{Name: host}, Body: body}
}
