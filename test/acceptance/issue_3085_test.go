//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3085: a built-in guide to the details a public site ships
// with. The criteria find it by a person's words, fetch it by slug, find it in
// the platform's index and the portal's Knowledge list, follow it from the
// three site guides and the manage_site description, and publish every file
// the page shows on a scratch site, reading the rendered answers on a public
// domain for the tags the page says they hold.
//
// Wire forms: search takes intent as a string and sources as a list of
// strings; fetch takes reference as a string; manage_site takes its arguments
// as JSON strings, media and files as lists of objects with content as a
// boolean; manage_resource takes content as a string of JSON. The portal list
// takes q as a query parameter. Each is sent in the one form its schema admits.

const (
	slug3085  = "platform-site-launch-checklist"
	title3085 = "Before a site goes public"
	guide3085 = "../../internal/platform/knowledgebuiltin/pages/site-launch-checklist.md"
	// origin3085 is the public address the page's templates name.
	origin3085 = "https://www.example.com"
)

// block3085 is the block of the page marked "```<lang> <name>".
func block3085(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(guide3085)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?ms)^```[a-z]+ " + regexp.QuoteMeta(name) + "\n(.*?)^```$").FindSubmatch(raw)
	if m == nil {
		t.Fatalf("the page has no block for %s", name)
	}
	return string(m[1])
}

// TestIssue3085_SearchFindsTheChecklist: each of the ticket's words finds the
// page among the knowledge results, and fetch by its slug returns it.
func TestIssue3085_SearchFindsTheChecklist(t *testing.T) {
	c := connect(t)
	for _, intent := range []string{"favicon", "open graph", "structured data", "accessibility", "cookie consent"} {
		found := false
		deadline := time.Now().Add(2 * time.Minute)
		for !found && time.Now().Before(deadline) {
			got := c.call("search", map[string]any{"intent": intent, "sources": []string{"knowledge_pages"}, "purpose": "Acceptance #3085: finding what a site needs before it goes public."})
			found = strings.Contains(asJSON(got), title3085)
			if !found {
				time.Sleep(3 * time.Second)
			}
		}
		if !found {
			t.Errorf("search %q does not find %q among the knowledge results", intent, title3085)
		}
	}
	page := asJSON(fetch2917(t, c, "mcp:knowledge_page:"+slug3085))
	for _, want := range []string{title3085, "favicon", "og:image", "JSON-LD", "WCAG 2.2 AA", "consent", "sitemap.xml"} {
		if !strings.Contains(page, want) {
			t.Errorf("fetch of %s does not hold %q", slug3085, want)
		}
	}
}

// TestIssue3085_IndexAndKnowledgeListIt: the platform's index lists the page
// with its one-line summary, and the portal's Knowledge list shows it among
// the platform pages.
func TestIssue3085_IndexAndKnowledgeListIt(t *testing.T) {
	c := connect(t)
	index := asJSON(fetch2917(t, c, "mcp:knowledge_page:platform-index"))
	if !strings.Contains(index, "mcp:knowledge_page:"+slug3085+": Before a site goes public, the launch checklist") {
		t.Errorf("the index does not list %s with its summary", slug3085)
	}
	status, body := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages?q="+url.QueryEscape(title3085), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the Knowledge list: %d %v", status, body)
	}
	pages, _ := body["pages"].([]any)
	listed := false
	for _, p := range pages {
		m, _ := p.(map[string]any)
		if m["slug"] == slug3085 && m["builtin"] == true && m["title"] == title3085 {
			listed = true
		}
	}
	if !listed {
		t.Errorf("the portal's Knowledge list does not show %s as a platform page: %v", slug3085, body)
	}
}

