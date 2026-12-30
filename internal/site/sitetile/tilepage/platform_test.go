package tilepage

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// platformMux stands in for the platform's routes: it notes each request and
// what its context carried, and answers as the route at its path would.
type platformMux struct {
	mu   sync.Mutex
	seen []*http.Request
}

type capturerKey struct{}

func (m *platformMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.seen = append(m.seen, r)
	m.mu.Unlock()
	switch r.URL.Path {
	case "/endpoints/writes":
		if scriptsession.NoWrites(r.Context()) {
			scriptsession.NoteRefusal(r.Context(), "api_invoke_endpoint POST")
		}
		w.WriteHeader(http.StatusInternalServerError)
	case "/endpoints/cors":
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		_, _ = w.Write([]byte(`{"ok":true}`))
	case "/endpoints/huge":
		_, _ = w.Write(make([]byte, headless.MaxFileBytes+1))
	default:
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<form><label>Email</label></form>"))
	}
}

func (m *platformMux) last() *http.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seen[len(m.seen)-1]
}

func captureRoutes(m *platformMux) CaptureRoutes {
	return CaptureRoutes{Routes: m, Public: platformRoutes, Host: "platform.example.com"}
}

// TestCaptureRoutes_ReachOnlyFormsAndEndpointReads holds #3074: a capture's
// page reaches a form's page and its script, the bot check's script and an
// endpoint read at the platform's address, in any environment; every other
// path there, a preview and one that cleans to another included, is answered
// 404 with the reason, and never reaches the routes.
func TestCaptureRoutes_ReachOnlyFormsAndEndpointReads(t *testing.T) {
	m := &platformMux{}
	c := captureRoutes(m)
	for _, target := range []string{"/forms/signup?form_embed=x", "/forms/_/form.js", "/botcheck/solver.js", "/endpoints/orders?id=1", "/environments/dev/endpoints/orders"} {
		f := c.Serve(context.Background(), target, nil)
		assert.Equal(t, http.StatusOK, f.Status, target)
		assert.Empty(t, f.Reason, target)
		assert.True(t, c.Reaches(strings.Split(target, "?")[0]), target)
	}
	for _, target := range []string{
		"/api/v1/portal/assets", "/api/v1/admin/users", "/portal/auth/login", "/oauth/token", "/forms/_preview/abc", "/endpoints/_preview/x",
		"/environments/dev/other", "/environments/x", "/endpoints/../api/v1/portal/assets", "/endpoints/x/%2e%2e/%2e%2e/api/v1/admin", "/botcheck/challenge", "%zz",
	} {
		before := len(m.seen)
		f := c.Serve(context.Background(), target, nil)
		assert.Equal(t, http.StatusNotFound, f.Status, target)
		assert.Equal(t, DeclinedReason, f.Reason, target)
		assert.Len(t, m.seen, before, "%s never reached the routes", target)
	}
	assert.Equal(t, "<lib.css>", string(c.Serve(context.Background(), "/portal/vendor/lib.css", nil).Body), "the public routes as before")
	assert.Equal(t, DeclinedReason, (CaptureRoutes{}).Serve(context.Background(), "/forms/x", nil).Reason, "no routes, nothing reached")
	assert.False(t, (CaptureRoutes{}).Reaches("/forms/x"))
	for raw, want := range map[string]bool{"https://PLATFORM.example.com:443/x": true, "https://other.example.com/x": false} {
		u, _ := url.Parse(raw)
		assert.Equal(t, want, c.Owns(u), raw)
		assert.False(t, (CaptureRoutes{}).Owns(u), "no host, nothing owned")
	}
}

