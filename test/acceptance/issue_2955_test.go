//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2955: pages rendered from a content folder, with no release.
//
// Wire forms: manage_site update takes media as a list of objects whose content
// is a boolean, and the portal route PATCH /api/v1/portal/sites/{site} takes the
// same list in a JSON body; set_environment takes media as a list of objects
// with prefix, scope, scope_id and folder. A record is a JSON, YAML or Markdown
// file uploaded to POST /api/v1/resources, replaced by manage_resource
// replace_content with content as a string, and deleted with force as a boolean.

const post2955 = "---\nfor_each: posts\npermalink: /posts/{{ item.slug }}/\n---\n" +
	`<html><head><title>{{ item.title }}</title><meta property="og:title" content="{{ item.title }}"></head>` +
	`<body><h1>{{ item.title }}</h1>{{ item.body }}{{ item.content }}<a href="{{ item.link }}">more</a><script>var t="{{ item.title }}";</script></body></html>`

func files2955() []map[string]any {
	return []map[string]any{
		{"path": "_layouts/plain.html", "content": "{{ content }}"},
		{"path": "index.html", "content": "---\n---\n<h1>v1</h1>{% for p in site.data.posts %}<li>{{ p.title }}</li>{% endfor %}"},
		{"path": "post.html", "content": post2955},
		{"path": "about.html", "content": "<h1>about</h1>"},
		{"path": "sitemap.xml", "content": "---\n---\n<urlset>{% for p in site.data.posts %}<loc>/posts/{{ p.slug }}/</loc>{% endfor %}</urlset>"},
	}
}

// contentSite2955 is a site whose posts come from a folder, dev and stage each
// at a public domain.
func contentSite2955(t *testing.T, posts map[string]string) (*site2604, library2591, map[string]string) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc2955-")
	lib := newLibrary2591(t, keyOwner2604)
	ids := map[string]string{}
	for name, body := range posts {
		ids[name] = lib.post(t, name, body)
	}
	mount := lib.mount("/content/")
	mount["content"] = true
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{mount}})
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files2955()})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	s.promote(t, "dev", "stage")
	s.publicDomain(t, "stage")
	return s, lib, ids
}

func (l library2591) post(t *testing.T, name, body string) string {
	t.Helper()
	kind := map[string]string{"json": "application/json", "md": "text/markdown", "yaml": "application/yaml"}[name[strings.LastIndex(name, ".")+1:]]
	return l.upload(t, keyOwner2604, "posts", name, kind, []byte(body))
}

func edit2955(t *testing.T, id, body string) {
	t.Helper()
	connectAs(t, keyOwner2604).call("manage_resource", map[string]any{"action": "replace_content", "reference": "mcp:resource:" + id, "content": body, "content_type": "application/json"})
}

// shows2955 waits for a page of stage to hold want.
func shows2955(t *testing.T, s *site2604, path, want string) pageResponse {
	t.Helper()
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := getMedia2591(t, s, path, nil)
		return r, r.status == http.StatusOK && strings.Contains(r.body, want)
	})
	if r.status != http.StatusOK || !strings.Contains(r.body, want) {
		t.Fatalf("%s answers %d without %q: %s", path, r.status, want, r.body)
	}
	return r
}

func gone2955(t *testing.T, s *site2604, path string) {
	t.Helper()
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := getMedia2591(t, s, path, nil)
		return r, r.status == http.StatusNotFound
	})
	if r.status != http.StatusNotFound {
		t.Errorf("%s answers %d, not 404", path, r.status)
	}
}

func status2955(t *testing.T, s *site2604, env string) (release float64, content map[string]any) {
	t.Helper()
	got := connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "get", "site": s.name})
	if inner, ok := got["site"].(map[string]any); ok {
		got = inner
	}
	for _, e := range asList2955(got["environments"]) {
		if e["name"] == env {
			release, _ = e["release"].(float64)
			content, _ = e["content"].(map[string]any)
		}
	}
	return release, content
}

