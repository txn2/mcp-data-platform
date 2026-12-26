package sitegw

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
)

const (
	pathSiteAsk       = "/_ask"
	pathSiteSignedOut = "/_signedout"
	// SiteSignOutPath is the portal route that ends the portal's own sign-in
	// for somebody signing out of a site, and remembers where to return.
	SiteSignOutPath = "/sites/signout"
	// portalHome is where a sign-out at the identity provider returns to.
	portalHome = "/portal/"

	cookieSignedOut = "site_signed_out"
	signedOutTTL    = 5 * time.Minute
	maxAskBody      = 16 << 10
)

// Asks asks a site's owner for access from the page that refuses it (#3535),
// by the portal's own rules for such requests.
type Asks struct {
	// Before is what the person asked for this site before.
	Before func(ctx context.Context, siteID, userID string) (sitecards.Asked, error)
	// Ask records a request for one environment and tells the owner; one past
	// the day's limit is an error, and Before then says so.
	Ask func(ctx context.Context, siteID, env string, v epform.Viewer, message string) error
}

// refuse answers somebody the site does not open for: with a way to ask, or
// what came of asking. just is true on the page after they asked.
func (a *Access) refuse(w http.ResponseWriter, r *http.Request, route *site.Route, v epform.Viewer, how refusal) {
	who := sitecards.Visitor{
		Host: site.NormalizeHost(r.Host), Email: v.Email, Target: how.target, SignInPath: pathSiteSignIn, AskPath: pathSiteAsk,
		Problem: how.problem, MayAsk: a.Asks != nil && v.UserID != "" && v.Email != "" && !v.EmailUnverified,
	}
	if how.verdict == verdictUnverified {
		who.Email = v.Stated
		a.cards.Show(w, http.StatusForbidden, a.cards.Unconfirmed(who))
		return
	}
	var before sitecards.Asked
	if who.MayAsk {
		var err error
		if before, err = a.Asks.Before(r.Context(), route.SiteID, v.UserID); err != nil {
			reqlog.Failed(r, "sites: reading requests for access failed", err)
		}
	}
	a.cards.Show(w, http.StatusForbidden, a.cards.Refused(who, before, how.asked, a.now()))
}

// refusal is how a refused request is answered.
type refusal struct {
	verdict verdict
	// target is the page to return to.
	target string
	// asked is true on the page after they asked, and problem is why what
	// they wrote was not sent.
	asked   bool
	problem string
}

// sentFromHere holds a form to this site and to a length, and answers one from
// another site itself.
func sentFromHere(w http.ResponseWriter, r *http.Request) bool {
	if err := http.NewCrossOriginProtection().Check(r); err != nil {
		http.Error(w, "this request came from another site", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAskBody)
	return true
}

// pageWanted is the page of this site the request names, the first page when it
// names none here.
func pageWanted(r *http.Request) string {
	target := r.FormValue(queryPath)
	if !isLocalURL(target) {
		return pathSep
	}
	return target
}

// ask is the /_ask route: POST records a request for access to this
// environment, and GET is the page it leads to. Both are for a person signed
// in here whom the site refuses; anybody else goes to the page they wanted.
func (a *Access) ask(w http.ResponseWriter, r *http.Request, route *site.Route) {
	w.Header().Set(hdrCache, noStore)
	post := r.Method == http.MethodPost
	if post && !sentFromHere(w, r) {
		return
	}
	target := pageWanted(r)
	v, ok := a.openViewer(r, route)
	if !ok {
		a.startSignIn(w, r, route, signInAsk{target: askedAt(target)})
		return
	}
	v.Persona = a.livePersona(v)
	verdict, err := a.decide(r.Context(), route, v)
	switch {
	case err != nil:
		a.unreadable(w, r, "sites: reading access failed", err)
	case verdict == verdictOpen:
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, target, http.StatusSeeOther) // #nosec G710 -- target passed isLocalURL in pageWanted
	case post && verdict == verdictRefused && a.Asks != nil:
		a.record(w, r, route, v, target)
	default:
		a.refuse(w, r, route, v, refusal{verdict: verdict, target: target, asked: true})
	}
}