// TestCaptureRoutes_CallAsNobodyWithWritesRefused holds #3074's threat
// model: the route runs with writes refused, none of the capture's context
// (whose identity it is), no cookie, credential or viewer token, and a
// refused call is named.
func TestCaptureRoutes_CallAsNobodyWithWritesRefused(t *testing.T) {
	m := &platformMux{}
	c := captureRoutes(m)
	ctx := context.WithValue(context.Background(), capturerKey{}, "pat@example.com")
	header := http.Header{
		"Cookie": {"mcp_session=s3cr3t"}, "Authorization": {"Bearer s3cr3t"}, "X-Api-Key": {"s3cr3t"},
		epform.ViewerHeader: {"s3cr3t"}, "Accept-Language": {"fr"}, "Origin": {"https://news.pages.example"},
	}
	f := c.Serve(ctx, "/endpoints/writes?a=1&"+epform.ViewerParam+"=s3cr3t&"+epform.EndpointViewerParam+"=s3cr3t", header)
	assert.Equal(t, http.StatusInternalServerError, f.Status)
	assert.Equal(t, "api_invoke_endpoint POST was refused: a page being captured writes nothing", f.Reason)
	r := m.last()
	assert.True(t, scriptsession.NoWrites(r.Context()))
	assert.Nil(t, r.Context().Value(capturerKey{}), "none of the capture's context reaches the route")
	assert.Equal(t, http.Header{"Accept-Language": {"fr"}, "Origin": {"https://news.pages.example"}}, r.Header)
	assert.Equal(t, "a=1", r.URL.RawQuery)
	assert.Equal(t, http.MethodGet, r.Method)

	big := c.Serve(ctx, "/endpoints/huge", nil)
	assert.Equal(t, http.StatusRequestEntityTooLarge, big.Status)

	c.Serve(ctx, "/forms/x", nil)
	_, bounded := m.last().Context().Deadline()
	assert.True(t, bounded, "a call is bounded")
}

// TestCaptureRoutes_ServeAsThePagesAddress: the page's own requests carry
// the address it is captured as for their origin, and an answer allowing that
// origin allows the page.
func TestCaptureRoutes_ServeAsThePagesAddress(t *testing.T) {
	m := &platformMux{}
	c := captureRoutes(m)
	page := "https://t-abc.render.invalid"
	f := c.ServeAs(context.Background(), "/endpoints/cors", http.Header{"Origin": {page}}, "https://news.pages.example")
	assert.Equal(t, "https://news.pages.example", m.last().Header.Get("Origin"))
	assert.Equal(t, page, f.Header["Access-Control-Allow-Origin"])

	f = c.ServeAs(context.Background(), "/endpoints/cors", http.Header{"Origin": {"https://frame.example.com"}}, "https://news.pages.example")
	assert.Equal(t, "https://frame.example.com", m.last().Header.Get("Origin"), "another origin keeps its own")
	assert.Equal(t, "https://frame.example.com", f.Header["Access-Control-Allow-Origin"])

	assert.Empty(t, f.Reason)

	f = c.ServeAs(context.Background(), "/endpoints/cors", http.Header{"Origin": {page}}, "")
	assert.Equal(t, page, m.last().Header.Get("Origin"), "no address, no change")
	assert.Empty(t, f.Reason)
	assert.Equal(t, http.Header{}, AsPage(nil, "null"))
}

// TestCapture_ReachesThePlatformsFormsAndSaysWhyNotTheRest: a captured site
// page's request to the platform's address is answered by the capture's
// routes as from the environment's address, and a tile's is answered the same
// (#3706); what neither reaches says so.
func TestCapture_ReachesThePlatformsFormsAndSaysWhyNotTheRest(t *testing.T) {
	m := &platformMux{}
	rel := Release{Server: newGateway(), PlatformHost: "platform.example.com"}
	p := rel.Capture(context.Background(), &site.Route{SiteID: "s1"}, nil, View{Address: "/", Origin: "https://news.pages.example"}, captureRoutes(m))
	form, _ := url.Parse("https://platform.example.com/endpoints/cors?x=1")
	f, ok := p.Substitute(form, false, http.Header{"Origin": {"https://t-1.render.invalid"}})
	require.True(t, ok)
	assert.Equal(t, "https://t-1.render.invalid", f.Header["Access-Control-Allow-Origin"])
	assert.Equal(t, "https://news.pages.example", m.last().Header.Get("Origin"))
	admin, _ := url.Parse("https://platform.example.com/api/v1/admin/users")
	f, ok = p.Substitute(admin, false, nil)
	require.True(t, ok)
	assert.Equal(t, DeclinedReason, f.Reason)

	tile, err := Release{Store: releases{}, Server: newGateway(), PlatformHost: "platform.example.com", Routes: captureRoutes(m)}.Page(context.Background(), "s1", "dev", 3, platformRoutes)
	require.NoError(t, err)
	before := len(m.seen)
	f, ok = tile.Substitute(form, false, nil)
	require.True(t, ok)
	assert.Less(t, f.Status, http.StatusBadRequest)
	assert.Len(t, m.seen, before+1, "a form's page and an endpoint read, as a capture's")
	f, ok = tile.Substitute(admin, false, nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusNotFound, f.Status)
	assert.Equal(t, DeclinedReason, f.Reason)
}

