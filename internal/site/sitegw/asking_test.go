package sitegw

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
)

const strangerMail = "sam@example.com"

// askLog is the requests for access as the portal's store keeps them.
type askLog struct {
	asked   sitecards.Asked
	err     error
	envs    []string
	message string
}

func asking(log *askLog) accessOption {
	return func(a *Access) {
		a.Asks = &Asks{
			Before: func(_ context.Context, siteID, userID string) (sitecards.Asked, error) {
				if siteID != testSiteID || userID == "" {
					return sitecards.Asked{}, errors.New("asked about something else")
				}
				return log.asked, nil
			},
			Ask: func(_ context.Context, _, env string, _ epform.Viewer, message string) error {
				if log.err != nil {
					return log.err
				}
				log.envs, log.message = append(log.envs, env), message
				at := a.now()
				log.asked.Since = &at
				return nil
			},
		}
	}
}

// post sends the form that asks for access as a browser at origin does.
func (ah *accessHarness) post(origin string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+testOwnHost+pathSiteAsk, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", origin)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	ah.gateway.Wrap(http.NotFoundHandler()).ServeHTTP(w, r)
	return w
}

func TestRefused_CanAskForAccess(t *testing.T) {
	log := &askLog{}
	ah := newAccessHarness(asking(log))
	me := ah.cookieFor(epform.Viewer{UserID: "u9", Email: strangerMail, Persona: personaUser})

	rec := ah.open("/plans/?q=1", me)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assertRefusalHeaders(t, rec)
	assertNoRelease(t, rec)
	body := rec.Body.String()
	assert.Contains(t, body, "You cannot open this site")
	assert.Contains(t, body, strangerMail)
	assert.Contains(t, body, `name="path" value="/plans/?q=1"`)
	assert.Contains(t, body, "account=other")
	for _, theirs := range []string{ownerMail, "marketing"} {
		assert.NotContains(t, strings.ReplaceAll(body, testOwnHost, ""), theirs, "whose site it is, and its name, are not told")
	}

	form := url.Values{"path": {"/plans/?q=1"}, "message": {"  I plan\r\nthe launch.  "}}
	rec = ah.post("http://"+testOwnHost, form, me)
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, []string{site.EnvDev}, log.envs, "the environment they were refused, no other")
	assert.Equal(t, "I plan\nthe launch.", log.message)

	rec = ah.open(rec.Header().Get(headerLoc), me)
	assert.Contains(t, rec.Body.String(), "Your request was sent")
	assert.Contains(t, ah.open("/plans/", me).Body.String(), "You asked today with ")

	log.asked = sitecards.Asked{TooOften: true}
	assert.Contains(t, ah.open("/plans/", me).Body.String(), "You have asked three times today")

	ah.db.grants[testSiteID+"/"+strangerMail] = site.LevelView
	rec = ah.open(pathSiteAsk+"?path=%2Fplans%2F", me)
	assert.Equal(t, "/plans/", rec.Header().Get(headerLoc), "access came meanwhile")
}

func TestAsk_RefusesWhatIsNotTheirs(t *testing.T) {
	form := url.Values{"path": {"//evil.example/"}, "message": {strings.Repeat("é", 1001)}}
	log := &askLog{}
	ah := newAccessHarness(asking(log))
	me := ah.cookieFor(epform.Viewer{UserID: "u9", Email: strangerMail, Persona: personaUser})

	rec := ah.post("https://evil.example", form, me)
	assert.Equal(t, http.StatusForbidden, rec.Code, "another site cannot ask in somebody's name")

	rec = ah.post("http://"+testOwnHost, form, me)
	assert.Contains(t, rec.Body.String(), "Your message has 1001 characters. It can have at most 1000.")
	assert.Contains(t, rec.Body.String(), `name="path" value="/"`, "a path on another host is dropped")

	rec = ah.post("http://"+testOwnHost, form)
	assert.Equal(t, http.StatusFound, rec.Code, "nobody signed in signs in first")

	rec = ah.post("http://"+testOwnHost, url.Values{}, ah.cookieFor(viewerOf(ownerMail)))
	assert.Equal(t, "/", rec.Header().Get(headerLoc), "somebody with access has nothing to ask for")

	unverified := ah.cookieFor(epform.Viewer{UserID: "u9", Email: strangerMail, EmailUnverified: true})
	rec = ah.post("http://"+testOwnHost, url.Values{}, unverified)
	assert.NotContains(t, rec.Body.String(), "Ask for access", "an address nobody confirmed asks for nothing")
	assert.Empty(t, log.envs)

	log.err = errors.New("db down at 10.0.0.7")
	rec = ah.post("http://"+testOwnHost, url.Values{}, me)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotContains(t, rec.Body.String(), "10.0.0.7")
}

