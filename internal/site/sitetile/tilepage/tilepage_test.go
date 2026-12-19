package tilepage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// answer is one canned answer of the fake gateway.
type answer struct {
	status int
	ctype  string
	body   string
	header map[string]string
	// refused is a call the endpoint answering here was refused.
	refused string
}

// gateway is a fake site gateway: paths it answers for the release, and the
// site each hostname serves.
type gateway struct {
	paths map[string]answer
	hosts map[string]string
	// asked is every path Tile was asked for, with the release it was asked
	// of.
	asked []string
	// routes and owners are what each Tile call was handed.
	routes []*site.Route
	owners []*epform.Viewer
}

func (g *gateway) Tile(w http.ResponseWriter, r *http.Request, route *site.Route, owner *epform.Viewer) {
	g.asked = append(g.asked, route.SiteID+":"+r.URL.RequestURI())
	g.routes, g.owners = append(g.routes, route), append(g.owners, owner)
	a, ok := g.paths[r.URL.Path]
	if a.refused != "" {
		scriptsession.NoteRefusal(r.Context(), a.refused)
	}
	if !ok {
		a = answer{status: http.StatusNotFound, ctype: "text/html", body: "<404.html>"}
	}
	for k, v := range a.header {
		w.Header().Set(k, v)
	}
	w.Header().Set("Content-Type", a.ctype)
	w.WriteHeader(a.status)
	_, _ = w.Write([]byte(a.body))
}

func (g *gateway) SiteOf(_ context.Context, host string) (string, bool) {
	id, ok := g.hosts[host]
	return id, ok
}

func newGateway() *gateway {
	return &gateway{
		paths: map[string]answer{
			"/":          {status: http.StatusOK, ctype: "text/html; charset=utf-8", body: "<index.html>"},
			"/app.js":    {status: http.StatusOK, ctype: "text/javascript", body: "<app.js>"},
			"/data.json": {status: http.StatusOK, ctype: "application/json", body: `{"ok":true}`},
			"/old":       {status: http.StatusMovedPermanently, ctype: "text/html", header: map[string]string{"Location": "/new/"}},
		},
		hosts: map[string]string{
			"shop.pages.example.com": "s1", "shop.example.com": "s1",
			"other.pages.example.com": "s2", "app.pages.example.com": "",
		},
	}
}

// releases is one site, its dev environment serving release 5 as a part of
// the shop application, and any release asked for.
type releases struct {
	err      error
	siteErr  error
	routeErr error
	owner    string
	// asked is every release number read by number.
	asked *[]int
}

func (r releases) Get(_ context.Context, id string) (*site.Site, error) {
	if r.siteErr != nil {
		return nil, r.siteErr
	}
	owner := r.owner
	if owner == "" {
		owner = "jane@example.com"
	}
	return &site.Site{ID: id, Name: "shop-site", OwnerEmail: owner}, nil
}

func (r releases) RouteEnv(_ context.Context, siteName, env string) (*site.Route, error) {
	if r.routeErr != nil {
		return nil, r.routeErr
	}
	return &site.Route{SiteID: "s1", Site: siteName, Environment: env, Release: &site.Release{ID: "rel-current", Number: 5}, PartOf: "shop", PartOfEnvironment: env}, nil
}

func (r releases) Release(_ context.Context, siteID string, n int) (*site.Release, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.asked != nil {
		*r.asked = append(*r.asked, n)
	}
	return &site.Release{ID: "rel-" + siteID, Number: n}, nil
}

func platformRoutes(p string, _ http.Header) (headless.File, bool) {
	if p == "/portal/vendor/lib.css" {
		return headless.File{Body: []byte("<lib.css>"), ContentType: "text/css"}, true
	}
	return headless.File{}, false
}

func page(t *testing.T, g *gateway) headless.Page {
	t.Helper()
	p, err := Release{Store: releases{}, Server: g, PlatformHost: "platform.example.com"}.Page(context.Background(), "s1", "dev", 3, platformRoutes)
	require.NoError(t, err)
	return p
}

