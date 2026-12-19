package tilepage

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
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

const (
	newsOrigin = "https://news--dev.pages.example.com"
	platformAt = "https://platform.example.com"
)

// endpointMux answers as the platform's endpoints do: join lists newsOrigin,
// closed lists another, open stores whatever arrives and lists no one, hop
// redirects, huge answers more than is read, and nothing else is there.
type endpointMux struct {
	calls  []string
	stored []string
	reqs   []*http.Request
}

func (m *endpointMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.calls = append(m.calls, r.Method+" "+r.URL.RequestURI())
	m.reqs = append(m.reqs, r)
	name, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/endpoints/"), "/")
	listed := map[string]string{"join": newsOrigin, "hop": newsOrigin, "huge": newsOrigin, "closed": "https://other.example.com"}
	origin, known := listed[name]
	if !known {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Header.Get("Origin") == origin {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	} else if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	body, _ := io.ReadAll(r.Body)
	m.stored = append(m.stored, string(body))
	w.Header().Set("Set-Cookie", "a=b")
	switch name {
	case "hop":
		w.Header().Set("Location", "/endpoints/join/")
		w.WriteHeader(http.StatusSeeOther)
	case "huge":
		_, _ = w.Write(make([]byte, maxWriteAnswer+1))
	default:
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

// submitting is a page of a static site captured at newsOrigin, with its
// writes run or refused.
func submitting(m *endpointMux, writes *Writes) headless.Page {
	ctx := scriptsession.WithNoWrites(context.WithValue(context.Background(), capturerKey{}, "admin@example.com"))
	viewer := &epform.Viewer{UserID: "u1", Email: "admin@example.com", Admin: true}
	return (Release{Server: newGateway(), PlatformHost: "platform.example.com"}).Capture(ctx, &site.Route{SiteID: "s1"}, viewer,
		View{Address: "/", Origin: newsOrigin, Writes: writes}, CaptureRoutes{Routes: m, Public: platformRoutes, Host: "platform.example.com"})
}

func parsed(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

// TestSubmit_IsAVisitorsWrite holds #3186: a write to an endpoint at the
// platform's address is sent as nobody from the environment's address, is
// answered to the page, and is listed without its body.
func TestSubmit_IsAVisitorsWrite(t *testing.T) {
	m := &endpointMux{}
	writes := &Writes{Ctx: context.WithValue(context.Background(), capturerKey{}, "admin@example.com")}
	p := submitting(m, writes)
	const secret = "person-3186@example.com"
	header := http.Header{
		"Origin": {newsOrigin}, "Content-Type": {"application/json"}, "X-Bot-Check": {"answer"}, "Cookie": {"mcp_session=s"},
		"Authorization": {"Bearer s"}, "X-Api-Key": {"s"}, epform.ViewerHeader: {"s"}, "Referer": {newsOrigin + "/"},
	}
	target := platformAt + "/endpoints/join/?a=1&" + epform.ViewerParam + "=s&" + epform.EndpointViewerParam + "=s"
	f, ok := p.Write(http.MethodPost, parsed(t, target), false, header, []byte(`{"email":"`+secret+`"}`))
	require.True(t, ok)
	assert.Equal(t, http.StatusCreated, f.Status)
	assert.Equal(t, newsOrigin, f.Header["Access-Control-Allow-Origin"])
	assert.NotContains(t, f.Header, "Set-Cookie")
	assert.Equal(t, []string{`{"email":"` + secret + `"}`}, m.stored)

	r := m.reqs[len(m.reqs)-1]
	assert.Equal(t, "/endpoints/join/?a=1", r.URL.RequestURI())
	assert.Equal(t, http.Header{"Origin": {newsOrigin}, "Content-Type": {"application/json"}, "X-Bot-Check": {"answer"}}, r.Header)
	assert.Nil(t, r.Context().Value(capturerKey{}), "nothing of the person capturing reaches the endpoint")
	assert.False(t, scriptsession.NoWrites(r.Context()), "the endpoint may store what it is sent")
	_, bounded := r.Context().Deadline()
	assert.True(t, bounded)

	assert.Equal(t, []Write{{Method: http.MethodPost, Endpoint: "/endpoints/join/", Status: http.StatusCreated}}, writes.Made())
	listed := fmt.Sprint(writes.Made(), f.Reason)
	for _, form := range []string{secret, base64.StdEncoding.EncodeToString([]byte(secret)), hex.EncodeToString([]byte(secret)), url.QueryEscape(secret)} {
		assert.NotContains(t, listed, form)
	}
}

// TestSubmit_AllowedOriginsDecide: an endpoint that does not list the
// environment's address is sent no write, although a browser sends a plain
// form's without asking; the answer says why, and nothing is listed. A
// missing endpoint is answered not found, and stores nothing either.
func TestSubmit_AllowedOriginsDecide(t *testing.T) {
	m := &endpointMux{}
	writes := &Writes{Ctx: context.Background()}
	p := submitting(m, writes)
	f, ok := p.Write(http.MethodPost, parsed(t, platformAt+"/endpoints/closed"), false, http.Header{"Origin": {newsOrigin}, "Content-Type": {"text/plain"}}, []byte("{}"))
	require.True(t, ok)
	assert.Equal(t, http.StatusForbidden, f.Status)
	assert.Equal(t, "this endpoint does not answer requests from "+newsOrigin, f.Reason)
	f, ok = p.Write(http.MethodPost, parsed(t, platformAt+"/endpoints/missing"), false, http.Header{"Origin": {newsOrigin}}, nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusNotFound, f.Status)
	assert.Empty(t, f.Reason)
	assert.Empty(t, m.stored)
	assert.Empty(t, writes.Made())
}

// TestSubmit_ReachesNothingElse: only /endpoints/<name> as it is sent, only
// for the page's own requests, and only with writes run.
func TestSubmit_ReachesNothingElse(t *testing.T) {
	m := &endpointMux{}
	writes := &Writes{Ctx: context.Background()}
	p := submitting(m, writes)
	own := http.Header{"Origin": {newsOrigin}, "Access-Control-Request-Method": {"POST"}}
	for _, target := range []string{
		"/api/v1/portal/assets", "/portal/auth/login", "/endpoints", "/endpoints/", "/endpoints/_preview", "/endpoints/_preview/x", "/endpoints/_other",
		"/environments/prod/endpoints/join", "/endpoints/../api/v1/portal/assets", "/endpoints/join/../../api/v1/x", "/endpoints//join", "/endpoints/join//",
		"/endpoints/%2e%2e/api/v1/x", "/endpoints/join%2f..%2f..%2fapi", "/endpoints/join%2Fa", "/endpoints/join%5c..", "/endpoints/./join", "/forms/join", "/botcheck/challenge",
	} {
		_, ok := p.Write(http.MethodPost, parsed(t, platformAt+target), false, own, nil)
		assert.False(t, ok, target)
		_, ok = p.Preflight(parsed(t, platformAt+target), own)
		assert.False(t, ok, target)
	}
	join := parsed(t, platformAt+"/endpoints/join")
	for _, origin := range []string{"null", "https://frame.example.net", platformAt, ""} {
		_, ok := p.Write(http.MethodPost, join, false, http.Header{"Origin": {origin}}, nil)
		assert.False(t, ok, "origin %q", origin)
		_, ok = p.Preflight(join, http.Header{"Origin": {origin}})
		assert.False(t, ok, "origin %q", origin)
	}
	_, ok := p.Write(http.MethodOptions, join, false, own, nil)
	assert.False(t, ok, "an OPTIONS the page's script sends")
	elsewhere := parsed(t, "https://shop.example.net/endpoints/join")
	_, ok = p.Write(http.MethodPost, elsewhere, false, own, nil)
	assert.False(t, ok, "another host")
	_, ok = p.Preflight(elsewhere, own)
	assert.False(t, ok, "another host")
	assert.Empty(t, m.calls, "none reached the routes")
	assert.Empty(t, writes.Made())

	assert.Nil(t, submitting(m, nil).Write, "without allow_writes every write is refused")
	_, _, ok = (CaptureRoutes{}).Submit(t.Context(), Submission{Method: http.MethodPost, URL: join, Header: own}, newsOrigin)
	assert.False(t, ok, "no routes")
	_, _, ok = (CaptureRoutes{Routes: m}).Submit(t.Context(), Submission{Method: http.MethodPost, URL: join, Header: own}, "")
	assert.False(t, ok, "an environment with no address")
}

// TestPreflight_IsAnsweredWithWritesRefusedToo: what the browser asks first
// is answered as the endpoint answers it, runs with writes refused, and is
// never listed as a write.
func TestPreflight_IsAnsweredWithWritesRefusedToo(t *testing.T) {
	m := &endpointMux{}
	writes := &Writes{Ctx: context.Background()}
	ask := http.Header{"Origin": {newsOrigin}, "Access-Control-Request-Method": {"POST"}, "Access-Control-Request-Headers": {"content-type"}, "Cookie": {"s"}}
	for _, p := range []headless.Page{submitting(m, nil), submitting(m, writes)} {
		f, ok := p.Preflight(parsed(t, platformAt+"/endpoints/join"), ask)
		require.True(t, ok)
		assert.Equal(t, http.StatusNoContent, f.Status)
		assert.Equal(t, newsOrigin, f.Header["Access-Control-Allow-Origin"])
		assert.Equal(t, "Content-Type", f.Header["Access-Control-Allow-Headers"])
		assert.Empty(t, f.Reason)
		r := m.reqs[len(m.reqs)-1]
		assert.True(t, scriptsession.NoWrites(r.Context()))
		assert.Empty(t, r.Header.Get("Cookie"))
		assert.Equal(t, "content-type", r.Header.Get("Access-Control-Request-Headers"))

		f, ok = p.Preflight(parsed(t, platformAt+"/endpoints/closed"), ask)
		require.True(t, ok)
		assert.Contains(t, f.Reason, "does not answer requests from "+newsOrigin)
	}
	assert.Empty(t, writes.Made())
	assert.Empty(t, m.stored)
}

// TestSubmit_ARedirectIsThePagesToFollow: the endpoint's redirect is handed
// to the page and not followed here; an answer past the bound is 413.
func TestSubmit_ARedirectIsThePagesToFollow(t *testing.T) {
	m := &endpointMux{}
	writes := &Writes{Ctx: context.Background()}
	p := submitting(m, writes)
	own := http.Header{"Origin": {newsOrigin}}
	f, ok := p.Write(http.MethodPost, parsed(t, platformAt+"/endpoints/hop"), false, own, nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusSeeOther, f.Status)
	assert.Equal(t, "/endpoints/join/", f.Header["Location"])
	assert.Equal(t, []string{"OPTIONS /endpoints/hop", "POST /endpoints/hop"}, m.calls)
	f, ok = p.Write(http.MethodPost, parsed(t, platformAt+"/endpoints/huge"), false, own, nil)
	require.True(t, ok)
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.Status)
	assert.Equal(t, http.StatusRequestEntityTooLarge, writes.Made()[1].Status)
}

// TestCapture_AChallengeIsReadOnlyWhereWritesRun: a form with a bot check
// reads its challenge as a visitor's does, with writes run and not without.
func TestCapture_AChallengeIsReadOnlyWhereWritesRun(t *testing.T) {
	m := &platformMux{}
	at := func(w *Writes) headless.File {
		p := (Release{Server: newGateway(), PlatformHost: "platform.example.com"}).Capture(t.Context(), &site.Route{SiteID: "s1"}, nil,
			View{Address: "/", Origin: newsOrigin, Writes: w}, captureRoutes(m))
		f, ok := p.Substitute(parsed(t, platformAt+"/botcheck/challenge?endpoint=join"), false, http.Header{"Origin": {newsOrigin}, "Cookie": {"s"}})
		require.True(t, ok)
		return f
	}
	assert.Equal(t, DeclinedReason, at(nil).Reason)
	assert.Empty(t, m.seen)
	assert.Equal(t, http.StatusOK, at(&Writes{Ctx: t.Context()}).Status)
	assert.Equal(t, "/botcheck/challenge?endpoint=join", m.last().URL.RequestURI())
	assert.Equal(t, http.Header{"Origin": {newsOrigin}}, m.last().Header)
	assert.True(t, scriptsession.NoWrites(m.last().Context()))
}