func TestRefused_AnUnconfirmedAddress(t *testing.T) {
	ah := newAccessHarness()
	rec := ah.open("/", ah.cookieFor(epform.Viewer{UserID: "u9", Email: "made-1f2e@unverified.local", Stated: viewerAddr, EmailUnverified: true}))
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "Your email address is not confirmed")
	assert.Contains(t, rec.Body.String(), viewerAddr)
	assert.NotContains(t, rec.Body.String(), "unverified.local", "nobody has seen the address the platform made")
	assert.Contains(t, rec.Body.String(), "account=again")
}

func TestSignIn_AsAnotherAccount(t *testing.T) {
	ah := newAccessHarness()
	rec := ah.open("/_signin?path=%2Fplans%2F&account=other", ah.cookieFor(viewerOf(strangerMail)))
	handoff, err := url.Parse(rec.Header().Get(headerLoc))
	require.NoError(t, err)
	require.Equal(t, "other", handoff.Query().Get("account"))

	w := httptest.NewRecorder()
	ah.access.Handoff(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, handoff.String(), http.NoBody))
	login, err := url.Parse(w.Header().Get(headerLoc))
	require.NoError(t, err)
	assert.Equal(t, "/portal/auth/login", login.Path, "the session the browser has is not used")
	assert.Equal(t, "select_account", login.Query().Get("prompt"))
	back, err := url.Parse(login.Query().Get("return_to"))
	require.NoError(t, err)
	assert.Equal(t, SiteHandoffPath, back.Path)
	assert.Empty(t, back.Query().Get("account"), "the second time round it hands over")
	assert.Equal(t, handoff.Query().Get("state"), back.Query().Get("state"))
}

func TestSignOut_ComesBackToTheSite(t *testing.T) {
	ah := newAccessHarness()
	portal := func(target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, portalURL+target, http.NoBody)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		mux := http.NewServeMux()
		mux.HandleFunc(SiteSignOutPath, ah.access.SignOut)
		mux.HandleFunc("/portal/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
		ah.access.AfterSignOut(mux).ServeHTTP(w, r)
		return w
	}
	rec := portal(SiteSignOutPath + "?host=" + testOwnHost)
	assert.Equal(t, portalLogoutPath, rec.Header().Get(headerLoc))
	kept := rec.Result().Cookies()
	require.Len(t, kept, 1)
	assert.True(t, kept[0].HttpOnly)

	ah.viewer = nil
	rec = portal(portalHome, kept[0])
	assert.Equal(t, "http://"+testOwnHost+pathSiteSignedOut, rec.Header().Get(headerLoc))
	assert.Negative(t, rec.Result().Cookies()[0].MaxAge, "once")

	assert.Equal(t, http.StatusTeapot, portal("/portal/assets", kept[0]).Code)
	assert.Equal(t, http.StatusTeapot, portal(portalHome).Code)
	elsewhere := &http.Cookie{Name: kept[0].Name, Value: "evil.example", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	assert.Equal(t, http.StatusTeapot, portal(portalHome, elsewhere).Code, "only an address of a private site is gone to")
	assert.Empty(t, portal(SiteSignOutPath+"?host=evil.example").Result().Cookies())

	rec = ah.open(pathSiteSignedOut)
	assert.Contains(t, rec.Body.String(), "You are signed out")
	assertRefusalHeaders(t, rec)
	assert.Equal(t, "/", ah.open(pathSiteSignedOut, ah.cookieFor(viewerOf(ownerMail))).Header().Get(headerLoc))
}

// browser asks as a browser window does.
func (h *harness) browser(host, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+host+target, http.NoBody)
	r.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	r.Header.Set("Sec-Fetch-Dest", "document")
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.gateway.Wrap(http.NotFoundHandler()).ServeHTTP(w, r)
	return w
}