// record sends the request, and leads to the page that says so: loading that
// one again sends nothing.
func (a *Access) record(w http.ResponseWriter, r *http.Request, route *site.Route, v epform.Viewer, target string) {
	message := strings.TrimSpace(strings.ReplaceAll(r.FormValue(pageframe.AskField), "\r\n", "\n"))
	if n := utf8.RuneCountInString(message); n > pageframe.AskLimit {
		a.refuse(w, r, route, v, refusal{target: target, problem: fmt.Sprintf("Your message has %d characters. It can have at most %d.", n, pageframe.AskLimit)})
		return
	}
	if v.UserID == "" || v.Email == "" || v.EmailUnverified {
		a.refuse(w, r, route, v, refusal{target: target})
		return
	}
	if err := a.Asks.Ask(r.Context(), route.SiteID, route.Environment, v, message); err != nil {
		before, readErr := a.Asks.Before(r.Context(), route.SiteID, v.UserID)
		if readErr != nil || before.Since == nil && !before.TooOften {
			a.unreadable(w, r, "sites: asking for access failed", err)
			return
		}
	}
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, askedAt(target), http.StatusSeeOther) // #nosec G710 -- this site's own path; the target is only its URL-encoded value
}

// askedAt is the page after asking for the one at target.
func askedAt(target string) string {
	return pathSiteAsk + "?" + url.Values{queryPath: {target}}.Encode()
}

// leave forgets this hostname's sign-in and answers a page that goes on to
// end the portal's. It is not a redirect: the form posting here is held to
// form-action 'self', and Chromium applies that to where a form submission is
// redirected.
func (a *Access) leave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(hdrCache, noStore)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		a.cards.Refuse(w, r, http.StatusMethodNotAllowed, a.cards.AskSignOut(site.NormalizeHost(r.Host), pathSiteSignOut), func() {
			http.Error(w, "signing out takes a POST", http.StatusMethodNotAllowed)
		})
		return
	}
	a.setCookie(w, cookieSiteViewer, "", -1)
	host := site.NormalizeHost(r.Host)
	next := strings.TrimSuffix(a.PortalURL, pathSep) + SiteSignOutPath + "?" + url.Values{queryHost: {host}}.Encode()
	a.cards.SigningOut(w, host, next)
}

// signedOut is the page a sign-out ends on.
func (a *Access) signedOut(w http.ResponseWriter, r *http.Request, route *site.Route) {
	if _, ok := a.openViewer(r, route); ok {
		http.Redirect(w, r, pathSep, http.StatusFound)
		return
	}
	a.cards.Show(w, http.StatusOK, a.cards.SignedOut(site.NormalizeHost(r.Host), sitecards.SignIn(pathSiteSignIn, pathSep, "")))
}

// SignOut is the portal route a site's sign-out goes on to. It keeps the
// site's hostname in a cookie and ends the portal's sign-in; the identity
// provider returns to the portal alone (AfterSignOut), whose address is the one
// it knows.
func (a *Access) SignOut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(hdrCache, noStore)
	if host := a.privateHost(r.Context(), r.URL.Query().Get(queryHost)); host != "" {
		a.setCookie(w, cookieSignedOut, host, int(signedOutTTL.Seconds()))
	}
	http.Redirect(w, r, portalLogoutPath, http.StatusFound)
}

// AfterSignOut sends a browser that comes back to the portal from signing out
// of a site to that site's own page about it. The hostname in the cookie only
// chooses: it must be one the store says is a private address of a site.
func (a *Access) AfterSignOut(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != portalHome || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(a.cookieName(cookieSignedOut))
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		a.setCookie(w, cookieSignedOut, "", -1)
		host := a.privateHost(r.Context(), c.Value)
		viewer, _ := a.Session(r)
		if host == "" || viewer != nil {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set(hdrCache, noStore)
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, a.at(host, pathSiteSignedOut, nil), http.StatusFound) // #nosec G710 -- the host resolved, through the store, to a private environment
	})
}

// privateHost is host when it is a private address of a site, "" otherwise.
func (a *Access) privateHost(ctx context.Context, host string) string {
	host = site.NormalizeHost(host)
	if a.resolve == nil || site.ValidateHostname(host) != nil {
		return ""
	}
	route, err := a.resolve(ctx, host)
	if err != nil || route == nil || route.Application != "" || !route.Private {
		return ""
	}
	return host
}
