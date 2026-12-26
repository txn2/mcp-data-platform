package sitecards

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

func pages(t *testing.T) *Pages {
	t.Helper()
	zone, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	return &Pages{From: pageframe.Deployment{Brand: pageframe.Brand{Name: "Harbor Data", Help: "help@example.com"}, Zone: zone}, PortalURL: "https://data.example.com/"}
}

func bare(t *testing.T, method, target string) *http.Request {
	t.Helper()
	return httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
}

func ask(method, target string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), method, target, http.NoBody)
	r.Header.Set("Accept", "text/html")
	return r
}

func drawn(p *Pages, c pageframe.Card) string {
	w := httptest.NewRecorder()
	p.Show(w, http.StatusOK, c)
	return w.Body.String()
}

func TestClosed_SaysWhenInTheDeploymentsZone(t *testing.T) {
	p := pages(t)
	now := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		back time.Time
		want string
	}{
		"today":           {now.Add(3 * time.Hour), "<b>Expected back today at 5:00 PM,</b> Chicago time (11:00 PM UTC)."},
		"another UTC day": {now.Add(5 * time.Hour), "<b>Expected back today at 7:00 PM,</b> Chicago time (1:00 AM UTC on December 23)."},
		"it has passed":   {now.Add(-time.Hour), "The site was expected back today at 1:00 PM, Chicago time. The work is taking longer than planned."},
	} {
		t.Run(name, func(t *testing.T) {
			body := drawn(p, p.Closed(ask(http.MethodGet, "http://news.example/a?b=1"), Offline{Site: "Store <news>", Message: "New hours.\nCall us.", BackAt: &tc.back, Now: now}))
			assert.Contains(t, body, tc.want)
			assert.Contains(t, body, "Store &lt;news&gt; is temporarily offline")
			assert.Contains(t, body, "New hours.\nCall us.")
			assert.Contains(t, body, `<meta http-equiv="refresh" content="60">`)
			assert.Contains(t, body, `href="/a?b=1"`)
			assert.NotContains(t, body, "Please try again later.")
		})
	}
	body := drawn(p, p.Closed(ask(http.MethodPost, "http://news.example/a"), Offline{Site: "News", Now: now}))
	assert.Contains(t, body, "Please try again later.")
	assert.NotContains(t, body, `http-equiv="refresh"`, "what was sent is not sent again")
}

func TestPages_EscapeEveryValue(t *testing.T) {
	const bad = `"><script>alert(1)</script>`
	p := pages(t)
	who := Visitor{Host: bad, Email: bad, Target: "/" + bad, SignInPath: "/_signin", AskPath: "/_ask", MayAsk: true, Problem: bad}
	for name, c := range map[string]pageframe.Card{
		"not saved": p.NotSaved(bad, SignIn("/_signin", bad, "")), "no access": p.NoAccess(who), "asked": p.Asked(who),
		"waiting": p.Waiting(who, time.Now(), time.Now()), "often": p.AskedTooOften(who), "unconfirmed": p.Unconfirmed(who),
		"out": p.SignedOut(bad, "javascript:alert(1)"), "nothing": p.Nothing(bad), "no page": p.NoPage(bad),
		"closed": p.Closed(ask(http.MethodGet, "http://x.example/"), Offline{Site: bad, Message: bad}), "once more": p.OnceMore(bad, "/"+bad),
		"no sign-in": p.NoSignIn(bad), "ask out": p.AskSignOut(bad, "/_signout"), "takes nothing": p.TakesNothing(bad),
	} {
		body := drawn(p, c)
		assert.NotContains(t, body, "<script", name)
		assert.NotContains(t, body, `"">`, name)
		assert.NotContains(t, body, `href="javascript:`, name)
		assert.Equal(t, 1, strings.Count(body, "<h1"), name)
	}
}

func TestFault_HasANumberThatTheReaderCanName(t *testing.T) {
	p := pages(t)
	plain := func(w http.ResponseWriter) func() {
		return func() { http.Error(w, "unreadable", http.StatusServiceUnavailable) }
	}
	w := httptest.NewRecorder()
	p.Fault(w, ask(http.MethodGet, "http://news.example/a"), Failure{http.StatusServiceUnavailable, "reading", errors.New("s3://bucket/key")}, plain(w))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Regexp(t, `<b class="mono">[0-9A-F]{4}-[0-9A-F]{4}</b>`, w.Body.String())
	assert.NotContains(t, w.Body.String(), "bucket")

	w = httptest.NewRecorder()
	p.Fault(w, bare(t, http.MethodGet, "http://news.example/a"), Failure{http.StatusServiceUnavailable, "reading", errors.New("x")}, plain(w))
	assert.Equal(t, "unreadable\n", w.Body.String())
}

func TestBack_StaysOnTheSite(t *testing.T) {
	assert.Equal(t, "/evil.example/x?a=1", Back(bare(t, http.MethodGet, "http://x.example//evil.example/x?a=1")))
	assert.Equal(t, "/", Back(bare(t, http.MethodPost, "http://x.example/form")))
}

func TestSigningOut_GoesOnByItself(t *testing.T) {
	w := httptest.NewRecorder()
	pages(t).SigningOut(w, "news.example", "https://data.example.com/sites/signout?host=news.example")
	assert.Equal(t, "1; url=https://data.example.com/sites/signout?host=news.example", w.Header().Get("Refresh"))
	assert.Contains(t, w.Body.String(), "You are now being signed out of Harbor Data.")
}