// TestPage_OwnOriginIsTheReleaseAsItsAddressServesIt: the document and every
// file of the page's origin are the gateway's answers for the release, its
// redirects and not-found page included, and the page waits for a quiet
// network.
func TestPage_OwnOriginIsTheReleaseAsItsAddressServesIt(t *testing.T) {
	g := newGateway()
	p := page(t, g)
	assert.Equal(t, "<index.html>", string(p.Document))
	assert.Positive(t, p.Quiet, "a page that draws from what it fetches is waited on")
	assert.Greater(t, p.QuietMax, p.Quiet)
	assert.True(t, p.RequireSubresources, "a public script that did not arrive is retried, not drawn without")

	f, ok := p.Files("/data.json", nil)
	require.True(t, ok)
	assert.Equal(t, `{"ok":true}`, string(f.Body))
	assert.Equal(t, "application/json", f.ContentType)

	f, ok = p.Files("/old", nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusMovedPermanently, f.Status)
	assert.Equal(t, "/new/", f.Header["Location"], "a redirect reaches the page with where it goes")

	f, ok = p.Files("/missing.js", nil)
	require.True(t, ok, "every path is the gateway's to answer")
	assert.Equal(t, http.StatusNotFound, f.Status)
	assert.Equal(t, "<404.html>", string(f.Body))
	assert.Contains(t, g.asked, "s1:/data.json")
}

// TestPage_OtherHostnames: the same site's other addresses are the release,
// the platform's public routes are answered in process, another site or an
// application's origin is not found, and anything else is a public fetch.
func TestPage_OtherHostnames(t *testing.T) {
	g := newGateway()
	p := page(t, g)
	for _, tc := range []struct {
		url    string
		claim  bool
		status int
		body   string
	}{
		{"https://shop.example.com/app.js", true, http.StatusOK, "<app.js>"},
		{"https://shop.pages.example.com/data.json?v=2", true, http.StatusOK, `{"ok":true}`},
		{"https://platform.example.com/portal/vendor/lib.css", true, http.StatusOK, "<lib.css>"},
		{"https://platform.example.com/api/v1/admin/users", true, http.StatusNotFound, ""},
		{"https://other.pages.example.com/x.js", true, http.StatusNotFound, ""},
		{"https://app.pages.example.com/endpoints/x", true, http.StatusNotFound, ""},
		{"https://cdn.jsdelivr.net/npm/react@18.3.1/+esm", false, 0, ""},
		{"https://fonts.googleapis.com/css2?family=Archivo", false, 0, ""},
	} {
		u, err := url.Parse(tc.url)
		require.NoError(t, err)
		f, ok := p.Substitute(u, false, nil)
		require.Equal(t, tc.claim, ok, tc.url)
		if !ok {
			continue
		}
		status := f.Status
		if status == 0 {
			status = http.StatusOK
		}
		assert.Equal(t, tc.status, status, tc.url)
		if tc.body != "" {
			assert.Equal(t, tc.body, string(f.Body), tc.url)
		}
	}
	assert.Contains(t, g.asked, "s1:/data.json?v=2", "the query reaches the gateway")
	own, _ := url.Parse("http://t-x.render.invalid/app.js")
	_, ok := p.Substitute(own, true, nil)
	assert.False(t, ok, "the page's own origin is Files'")
}

// TestReleasePage_Refusals: no server, a missing release and a release with
// no page at its root refuse.
func TestReleasePage_Refusals(t *testing.T) {
	_, err := Release{}.Page(context.Background(), "s1", "dev", 1, nil)
	require.Error(t, err)
	_, err = Release{Store: releases{err: errors.New("gone")}, Server: newGateway()}.Page(context.Background(), "s1", "dev", 1, nil)
	require.Error(t, err)
	_, err = Release{Store: releases{siteErr: errors.New("gone")}, Server: newGateway()}.Page(context.Background(), "s1", "dev", 1, nil)
	require.Error(t, err)
	_, err = Release{Store: releases{routeErr: site.ErrNoDomain}, Server: newGateway()}.Page(context.Background(), "s1", "dev", 1, nil)
	require.ErrorIs(t, err, site.ErrNoDomain)

	noIndex := newGateway()
	delete(noIndex.paths, "/")
	_, err = Release{Store: releases{}, Server: noIndex}.Page(context.Background(), "s1", "dev", 1, nil)
	require.ErrorIs(t, err, ErrNoDocument)

	notHTML := newGateway()
	notHTML.paths["/"] = answer{status: http.StatusOK, ctype: "application/json", body: "{}"}
	_, err = Release{Store: releases{}, Server: notHTML}.Page(context.Background(), "s1", "dev", 1, nil)
	require.ErrorIs(t, err, ErrNoDocument)
}