// TestIssue3085_GuidesAndToolLeadToIt: the three site guides each hold a
// reference to the page that fetch follows, and manage_site's description, as
// the client lists it, names it.
func TestIssue3085_GuidesAndToolLeadToIt(t *testing.T) {
	c := connect(t)
	for _, guide := range []string{"platform-building-a-website", "platform-fast-sites", "platform-building-a-cms"} {
		if !strings.Contains(asJSON(fetch2917(t, c, "mcp:knowledge_page:"+guide)), "mcp:knowledge_page:"+slug3085) {
			t.Errorf("%s does not refer to %s", guide, slug3085)
		}
	}
	if !strings.Contains(asJSON(fetch2917(t, c, "mcp:knowledge_page:"+slug3085)), title3085) {
		t.Errorf("fetch does not follow the reference to %s", slug3085)
	}
	named := false
	for _, tool := range c.tools() {
		if tool.Name == "manage_site" {
			named = strings.Contains(tool.Description, slug3085)
		}
	}
	if !named {
		t.Errorf("manage_site's description does not name %s", slug3085)
	}
}

// site3085 is the page's release, published, promoted and served at a public
// domain.
type site3085 struct {
	name, host, devHost string
}

// newSite3085 publishes every file the page shows, with one content record,
// and serves prod at a public domain.
func newSite3085(t *testing.T) site3085 {
	t.Helper()
	admin := connectFor(t, 5*time.Minute)
	stamp := unique1579()
	s := site3085{name: "acc3085-" + stamp, host: "www.acc3085-" + stamp + ".example.test"}
	folder := "sites/l" + stamp
	admin.call("manage_resource", map[string]any{
		"action": "create", "if_exists": "replace", "scope": "global", "path": folder + "/pages", "filename": "about.json",
		"display_name": "about.json", "description": "Acceptance 3085", "content_type": "application/json", "index": "none",
		"content": `{"title":"About","summary":"Who we \"are\".","body":"<p>A family practice.</p>"}`,
	})
	admin.call("manage_site", map[string]any{"command": "create", "name": s.name, "description": "Acceptance 3085"})
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_site", map[string]any{"command": "delete", "site": s.name}) })
	admin.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{
		{"prefix": "/content/", "scope": "global", "folder": folder, "content": true},
	}})
	files := []map[string]any{
		{"path": "icon.svg", "content": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#0b5d7a"/></svg>`},
		{"path": "site.css", "content": "body{font:1rem/1.5 system-ui,sans-serif}"},
		{"path": "reset/token.html", "content": "<!doctype html><title>Reset</title><p>Reset</p>"},
	}
	for _, name := range []string{"_layouts/base.html", "index.html", "page.html", "privacy/index.html", "404.html", "sitemap.xml", "robots.txt", "site.webmanifest", "consent.js", "_headers", "_redirects"} {
		files = append(files, map[string]any{"path": name, "content": block3085(t, name)})
	}
	published := admin.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "the launch checklist's files", "files": files})
	if w, _ := published["warnings"].([]any); len(w) > 0 {
		t.Errorf("the page's files publish with warnings: %v", w)
	}
	agentsMayPromote2643(t, s.name, "prod")
	admin.call("manage_site", map[string]any{"command": "promote", "site": s.name, "to": "prod"})
	addPublic2938(t, admin, map[string]any{"hostname": s.host, "site": s.name, "environment": "prod"})
	got := admin.call("manage_site", map[string]any{"command": "get", "site": s.name})
	addresses, _ := got["pages_addresses"].(map[string]any)
	s.devHost = strings.Split(strings.TrimPrefix(fmt.Sprint(addresses["dev"]), "http://"), ":")[0]
	return s
}

// get is one answer of the public domain, polled until it holds want.
func (s site3085) get(t *testing.T, path string, status int, want string) pageResponse {
	t.Helper()
	return pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, s.host, http.MethodGet, path, nil, "")
		return r, r.status == status && strings.Contains(r.body, want)
	})
}

