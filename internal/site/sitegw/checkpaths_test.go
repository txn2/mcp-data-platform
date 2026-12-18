package sitegw

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
)

// checkPaths is a check of paths by the gateway's routing, as sitepaths makes
// it.
func checkPaths(ctx context.Context, h *harness, route *site.Route, paths []string, manages bool) ([]sitepaths.Answer, error) {
	resolve, err := h.gateway.Router(ctx, route)
	if err != nil {
		return nil, err
	}
	answers, err := sitepaths.Answers(ctx, route, resolve, paths, manages)
	if err != nil {
		return nil, fmt.Errorf("checking paths: %w", err)
	}
	return answers, nil
}

// TestCheckPaths_AgreesWithWhatEachPathIsServed holds #3150: for every path,
// the check reports the status and target a request for it is answered with.
func TestRouter_AgreesWithWhatEachPathIsServed(t *testing.T) {
	h, _ := mediaHarness(t)
	rel := h.addRelease(1, []site.Redirect{
		{From: "/old/pricing.html", To: "/pricing/", Status: http.StatusMovedPermanently},
		{From: "/docs/v1/*", To: "/docs/:splat", Status: http.StatusFound},
		{From: "/app/*", To: "/app.html", Status: http.StatusOK},
		{From: "/gone/*", To: "/nothing.html", Status: http.StatusOK},
	},
		testFile{path: indexFile, body: "home", contentType: ctHTML},
		testFile{path: "about/index.html", body: "about", contentType: ctHTML},
		testFile{path: "pricing/index.html", body: "pricing", contentType: ctHTML},
		testFile{path: "app.html", body: "app", contentType: ctHTML},
		testFile{path: "style.css", body: "body{}", contentType: ctCSS},
		testFile{path: notFound, body: "missing", contentType: ctHTML},
	)
	h.mapHost(rel)
	route := &site.Route{SiteID: testSiteID, Site: "marketing", Environment: "prod", Release: rel}
	paths := []string{
		"/", "/about/", "/about", "/old/pricing.html", "/docs/v1/intro", "/app/orders/7", "/gone/x",
		"/style.css", "/media/logo.png", "/media/none.png", "/missing/", "https://old.example.com/about/?x=1",
	}
	got, err := checkPaths(context.Background(), h, route, paths, false)
	require.NoError(t, err)
	require.Len(t, got, len(paths))
	for i, p := range paths {
		u, err := url.Parse(p)
		require.NoError(t, err)
		rec := h.get(testSiteHost, u.Path)
		assert.Equal(t, rec.Code, got[i].Status, "status of %s", p)
		assert.Equal(t, rec.Header().Get("Location"), got[i].Target, "target of %s", p)
		assert.Equal(t, p, got[i].Path)
	}
	want := map[string]string{
		"/": sitepaths.Page, "/about/": sitepaths.Page, "/about": sitepaths.Redirect, "/old/pricing.html": sitepaths.Redirect, "/docs/v1/intro": sitepaths.Redirect,
		"/app/orders/7": sitepaths.Page, "/gone/x": sitepaths.NotFound, "/style.css": sitepaths.File, "/media/logo.png": sitepaths.File,
		"/media/none.png": sitepaths.NotFound, "/missing/": sitepaths.NotFound, "https://old.example.com/about/?x=1": sitepaths.Page,
	}
	for _, a := range got {
		assert.Equal(t, want[a.Path], a.Result, a.Path)
	}
	assert.Equal(t, "rewrite", got[5].From)
	assert.Equal(t, "media", got[8].From)
}

// TestCheckPaths_StatusRoutesAndHiddenMaps: an offline environment answers
// 503 for every path, a redirecting one its target, a site route is named as
// one, a private source map is not found to anyone who does not manage the
// site, and a line that is no path is invalid.
func TestRouter_StatusRoutesAndHiddenMaps(t *testing.T) {
	h := newHarness(Deps{})
	rel := h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML},
		testFile{path: "app.js.map", body: "{}", contentType: "application/json"})
	rel.PrivateMaps = true
	route := &site.Route{SiteID: testSiteID, Release: rel, PartOf: "store"}
	ctx := context.Background()

	got, err := checkPaths(ctx, h, route, []string{"/app.js.map", "/endpoints/orders", pathViewer, "no-slash", "::"}, false)
	require.NoError(t, err)
	assert.Equal(t, sitepaths.NotFound, got[0].Result)
	assert.Equal(t, sitepaths.Endpoint, got[1].Result)
	assert.Equal(t, sitepaths.Endpoint, got[2].Result)
	assert.Equal(t, sitepaths.Invalid, got[3].Result)
	assert.Equal(t, sitepaths.Invalid, got[4].Result)

	got, err = checkPaths(ctx, h, route, []string{"/app.js.map"}, true)
	require.NoError(t, err)
	assert.Equal(t, sitepaths.File, got[0].Result, "a manager is served the map")

	route.Status = site.EnvironmentStatus{Status: site.StatusOffline}
	got, err = checkPaths(ctx, h, route, []string{"/"}, false)
	require.NoError(t, err)
	assert.Equal(t, sitepaths.Answer{Path: "/", Result: sitepaths.Offline, Status: http.StatusServiceUnavailable}, got[0])

	route.Status = site.EnvironmentStatus{Status: site.StatusRedirect, RedirectTo: "https://status.example.com", KeepPath: true}
	got, err = checkPaths(ctx, h, route, []string{"/a/"}, false)
	require.NoError(t, err)
	assert.Equal(t, "https://status.example.com/a/", got[0].Target)
	assert.Equal(t, http.StatusFound, got[0].Status)

	route.Status = site.EnvironmentStatus{Status: site.StatusRedirect, RedirectTo: "::"}
	got, err = checkPaths(ctx, h, route, []string{"/a/"}, false)
	require.NoError(t, err)
	assert.Equal(t, sitepaths.Offline, got[0].Result)

	_, err = checkPaths(ctx, h, &site.Route{}, []string{"/"}, false)
	assert.ErrorIs(t, err, sitepaths.ErrNoRelease)
}

// TestCheckPaths_AnUnreadableMountIsReported: a mounted file the store cannot
// find is reported, the others still answered.
func TestRouter_AnUnreadableMountIsReported(t *testing.T) {
	h, media := mediaHarness(t)
	rel := h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML})
	media.findErr = assert.AnError
	got, err := checkPaths(context.Background(), h, &site.Route{SiteID: testSiteID, Release: rel}, []string{"/media/logo.png", "/"}, false)
	require.NoError(t, err)
	assert.Equal(t, sitepaths.Unreadable, got[0].Result)
	assert.Equal(t, sitepaths.Page, got[1].Result)
}
