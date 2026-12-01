package sitegw

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// fakeIdentity is an application environment's sign-in: who is signed in,
// by the cookie a request carries, and which paths it answered.
type fakeIdentity struct {
	served  []appidentity.Target
	session map[string]*appidentity.Person
	fail    error
}

func (f *fakeIdentity) Serve(w http.ResponseWriter, r *http.Request, t appidentity.Target) {
	f.served = append(f.served, t)
	w.WriteHeader(http.StatusTeapot)
	_, _ = w.Write([]byte(r.URL.Path))
}

func (f *fakeIdentity) Session(r *http.Request, appID, env string) (*appidentity.Person, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	c, err := r.Cookie("app-test")
	if err != nil {
		return nil, appidentity.ErrNoSession
	}
	p, ok := f.session[appID+"/"+env+"/"+c.Value]
	if !ok {
		return nil, appidentity.ErrNoSession
	}
	return p, nil
}

// appHost is a site environment that is part of application partner's prod.
const appHost = "partner-web--prod." + testPagesDomain

func appHarness(t *testing.T, applicationAccess bool) (*harness, *fakeIdentity) {
	t.Helper()
	id := &fakeIdentity{session: map[string]*appidentity.Person{
		"app_1/prod/dana": {Issuer: "https://idp.example", Subject: "u-1", Email: "dana@partner.example", EmailVerified: true},
	}}
	h := newHarness(Deps{Identity: id})
	rel := h.addRelease(1, nil, testFile{path: "index.html", body: "<h1>partner</h1>", contentType: "text/html"})
	h.store.own[site.EnvLabel("partner-web", "prod")] = &site.Route{
		SiteID: testSiteID, Site: "partner-web", Environment: "prod", Release: rel, Private: true,
		PartOf: "partner", PartOfID: "app_1", PartOfEnvironment: "prod", ApplicationAccess: applicationAccess,
	}
	return h, id
}

func withCookie(v string) http.Header {
	return http.Header{"Cookie": {"app-test=" + v}}
}

func TestAppSignIn_PathsAreAnsweredBeforeAccess(t *testing.T) {
	h, id := appHarness(t, true)
	rec := h.get(appHost, appidentity.PathStart)
	assert.Equal(t, http.StatusTeapot, rec.Code)
	require.Len(t, id.served, 1)
	assert.Equal(t, appidentity.Target{ApplicationID: "app_1", Application: "partner", Environment: "prod", Host: appHost}, id.served[0])
}

func TestAppAccess_SendsSomeoneWithNoSessionToTheApplicationsSignIn(t *testing.T) {
	h, _ := appHarness(t, true)
	rec := h.get(appHost, "/orders?x=1")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, appidentity.StartURL("/orders?x=1"), rec.Header().Get("Location"), "the application's sign-in, never the portal's")
	assert.Equal(t, noStore, rec.Header().Get(hdrCache))
	post := h.do(http.MethodPost, appHost, "/orders", nil)
	assert.Equal(t, http.StatusUnauthorized, post.Code)
}

func TestAppAccess_ServesTheApplicationsPersonWithNoGrant(t *testing.T) {
	h, _ := appHarness(t, true)
	rec := h.do(http.MethodGet, appHost, "/", withCookie("dana"))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "partner")
	assert.Equal(t, cachePrivate, rec.Header().Get(hdrCache))

	viewer := h.do(http.MethodGet, appHost, pathViewer, withCookie("dana"))
	require.Equal(t, http.StatusOK, viewer.Code)
	var got map[string]any
	require.NoError(t, json.Unmarshal(viewer.Body.Bytes(), &got))
	assert.Equal(t, "application", got["auth_type"])
	assert.Equal(t, "u-1", got["subject"])
	assert.NotContains(t, viewer.Body.String(), "token")

	stranger := h.do(http.MethodGet, appHost, "/", withCookie("someone-else"))
	assert.Equal(t, http.StatusFound, stranger.Code)
}

