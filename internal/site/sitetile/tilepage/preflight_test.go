package tilepage

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
)

const (
	newsOrigin = "https://news--dev.pages.example.com"
	platformAt = "https://platform.example.com"
)

// endpointMux answers as the platform's endpoints do: join lists newsOrigin,
// closed lists another, and nothing else is there. It keeps each request.
type endpointMux struct{ reqs []*http.Request }

func (m *endpointMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.reqs = append(m.reqs, r)
	origin, known := map[string]string{"/endpoints/join": newsOrigin, "/endpoints/closed": "https://other.example.com"}[r.URL.Path]
	switch {
	case !known:
		w.WriteHeader(http.StatusNotFound)
	case r.Header.Get("Origin") != origin:
		w.WriteHeader(http.StatusForbidden)
	default:
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.WriteHeader(http.StatusNoContent)
	}
}

// asking is a page of a static site captured at newsOrigin.
func asking(m *endpointMux) headless.Page {
	ctx := scriptsession.WithNoWrites(context.WithValue(context.Background(), capturerKey{}, "admin@example.com"))
	viewer := &epform.Viewer{UserID: "u1", Email: "admin@example.com", Admin: true}
	return (Release{Server: newGateway(), PlatformHost: "platform.example.com"}).Capture(ctx, &site.Route{SiteID: "s1"}, viewer,
		View{Address: "/", Origin: newsOrigin}, CaptureRoutes{Routes: m, Public: platformRoutes, Host: "platform.example.com"})
}

func parsed(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

// TestPreflight_IsAnsweredWithWritesRefused: what the browser asks first is
// answered as the endpoint answers it, as nobody and with writes refused.
func TestPreflight_IsAnsweredWithWritesRefused(t *testing.T) {
	m := &endpointMux{}
	p := asking(m)
	ask := http.Header{"Origin": {newsOrigin}, "Access-Control-Request-Method": {"POST"}, "Access-Control-Request-Headers": {"content-type"}, "Cookie": {"s"}}
	f, ok := p.Preflight(parsed(t, platformAt+"/endpoints/join?a=1&"+epform.ViewerParam+"=s"), ask)
	require.True(t, ok)
	assert.Equal(t, http.StatusNoContent, f.Status)
	assert.Equal(t, newsOrigin, f.Header["Access-Control-Allow-Origin"])
	assert.Equal(t, "Content-Type", f.Header["Access-Control-Allow-Headers"])
	assert.Empty(t, f.Reason)
	r := m.reqs[0]
	assert.Equal(t, "/endpoints/join?a=1", r.URL.RequestURI())
	assert.True(t, scriptsession.NoWrites(r.Context()))
	assert.Nil(t, r.Context().Value(capturerKey{}), "nothing of the person capturing reaches the endpoint")
	assert.Equal(t, http.Header{"Origin": {newsOrigin}, "Access-Control-Request-Method": {"POST"}, "Access-Control-Request-Headers": {"content-type"}}, r.Header)

	f, ok = p.Preflight(parsed(t, platformAt+"/endpoints/closed"), ask)
	require.True(t, ok)
	assert.Contains(t, f.Reason, "does not answer requests from "+newsOrigin)
	f, ok = p.Preflight(parsed(t, platformAt+"/endpoints/missing"), ask)
	require.True(t, ok)
	assert.Equal(t, http.StatusNotFound, f.Status)
	assert.Empty(t, f.Reason)
}

// TestPreflight_ReachesNothingElse: only /endpoints/<name> as it is sent, and
// only for the page's own requests.
func TestPreflight_ReachesNothingElse(t *testing.T) {
	m := &endpointMux{}
	p := asking(m)
	own := http.Header{"Origin": {newsOrigin}, "Access-Control-Request-Method": {"POST"}}
	for _, target := range []string{
		"/api/v1/portal/assets", "/portal/auth/login", "/endpoints", "/endpoints/", "/endpoints/_preview", "/endpoints/_preview/x", "/endpoints/_other",
		"/environments/prod/endpoints/join", "/endpoints/../api/v1/portal/assets", "/endpoints/join/../../api/v1/x", "/endpoints//join", "/endpoints/join//",
		"/endpoints/%2e%2e/api/v1/x", "/endpoints/join%2f..%2f..%2fapi", "/endpoints/join%2Fa", "/endpoints/join%5c..", "/endpoints/./join", "/forms/join", "/botcheck/challenge",
	} {
		_, ok := p.Preflight(parsed(t, platformAt+target), own)
		assert.False(t, ok, target)
	}
	join := parsed(t, platformAt+"/endpoints/join")
	for _, origin := range []string{"null", "https://frame.example.net", platformAt, ""} {
		_, ok := p.Preflight(join, http.Header{"Origin": {origin}})
		assert.False(t, ok, "origin %q", origin)
	}
	_, ok := p.Preflight(parsed(t, "https://shop.example.net/endpoints/join"), own)
	assert.False(t, ok, "another host")
	_, ok = (CaptureRoutes{}).Preflight(t.Context(), join, own, newsOrigin)
	assert.False(t, ok, "no routes")
	_, ok = (CaptureRoutes{Routes: m}).Preflight(t.Context(), join, own, "")
	assert.False(t, ok, "an environment with no address")
	assert.Empty(t, m.reqs, "none reached the routes")
}

// TestCapture_ABotChecksChallengeIsNotLoaded: a captured page writes nothing,
// so its form has no challenge to answer.
func TestCapture_ABotChecksChallengeIsNotLoaded(t *testing.T) {
	m := &endpointMux{}
	f, ok := asking(m).Substitute(parsed(t, platformAt+"/botcheck/challenge?endpoint=join"), false, http.Header{"Origin": {newsOrigin}})
	require.True(t, ok)
	assert.Equal(t, DeclinedReason, f.Reason)
	assert.Empty(t, m.reqs)
}