// TestPage_NoPlatformRoutes: with no platform routes handed in, the
// platform's hostname is not found rather than fetched from outside.
func TestPage_NoPlatformRoutes(t *testing.T) {
	p, err := Release{Store: releases{}, Server: newGateway(), PlatformHost: "platform.example.com"}.Page(context.Background(), "s1", "dev", 1, nil)
	require.NoError(t, err)
	u, _ := url.Parse("https://platform.example.com/portal/vendor/lib.css")
	f, ok := p.Substitute(u, false, nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusNotFound, f.Status)
}

// TestPage_IsDrawnAsTheOwner (#2747): every answer is asked of the gateway
// with the person the site's owner address resolves to, read when the page is
// built, and with the environment's application, so its endpoints run where
// they run for a visitor. The release drawn is the one claimed.
func TestPage_IsDrawnAsTheOwner(t *testing.T) {
	g := newGateway()
	var resolved []string
	owner := func(_ context.Context, email string) *epform.Viewer {
		resolved = append(resolved, email)
		return &epform.Viewer{UserID: "sub-1", Email: email, Persona: "analyst"}
	}
	var asked []int
	p, err := Release{Store: releases{owner: "owner@example.com", asked: &asked}, Server: g, Owner: owner}.Page(context.Background(), "s1", "dev", 3, nil)
	require.NoError(t, err)
	_, _ = p.Files("/data.json", nil)
	assert.Equal(t, []string{"owner@example.com"}, resolved, "the owner is resolved once, for the draw")
	assert.Equal(t, []int{3}, asked, "the claimed release is read when the environment serves another")
	require.NotEmpty(t, g.owners)
	for i, o := range g.owners {
		require.NotNil(t, o)
		assert.Equal(t, "owner@example.com", o.Email)
		r := g.routes[i]
		assert.Equal(t, 3, r.Release.Number)
		assert.Equal(t, "shop", r.PartOf)
		assert.Equal(t, "dev", r.PartOfEnvironment)
		assert.Equal(t, "dev", r.Environment)
		assert.True(t, r.Private)
	}

	asked = nil
	_, err = Release{Store: releases{asked: &asked}, Server: newGateway(), Owner: owner}.Page(context.Background(), "s1", "dev", 5, nil)
	require.NoError(t, err)
	assert.Empty(t, asked, "the release the environment serves is not read twice")
}

// TestPage_AnOwnerWhoDoesNotResolveIsNobody: when the owner cannot be
// resolved, or no resolver is wired, every answer is asked for nobody.
func TestPage_AnOwnerWhoDoesNotResolveIsNobody(t *testing.T) {
	for name, owner := range map[string]Owner{
		"unresolved":  func(context.Context, string) *epform.Viewer { return nil },
		"no resolver": nil,
	} {
		t.Run(name, func(t *testing.T) {
			g := newGateway()
			_, err := Release{Store: releases{}, Server: g, Owner: owner}.Page(context.Background(), "s1", "dev", 3, nil)
			require.NoError(t, err)
			require.NotEmpty(t, g.owners)
			for _, o := range g.owners {
				assert.Nil(t, o)
			}
		})
	}
}