func asList2955(v any) []map[string]any {
	out := []map[string]any{}
	items, _ := v.([]any)
	for _, i := range items {
		if m, ok := i.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// A new file is a live page with its title in the HTML, and the listing and the
// sitemap hold it, with no release; an edit shows, a delete answers 404, and a
// rollback keeps what was published since.
func TestIssue2955_AFileIsAPageWithNoRelease(t *testing.T) {
	s, lib, _ := contentSite2955(t, map[string]string{"first.json": `{"title":"First"}`})
	page := shows2955(t, s, "/posts/first/", "<title>First</title>")
	if !strings.Contains(page.body, `<meta property="og:title" content="First">`) || page.header.Get("ETag") == "" {
		t.Errorf("the page as served: %v %s", page.header, page.body)
	}
	before, _ := status2955(t, s, "stage")

	id := lib.post(t, "launch.json", `{"title":"Launch day"}`)
	lib.post(t, "note.md", "---\ntitle: A note\n---\n**strong**\n")
	lib.post(t, "plain.yaml", "title: From YAML\n")
	shows2955(t, s, "/posts/launch/", "<title>Launch day</title>")
	shows2955(t, s, "/posts/note/", "<strong>strong</strong>")
	shows2955(t, s, "/posts/plain/", "From YAML")
	shows2955(t, s, "/", "<li>Launch day</li>")
	shows2955(t, s, "/sitemap.xml", "<loc>/posts/launch/</loc>")
	if r := getMedia2591(t, s, "/content/posts/launch.json", nil); r.status != http.StatusNotFound {
		t.Errorf("the record itself is served: %d", r.status)
	}

	edit2955(t, id, `{"title":"Launch delayed"}`)
	shows2955(t, s, "/posts/launch/", "Launch delayed")
	shows2955(t, s, "/", "Launch delayed")
	if after, _ := status2955(t, s, "stage"); after != before {
		t.Errorf("content moved stage from release %v to %v", before, after)
	}

	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "v2", "files": []map[string]any{
		{"path": "index.html", "content": "---\n---\n<h1>v2</h1>{% for p in site.data.posts %}<li>{{ p.title }}</li>{% endfor %}"},
	}})
	s.promote(t, "dev", "stage")
	shows2955(t, s, "/", "<h1>v2</h1>")
	lib.post(t, "later.json", `{"title":"Later"}`)
	shows2955(t, s, "/posts/later/", "Later")
	c.call("manage_site", map[string]any{"command": "rollback", "site": s.name, "environment": "stage", "release": 1})
	shows2955(t, s, "/", "<h1>v1</h1>")
	shows2955(t, s, "/", "<li>Later</li>")

	c.call("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + id, "force": true})
	gone2955(t, s, "/posts/launch/")
	// Polled: the request may reach the replica that did not answer the last.
	pollUntil2518(t, func() (pageResponse, bool) {
		r := getMedia2591(t, s, "/", nil)
		return r, r.status == http.StatusOK && !strings.Contains(r.body, "Launch")
	})
}

// A site that moves a collection from _data to a content folder serves the same
// pages from the same templates.
func TestIssue2955_MovingACollectionChangesNoPage(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2955m-")
	c := connectAs(t, keyOwner2604)
	const body = `{"title":"Tom & \"Jerry\" <b>bold</b> it's","body":"<p class=\"lead\">Hello</p>","link":"https://example.com/?a=1&b=2"}`
	files := files2955()
	files[2]["content"] = strings.Replace(post2955, `<script>var t="{{ item.title }}";</script>`, "", 1)
	files = append(files, map[string]any{"path": "_data/posts/a.json", "content": `{"title":"Plain title","body":"<p class=\"lead\">Hello</p>","link":"https://example.com/a"}`})
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	s.promote(t, "dev", "stage")
	s.publicDomain(t, "stage")
	before := shows2955(t, s, "/posts/a/", "Plain title")

	lib := newLibrary2591(t, keyOwner2604)
	lib.post(t, "a.json", `{"title":"Plain title","body":"<p class=\"lead\">Hello</p>","link":"https://example.com/a"}`)
	mount := lib.mount("/content/")
	mount["content"] = true
	s.rest(t, keyOwner2604, http.MethodPatch, "", map[string]any{"media": []map[string]any{mount}})
	res, text, err := c.callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "both", "files": []map[string]any{{"path": "about.html", "content": "x"}}})
	if err != nil || !res.IsError || !strings.Contains(text, "in the release and in a content folder") {
		t.Errorf("a collection in both places: %v %s", err, text)
	}
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "v2", "files": []map[string]any{{"path": "about.html", "content": "moved"}, {"path": "_data/posts/a.json", "delete": true}}})
	s.promote(t, "dev", "stage")
	shows2955(t, s, "/about.html", "moved")
	if after := shows2955(t, s, "/posts/a/", "Plain title"); after.body != before.body {
		t.Errorf("the page changed:\n%s\n%s", before.body, after.body)
	}
	lib.post(t, "b.json", body)
	shows2955(t, s, "/posts/b/", `<a href="https://example.com/?a=1&amp;b=2">`)
}

// One release serves each environment's own posts. Promoting it leaves prod's
// content alone, and is refused when it does not render with it.
func TestIssue2955_OneReleaseAndEachEnvironmentsContent(t *testing.T) {
	s, _, _ := contentSite2955(t, map[string]string{"draft.json": `{"title":"Draft","n":1}`})
	live := newLibrary2591(t, keyOwner2604)
	live.post(t, "live.json", `{"title":"Live","n":1}`)
	live.post(t, "zero.json", `{"title":"Zero","n":0}`)
	own := live.mount("/content/")
	s.setEnv(t, keyOwner2604, "stage", map[string]any{"media": []map[string]any{own}})
	shows2955(t, s, "/posts/live/", "Live")
	gone2955(t, s, "/posts/draft/")
	if _, content := status2955(t, s, "dev"); content["records"] != float64(1) {
		t.Errorf("dev's own content: %v", content)
	}

	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "v2", "files": []map[string]any{
		{"path": "post.html", "content": strings.Replace(post2955, "<h1>", "<h1>{{ 10 | divided_by: item.n }} ", 1)},
	}})
	status, got := s.rest(t, keyOwner2604, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "stage", "reason": "acceptance"})
	if status < http.StatusBadRequest || !strings.Contains(fmt.Sprint(got), "posts/zero.json") {
		t.Errorf("a promote that does not render with stage's content: %d %v", status, got)
	}
	if release, _ := status2955(t, s, "stage"); release != 1 {
		t.Errorf("stage moved to %v", release)
	}
	shows2955(t, s, "/posts/live/", "<h1>Live</h1>")
}