func TestAppAccess_ASessionStoreFailureIsNeverAnOpening(t *testing.T) {
	h, id := appHarness(t, true)
	id.fail = errors.New("down")
	rec := h.do(http.MethodGet, appHost, "/", withCookie("dana"))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestAppAccess_AnEnvironmentOfNoApplicationEnvironment(t *testing.T) {
	h, _ := appHarness(t, true)
	h.store.own[site.EnvLabel("partner-web", "prod")].PartOfEnvironment = ""
	assert.Equal(t, http.StatusNotFound, h.get(appHost, "/").Code)
	assert.Equal(t, http.StatusNotFound, h.get(appHost, appidentity.PathStart).Code, "no sign-in where there is no application environment")
}

func TestAppSignIn_PlatformAccessKeepsThePortalSignIn(t *testing.T) {
	h, _ := appHarness(t, false)
	rec := h.do(http.MethodGet, appHost, "/", withCookie("dana"))
	assert.NotEqual(t, http.StatusOK, rec.Code, "an application session never opens an environment with platform access")
}

func TestAppPerson_OnAPublicDomain(t *testing.T) {
	h, _ := appHarness(t, false)
	r := h.store.own[site.EnvLabel("partner-web", "prod")]
	public := *r
	public.Private = false
	h.store.hosts["www.partner.example"] = &public
	h.store.added = append(h.store.added, "www.partner.example")
	h.gateway.Invalidate("www.partner.example")
	viewer := h.do(http.MethodGet, "www.partner.example", pathViewer, withCookie("dana"))
	assert.Equal(t, http.StatusOK, viewer.Code)
	assert.Contains(t, viewer.Body.String(), `"auth_type":"application"`)
	nobody := h.get("www.partner.example", pathViewer)
	assert.Equal(t, http.StatusUnauthorized, nobody.Code)
}

// TestPages_AppSignInRunsInTheEnvironmentTheOriginServes: the page origin's
// sign-in paths and /_viewer read the application environment it runs, its
// last.
func TestPages_AppSignInRunsInTheEnvironmentTheOriginServes(t *testing.T) {
	id := &fakeIdentity{session: map[string]*appidentity.Person{"app_shop/prod/dana": {Subject: "u-1", Email: "dana@x"}}}
	ph := newPageHarness(func(p *Pages) { p.Identity = id })
	ph.apps.byName[appShop].Environments = []application.Environment{{Name: "dev"}, {Name: "prod"}}
	rec := ph.get(hostShop, appidentity.PathStart)
	assert.Equal(t, http.StatusTeapot, rec.Code)
	require.Len(t, id.served, 1)
	assert.Equal(t, "prod", id.served[0].Environment)
	assert.Equal(t, "app_shop", id.served[0].ApplicationID)

	viewer := ph.do(http.MethodGet, hostShop, pathViewer, withCookie("dana"))
	assert.Equal(t, http.StatusOK, viewer.Code)
	assert.Contains(t, viewer.Body.String(), `"subject":"u-1"`)
	assert.Equal(t, http.StatusUnauthorized, ph.get(hostShop, pathViewer).Code)

	none := newPageHarness()
	assert.Equal(t, http.StatusNotFound, none.get(hostShop, appidentity.PathStart).Code, "no sign-in with no identity service")
}

// On an environment opened to its application, a request to /endpoints/ is
// never sent to sign in: the endpoint's own access mode admits it, so a
// bearer token reaches the endpoint (#2878). A page still asks for a session.
func TestAppAccess_EndpointsAreTheEndpointsToAdmit(t *testing.T) {
	h, _ := appHarness(t, true)
	rec := h.do(http.MethodGet, appHost, "/endpoints/grants/", http.Header{"Authorization": {"Bearer partner-token"}})
	assert.NotEqual(t, http.StatusFound, rec.Code, "an endpoint request is not sent to the application's sign-in")
	assert.Empty(t, rec.Header().Get("Location"))
	assert.Equal(t, http.StatusFound, h.get(appHost, "/grants").Code, "a page still is")
}