// TestPage_AFileLargerThanTheRendererTakesIsNotHeld: a file past
// headless.MaxFileBytes is answered 413, never buffered whole and cut, and a
// document past it is refused naming the bound (#2721).
func TestPage_AFileLargerThanTheRendererTakesIsNotHeld(t *testing.T) {
	big := strings.Repeat("x", headless.MaxFileBytes+1)
	g := newGateway()
	g.paths["/hero.png"] = answer{status: http.StatusOK, ctype: "image/png", body: big}
	g.paths["/fits.png"] = answer{status: http.StatusOK, ctype: "image/png", body: big[:headless.MaxFileBytes]}
	p := page(t, g)

	f, ok := p.Files("/hero.png", nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.Status)
	assert.Empty(t, f.Body)

	f, ok = p.Files("/fits.png", nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusOK, f.Status)
	assert.Len(t, f.Body, headless.MaxFileBytes)

	g.paths["/"] = answer{status: http.StatusOK, ctype: "text/html", body: big}
	_, err := Release{Store: releases{}, Server: g}.Page(context.Background(), "s1", "dev", 1, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "larger than the 16 MiB")
}

// TestCapture_IsThePageAsTheViewerSeesIt (#2949): the page at its address, its
// query with it, drawn for the viewer, and read to its foot when asked.
func TestCapture_IsThePageAsTheViewerSeesIt(t *testing.T) {
	g := newGateway()
	viewer := &epform.Viewer{Email: "pat@example.com"}
	route := &site.Route{SiteID: "s1"}
	rel := Release{Server: g, PlatformHost: "platform.example.com"}
	p := rel.Capture(context.Background(), route, viewer, View{Address: "/?q=1", Width: 390, Height: 844, Phone: true}, CaptureRoutes{Public: platformRoutes})
	assert.Equal(t, "/?q=1", p.Address)
	assert.True(t, p.Phone)
	assert.False(t, p.RequireSubresources, "what does not load is reported, not retried")
	f, ok := p.Files("/data.json?page=2", nil)
	require.True(t, ok)
	assert.Equal(t, `{"ok":true}`, string(f.Body))
	assert.Equal(t, []string{"s1:/data.json?page=2"}, g.asked)
	assert.Equal(t, []*epform.Viewer{viewer}, g.owners)
	_, ok = p.Files("%zz", nil)
	assert.False(t, ok)
	assert.NotContains(t, p.Ready, "lazy")
	whole := rel.Capture(context.Background(), route, nil, View{Address: "/", FullHeight: 5000}, CaptureRoutes{Public: platformRoutes})
	assert.Contains(t, whole.Ready, "lazy")
	assert.Equal(t, 5000, whole.FullHeight)
}

// TestCapture_SaysWhyAnEndpointFailed: the call an endpoint was refused is the
// failed request's reason, beside an answer that says what a visitor reads; a
// request that answered, and one that failed for anything else, give none
// (#3070).
func TestCapture_SaysWhyAnEndpointFailed(t *testing.T) {
	g := newGateway()
	g.paths["/endpoints/orders"] = answer{status: http.StatusInternalServerError, ctype: "application/json", body: "the endpoint failed", refused: "api_invoke_endpoint POST"}
	g.paths["/endpoints/caught"] = answer{status: http.StatusOK, ctype: "application/json", body: "{}", refused: "api_invoke_endpoint POST"}
	ctx := scriptsession.WithNoWrites(context.Background())
	p := (Release{Server: g}).Capture(ctx, &site.Route{SiteID: "s1"}, nil, View{Address: "/"}, CaptureRoutes{Public: platformRoutes})
	for path, reason := range map[string]string{
		"/endpoints/orders": "api_invoke_endpoint POST was refused: a page being captured writes nothing",
		"/endpoints/caught": "",
		"/endpoints/gone":   "",
	} {
		f, ok := p.Files(path, nil)
		require.True(t, ok)
		assert.Equal(t, reason, f.Reason, path)
		assert.NotContains(t, string(f.Body), "api_invoke_endpoint", path)
	}
}