// TestDoors_ABrowserGetsAPageAndAProgramItsText is #3537 on a site's address.
func TestDoors_ABrowserGetsAPageAndAProgramItsText(t *testing.T) {
	ah := newAccessHarness()
	me := ah.cookieFor(viewerOf(ownerMail))
	noFiles := ah.addRelease(2, nil, testFile{path: indexFile, body: "home", contentType: ctHTML})
	ah.store.own["blog"] = &site.Route{SiteID: testSiteID, Site: "blog", Environment: site.EnvDev, Release: noFiles}
	ah.store.own["empty"] = &site.Route{SiteID: "s3", Site: "empty", Environment: site.EnvDev}
	for name, tc := range map[string]struct {
		host, target, page, text string
		status                   int
		cookie                   *http.Cookie
	}{
		"no page":        {host: otherHost, target: "/nope", page: "This page does not exist", text: "not found\n", status: http.StatusNotFound},
		"no release":     {host: "empty." + testPagesDomain, target: "/", page: "This site is not ready yet", text: "this environment has no release yet\n", status: http.StatusNotFound},
		"pages domain":   {host: testPagesDomain, target: "/", page: "There is no site here", text: "404 page not found\n", status: http.StatusNotFound},
		"half a sign-in": {host: testOwnHost, target: "/_auth?path=%2Fplans%2F", page: "Open the page once more", text: "could not be completed", status: http.StatusBadRequest},
		"sign out":       {host: testOwnHost, target: pathSiteSignOut, page: "Sign out of this site?", text: "signing out takes a POST\n", status: http.StatusMethodNotAllowed, cookie: me},
	} {
		t.Run(name, func(t *testing.T) {
			var cookies []*http.Cookie
			if tc.cookie != nil {
				cookies = append(cookies, tc.cookie)
			}
			rec := ah.browser(tc.host, tc.target, cookies...)
			assert.Equal(t, tc.status, rec.Code)
			assert.Contains(t, rec.Body.String(), "<h1>"+tc.page+"</h1>")
			assert.Equal(t, noStore, rec.Header().Get(hdrCache))
			assert.Equal(t, noIndex, rec.Header().Get(hdrRobots))

			rec = ah.send(http.MethodGet, tc.host, tc.target, cookies...)
			assert.Equal(t, tc.status, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.text)
			assert.NotContains(t, rec.Body.String(), "<")
		})
	}
}

func TestHandoff_ABadLinkShowsNoAddress(t *testing.T) {
	ah := newAccessHarness()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, portalURL+SiteHandoffPath+"?site=marketing&host=evil.example&path=%2F&state="+strings.Repeat("a", 64), http.NoBody)
	r.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	ah.access.Handoff(w, r)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "This link does not work")
	assert.NotContains(t, w.Body.String(), "evil.example")
}

// TestCards_AreDrawnWithoutAName is a gateway nobody gave a deployment.
func TestCards_AreDrawnWithoutAName(t *testing.T) {
	var p *sitecards.Pages
	w := httptest.NewRecorder()
	p.Show(w, http.StatusNotFound, p.Nothing("x.example"))
	assert.Contains(t, w.Body.String(), "There is no site here")
	assert.NotContains(t, w.Body.String(), "Find it in")
	assert.Equal(t, 5*time.Minute, signedOutTTL)
}