// TestIssue3085_EveryExamplePublishesAndRenders: the page's layout, pages,
// sitemap, robots file, manifest, consent script, headers and redirects
// publish together, and the rendered answers hold the tags the page says
// they will, each naming the public domain.
func TestIssue3085_EveryExamplePublishesAndRenders(t *testing.T) {
	s := newSite3085(t)

	home := s.get(t, "/", http.StatusOK, "<h1>Harbor Dental</h1>")
	for _, want := range []string{
		`<title>Home | Harbor Dental</title>`,
		`<meta name="description" content="Family dentistry by the harbor, open six days a week.">`,
		`<link rel="canonical" href="` + origin3085 + `/">`,
		`<meta property="og:url" content="` + origin3085 + `/">`,
		`<meta property="og:image" content="` + origin3085 + `/share.png">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<meta name="theme-color" content="#0b5d7a">`,
		`<link rel="icon" href="/icon.svg" type="image/svg+xml">`,
		`<link rel="manifest" href="/site.webmanifest">`,
		`<script src="/consent.js" defer></script>`,
		`<a href="/privacy/">Privacy</a>`,
	} {
		if !strings.Contains(home.body, want) {
			t.Errorf("the home page does not hold %s", want)
		}
	}
	ld := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindStringSubmatch(home.body)
	var data map[string]any
	if ld == nil || json.Unmarshal([]byte(ld[1]), &data) != nil || data["@type"] != "Dentist" {
		t.Errorf("the home page's structured data is not valid JSON-LD: %v", ld)
	}
	if csp := home.header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' https://analytics.example.net") {
		t.Errorf("the home page's policy is %q, not the _headers file's", csp)
	}
	if robots := home.header.Get("X-Robots-Tag"); robots != "" {
		t.Errorf("the public domain answers X-Robots-Tag %q", robots)
	}

	// A record from the content folder: its title, description and canonical,
	// with a quote in its summary escaped for the attribute.
	about := s.get(t, "/about/", http.StatusOK, "<h1>About</h1>")
	for _, want := range []string{`<title>About | Harbor Dental</title>`, `<link rel="canonical" href="` + origin3085 + `/about/">`, `<meta property="og:title" content="About">`} {
		if !strings.Contains(about.body, want) {
			t.Errorf("/about/ does not hold %s", want)
		}
	}
	if strings.Contains(about.body, `content="Who we "are"."`) {
		t.Errorf("a record's quote reached an attribute unescaped")
	}

	s.get(t, "/sitemap.xml", http.StatusOK, "<loc>"+origin3085+"/about/</loc>")
	s.get(t, "/robots.txt", http.StatusOK, "Sitemap: "+origin3085+"/sitemap.xml")
	s.get(t, "/privacy/", http.StatusOK, "<h1>Privacy</h1>")
	s.get(t, "/consent.js", http.StatusOK, `localStorage.getItem(KEY)`)
	manifest := s.get(t, "/site.webmanifest", http.StatusOK, "Harbor Dental")
	var m map[string]any
	if err := json.Unmarshal([]byte(manifest.body), &m); err != nil || m["theme_color"] != "#0b5d7a" {
		t.Errorf("the manifest is not the page's JSON: %v %s", err, manifest.body)
	}
	if missing := s.get(t, "/no-such-page/", http.StatusNotFound, "We can't find that page"); !strings.Contains(missing.body, `<meta name="robots" content="noindex">`) {
		t.Errorf("the not-found page does not ask search to leave it out")
	}

	moved := onHost(t, s.host, http.MethodGet, "/about-us", nil, "")
	if moved.status != http.StatusMovedPermanently || moved.header.Get("Location") != "/about/" {
		t.Errorf("/about-us answers %d to %q, want 301 to /about/", moved.status, moved.header.Get("Location"))
	}
	reset := s.get(t, "/reset/token.html", http.StatusOK, "Reset")
	if got := reset.header.Values("Referrer-Policy"); len(got) != 1 || got[0] != "no-referrer" {
		t.Errorf("/reset/ answers Referrer-Policy %v, want exactly no-referrer", got)
	}
}

// TestIssue3085_TheDevAddressIsNotIndexed: what the page says about the pages
// domain holds: the dev address asks for a sign-in and answers noindex, so
// previews and crawlers only see the public domain.
func TestIssue3085_TheDevAddressIsNotIndexed(t *testing.T) {
	s := newSite3085(t)
	r := onHost(t, s.devHost, http.MethodGet, "/", nil, "")
	if r.header.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("the dev address answers X-Robots-Tag %q, want noindex", r.header.Get("X-Robots-Tag"))
	}
	if r.status == http.StatusOK && strings.Contains(r.body, "<h1>Harbor Dental</h1>") {
		t.Errorf("the dev address served the page with no sign-in")
	}
}