func (g *gateway) CaptureWrite(w http.ResponseWriter, r *http.Request, route *site.Route, viewer *epform.Viewer) {
	body, _ := io.ReadAll(r.Body)
	g.asked = append(g.asked, "write:"+r.Method+":"+r.URL.RequestURI()+":"+string(body)+":"+r.Header.Get("Content-Type")+":"+r.Header.Get("Origin"))
	g.routes, g.owners = append(g.routes, route), append(g.owners, viewer)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{"saved":true}`))
}

// TestCapture_LoadsThePageAtItsEnvironmentsHost holds #3126: the page is
// loaded at the host of the environment's address, never the platform's, and
// one with no address at the renderer's own.
func TestCapture_LoadsThePageAtItsEnvironmentsHost(t *testing.T) {
	rel := Release{Server: newGateway(), PlatformHost: "platform.example.com"}
	route := &site.Route{SiteID: "s1"}
	at := func(origin string) string {
		return rel.Capture(context.Background(), route, nil, View{Address: "/", Origin: origin}, CaptureRoutes{}).Host
	}
	assert.Equal(t, "shop.example.com", at("https://shop.example.com"))
	assert.Equal(t, "shop--dev.pages.example.com:8443", at("http://shop--dev.pages.example.com:8443"))
	assert.Empty(t, at(""), "an environment with no address")
	assert.Empty(t, at("https://platform.example.com"), "never the platform's own")
}

// TestCapture_WritesRunAsTheViewerAndAreListed holds #3113: with Writes, a
// write to the environment's own endpoint runs through the gateway's
// CaptureWrite as the viewer, with its body, and is listed with its status,
// never its body; any other path, and a capture with nobody signed in, are
// declined.
func TestCapture_WritesRunAsTheViewerAndAreListed(t *testing.T) {
	g := newGateway()
	viewer := &epform.Viewer{UserID: "u1", Email: "pat@example.com"}
	route := &site.Route{SiteID: "s1"}
	writes := &Writes{Ctx: context.Background()}
	ctx := scriptsession.WithNoWrites(context.Background())
	p := (Release{Server: g}).Capture(ctx, route, viewer, View{Address: "/", Origin: "http://shop.example.com", Writes: writes}, CaptureRoutes{})
	require.NotNil(t, p.Write)

	u, _ := url.Parse("https://shop.example.com/endpoints/save-preferences/../save-preferences?x=1")
	f, ok := p.Write(http.MethodPost, u, true, http.Header{"Content-Type": {"application/json"}, "Cookie": {"no"}, "Origin": {"https://shop.example.com"}}, []byte(`{"theme":"dark"}`))
	require.True(t, ok)
	assert.Equal(t, http.StatusCreated, f.Status)
	assert.JSONEq(t, `{"saved":true}`, string(f.Body))
	assert.Equal(t, []string{"write:POST:/endpoints/save-preferences?x=1:{\"theme\":\"dark\"}:application/json:http://shop.example.com"}, g.asked)
	assert.Equal(t, []*epform.Viewer{viewer}, g.owners)
	assert.Equal(t, []Write{{Method: http.MethodPost, Endpoint: "/endpoints/save-preferences", Status: http.StatusCreated}}, writes.Made())

	u2, _ := url.Parse("https://shop.example.com/endpoints/notes/")
	_, ok = p.Write(http.MethodPut, u2, true, nil, nil)
	require.True(t, ok)
	assert.Equal(t, Write{Method: http.MethodPut, Endpoint: "/endpoints/notes/", Status: http.StatusCreated}, writes.Made()[1], "the root of an endpoint keeps its slash")
	for _, path := range []string{"/api/v1/anything", "/endpoints/_preview/x", "/environments/prod/endpoints/x", "/endpoints/../api/v1/x", "/endpoints/_preview"} {
		u, _ := url.Parse("https://shop.example.com" + path)
		_, ok := p.Write(http.MethodPost, u, true, nil, nil)
		assert.False(t, ok, path)
	}
	nobody := (Release{Server: g}).Capture(ctx, route, nil, View{Address: "/", Writes: writes}, CaptureRoutes{})
	_, ok = nobody.Write(http.MethodPost, u, true, nil, nil)
	assert.False(t, ok, "nobody signed in")
	assert.Len(t, writes.Made(), 2)

	none := (Release{Server: g}).Capture(ctx, route, viewer, View{Address: "/"}, CaptureRoutes{})
	assert.Nil(t, none.Write, "without Writes every write is refused")
}