func TestBackToPage_LeavesOtherAnswers(t *testing.T) {
	f := headless.File{Header: map[string]string{"Access-Control-Allow-Origin": "*"}}
	assert.Equal(t, f, BackToPage(f, "https://a.example", "https://t.render.invalid"))
	assert.Equal(t, f, BackToPage(f, "", "x"))
}

// TestAsPage_TheEnvironmentsOwnHost holds #3126: a page loaded at its
// environment's host over https sends that origin, which is put back to the
// environment's own (an http one in a dev deployment); another host keeps its
// own, and the renderer's own host is still the environment's.
func TestAsPage_TheEnvironmentsOwnHost(t *testing.T) {
	origin := "http://shop--dev.pages.example:8080"
	sent := func(o string) string { return AsPage(http.Header{"Origin": {o}}, origin).Get("Origin") }
	assert.Equal(t, origin, sent("https://shop--dev.pages.example:8080"))
	assert.Equal(t, origin, sent("https://t-1.render.invalid"))
	assert.Equal(t, "https://other.example", sent("https://other.example"))
	assert.Equal(t, "null", sent("null"))
	assert.Equal(t, "https://shop--dev.pages.example", AsPage(http.Header{"Origin": {"https://shop--dev.pages.example"}}, "").Get("Origin"))
}

func TestPageHost(t *testing.T) {
	assert.Equal(t, "shop.example.com:8443", pageHost("http://shop.example.com:8443", "platform.example.com"))
	assert.Empty(t, pageHost("https://PLATFORM.example.com", "platform.example.com"))
	assert.Empty(t, pageHost("", "platform.example.com"))
	assert.Empty(t, pageHost("%zz", "platform.example.com"))
}

// An endpoint's answer the browser keeps from the page says why, as a refused
// write does; nothing else a page loads is called refused (#3186).
func TestCaptureRoutes_AReadFromAnUnlistedAddressIsNamed(t *testing.T) {
	const origin = "https://news.pages.example"
	answers := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/endpoints/any":
			w.Header().Set("Access-Control-Allow-Origin", "*")
		case "/endpoints/gone":
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte("{}"))
	})
	c := CaptureRoutes{Routes: answers, Host: "platform.example.com"}
	own, refused := http.Header{"Origin": {"https://t-abc.render.invalid"}}, "this endpoint does not answer requests from "+origin
	for _, tc := range []struct {
		target, want string
		header       http.Header
	}{
		{"/endpoints/orders?id=1", refused, own},
		{"/environments/dev/endpoints/orders", refused, own},
		{"/endpoints/any", "", own},
		{"/endpoints/gone", "", own},
		{"/endpoints/orders", "", nil}, // an image or a link asks with no origin, and is given it
		{"/endpoints/orders", "", http.Header{"Origin": {"https://frame.example.com"}}},
		{"/forms/signup?next=/endpoints/orders", "", own},
	} {
		f := c.ServeAs(t.Context(), tc.target, tc.header, origin)
		assert.Equal(t, tc.want, f.Reason, "%s %v", tc.target, tc.header)
	}
}