// A record that does not render leaves the last good page up, and manage_site
// get and the portal name it.
func TestIssue2955_ABadRecordBreaksNothing(t *testing.T) {
	s, lib, ids := contentSite2955(t, map[string]string{"a.json": `{"title":"Good"}`})
	shows2955(t, s, "/posts/a/", "Good")
	edit2955(t, ids["a.json"], "{\n  \"title\": oops\n}")
	lib.post(t, "b.json", `{"title":"Beside it"}`)
	shows2955(t, s, "/posts/b/", "Beside it")
	if r := getMedia2591(t, s, "/posts/a/", nil); !strings.Contains(r.body, "Good") {
		t.Errorf("the last good page is gone: %d %s", r.status, r.body)
	}
	_, content := status2955(t, s, "stage")
	failures := asList2955(content["failures"])
	if len(failures) != 1 || failures[0]["record"] != "posts/a.json" || failures[0]["line"] != float64(2) {
		t.Errorf("manage_site get: %v", content)
	}
	if _, portal := s.rest(t, keyOwner2604, http.MethodGet, "", nil); !strings.Contains(fmt.Sprint(portal), "posts/a.json") {
		t.Errorf("the portal does not name it: %v", portal)
	}
	edit2955(t, ids["a.json"], `{"title":"Fixed"}`)
	shows2955(t, s, "/posts/a/", "Fixed")
}

// A person who can write the folder cannot run code on the site, or take an
// address that is already in use.
func TestIssue2955_ContentIsNeverCode(t *testing.T) {
	s, lib, _ := contentSite2955(t, map[string]string{"ok.json": `{"title":"OK"}`})
	lib.post(t, "xss.json", `{"title":"</title><script>alert(1)</script>\";alert(2);//","link":"javascript:alert(3)","body":"<p onclick=alert(4)>kept</p><script>alert(5)</script><img src=x onerror=alert(6)>"}`)
	lib.post(t, "md.md", "---\ntitle: MD\n---\n<script>alert(7)</script>\n\n[x](javascript:alert(8))\n")
	r := shows2955(t, s, "/posts/xss/", "<p>kept</p>")
	if strings.Count(r.body, "<script") != 1 || strings.Contains(r.body, "onclick") || strings.Contains(r.body, "onerror") || strings.Contains(r.body, "javascript:") || strings.Contains(r.body, `";alert`) {
		t.Errorf("a record's code is on the page: %s", r.body)
	}
	if r := shows2955(t, s, "/posts/md/", "MD"); strings.Contains(r.body, "alert(7)") || strings.Contains(r.body, "javascript:") {
		t.Errorf("Markdown's code is on the page: %s", r.body)
	}

	taken := newSite2604(t, keyOwner2604, "acc2955a-")
	mine := newLibrary2591(t, keyOwner2604)
	for name, slug := range map[string]string{"a": "/about/", "b": "/mine/", "c": "/x.js", "d": "/content/x/", "e": "/_viewer/"} {
		mine.post(t, name+".json", `{"title":"Post `+name+`","slug":"`+slug+`"}`)
	}
	files := files2955()
	files[2]["content"] = strings.Replace(post2955, "/posts/{{ item.slug }}/", "'{{ item.slug }}'", 1)
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "publish", "site": taken.name, "note": "v1", "files": append(files[3:], files[0])})
	res, text, err := c.callRaw("manage_site", map[string]any{"command": "publish", "site": taken.name, "base": 1, "note": "v2", "files": files[1:3]})
	if err != nil || !res.IsError {
		t.Errorf("for_each over a collection the site does not have: %v %s", err, text)
	}
	mount := mine.mount("/content/")
	mount["content"] = true
	c.call("manage_site", map[string]any{"command": "publish", "site": taken.name, "base": 1, "note": "v2", "files": files[1:2]})
	c.call("manage_site", map[string]any{"command": "update", "site": taken.name, "media": []map[string]any{mount}})
	res, text, err = c.callRaw("manage_site", map[string]any{"command": "publish", "site": taken.name, "base": 2, "note": "v3", "files": files[2:3]})
	if err != nil || !res.IsError || !strings.Contains(text, "posts/a.json") || !strings.Contains(text, "already in use") {
		t.Errorf("a record at an address in use: %v %s", err, text)
	}
	taken.setEnv(t, keyOwner2604, "stage", map[string]any{})
	taken.promote(t, "dev", "stage")
	host := taken.publicDomain(t, "stage")
	if r := onHost(t, host, http.MethodGet, "/about.html", nil, ""); !strings.Contains(r.body, "<h1>about</h1>") {
		t.Errorf("the release's page was replaced: %d %s", r.status, r.body)
	}
}
