package pageframe

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const markup = `"><img src=x onerror=alert(1)>`

// TestCardIsText puts markup in every value a card can be given.
func TestCardIsText(t *testing.T) {
	t.Parallel()
	bad := []Action{{Label: markup, Post: "/p", Fields: []Field{{Name: "n", Value: markup}}}, {Label: markup, Href: "javascript:alert(1)"}}
	body := draw(t, Cards, Page{Body: Card{
		Warn: Say(markup), News: Say(Bold(markup)), Heading: markup, At: markup, Quote: markup,
		Lines: []Line{Say("a ", Link(markup, "javascript:alert(1)"))}, Facts: []Fact{{Name: markup, Value: markup, Note: markup}},
		Ways: []Way{{Heading: markup, Lines: []Line{Say(markup)}, Actions: bad}}, Actions: bad, Ask: true,
		CodeLead: markup, Code: markup, More: []Line{Say(markup)}, Refresh: &Refresh{Seconds: 60, URL: markup},
	}})
	assert.NotContains(t, body, "<img src=x")
	assert.NotContains(t, body, `href="javascript:`)
}

// TestCardAsksWithItsFirstButton: the message goes with the button that asks,
// and not with the one beside it.
func TestCardAsksWithItsFirstButton(t *testing.T) {
	t.Parallel()
	body := draw(t, Cards, Page{Body: Card{Heading: "h", Ask: true, Actions: []Action{{Label: "Ask for access", Post: "/ask", Primary: true}, {Label: "Use another account", Post: "/out"}}}})
	assert.Contains(t, body, `<form method="post" action="/ask" id="ask">`)
	assert.Contains(t, body, `<form method="post" action="/out">`)
	assert.Contains(t, body, `form="ask" name="message" rows="3" maxlength="1000"`)
	assert.Equal(t, 1, strings.Count(body, `class="btn primary"`))
}

func TestCardRefreshesWithoutAScript(t *testing.T) {
	t.Parallel()
	assert.Contains(t, draw(t, Cards, Page{Body: Card{Refresh: &Refresh{Seconds: 60}}}), `<meta http-equiv="refresh" content="60">`)
	assert.Contains(t, draw(t, Cards, Page{Body: Card{Refresh: &Refresh{URL: "/portal/"}}}), `<meta http-equiv="refresh" content="0;url=/portal/">`)
	assert.NotContains(t, draw(t, Cards, Page{Body: Card{}}), "http-equiv")
}

// TestShow: every page keeps itself out of a cache, a frame and a referrer,
// and its policy admits the one style it has and no script.
func TestShow(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Show(w, http.StatusGone, Deployment{Brand: Brand{Name: "Harbor"}, Images: []string{"https://cdn.example.com"}}, Card{Heading: "Ended"})
	assert.Equal(t, http.StatusGone, w.Code)
	assert.Contains(t, w.Body.String(), "<title>Ended - Harbor</title>")
	h := w.Header()
	assert.Equal(t, "no-store", h.Get("Cache-Control"))
	assert.Equal(t, "DENY", h.Get("X-Frame-Options"))
	assert.Equal(t, "nosniff", h.Get("X-Content-Type-Options"))
	assert.Equal(t, "same-origin", h.Get("Referrer-Policy"))

	style := regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindStringSubmatch(w.Body.String())
	require.NotNil(t, style)
	csp := h.Get("Content-Security-Policy")
	assert.Equal(t, "default-src 'none'; style-src "+styleSource(style[1])+"; img-src data: https://cdn.example.com; form-action 'self'; base-uri 'none'; frame-ancestors 'none'", csp)
	assert.NotContains(t, csp, "unsafe")
}

// TestShowAdmitsAStyledLogo: a drawn logo with a style of its own still shows.
func TestShowAdmitsAStyledLogo(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Show(w, http.StatusOK, Deployment{Brand: Brand{Logo: Markup(`<svg><path style="fill:red"/></svg>`)}}, Card{Heading: "h"})
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "style-src 'unsafe-inline'")
	assert.NotContains(t, w.Header().Get("Content-Security-Policy"), "script")
}

func TestServeNamesWhereFormsMayLead(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Cards.Serve(w, http.StatusOK, Deployment{}, Page{Title: "t", Body: Card{}}, "https://app.example.com")
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "form-action 'self' https://app.example.com;")
	assert.Contains(t, w.Body.String(), "<title>t - MCP Data Platform</title>")
}

// TestWantsPage: a window gets a page; a program, a picture and a frame do not.
func TestWantsPage(t *testing.T) {
	t.Parallel()
	const browser = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	for _, c := range []struct {
		accept, dest string
		want         bool
	}{
		{browser, "", true},
		{browser, "document", true},
		{browser, "iframe", false},
		{browser, "empty", false},
		{"*/*", "", false},
		{"application/json", "", false},
		{"", "", false},
		{"image/avif,image/webp,*/*;q=0.8", "image", false},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		r.Header.Set("Accept", c.accept)
		if c.dest != "" {
			r.Header.Set("Sec-Fetch-Dest", c.dest)
		}
		assert.Equal(t, c.want, WantsPage(r), "%s %s", c.accept, c.dest)
	}
}

func TestDeploymentWords(t *testing.T) {
	t.Parallel()
	d := Deployment{Brand: Brand{Name: "Harbor", Help: "help@example.com", RunBy: "Northwind", TermsURL: "/t"}}
	assert.Equal(t, Say("Write to ", Bold("help@example.com"), " and say so."), d.HelpLine("and say so.", "Ask."))
	assert.Equal(t, Say("Ask."), Deployment{}.HelpLine("and say so.", "Ask."))
	assert.Equal(t, DefaultName, Deployment{}.Name())
	assert.Equal(t, Brand{Name: "Store orders", Help: "help@example.com"}, d.ForApplication("Store orders").Brand)
}

// TestLongNameIsFolded: a very long name does not push the page down, and all
// of it can be read.
func TestLongNameIsFolded(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("Orders ", 15)
	body := draw(t, Cards, Page{Brand: Brand{Name: long, URL: "https://h.example.com"}, Body: Card{}})
	assert.Contains(t, body, "<details class=\"brand-name\"><summary><b>"+strings.TrimSpace(long[:60])+"…</b>")
	assert.Contains(t, body, "<p>"+long+"</p>")
	assert.NotContains(t, body, `<a class="brand"`)
	assert.Empty(t, Brand{Name: strings.Repeat("é", 70)}.ShortName())
}

func TestAppLinkRunsNothingInThePage(t *testing.T) {
	if got := AppLink("com.example.app://callback?code=1"); got != "com.example.app://callback?code=1" {
		t.Errorf("AppLink = %q", got)
	}
	for _, never := range []string{"javascript:alert(1)", "JavaScript:alert(1)", "data:text/html,x", "vbscript:x", "file:///etc/passwd", "/here", "::"} {
		if got := AppLink(never); got != "" {
			t.Errorf("AppLink(%q) = %q", never, got)
		}
	}
}
