//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3150: manage_site check_paths, and the portal's Check
// addresses, answer what a request for each of a list of paths gets from an
// environment, decided by the routing it serves, with no body returned.
//
// Wire forms: manage_site check_paths takes site and environment as strings,
// paths as a list of strings, and paths_ref as a string naming a text
// resource; the portal route POST
// /api/v1/portal/sites/{site}/environments/{name}/check-paths takes paths as
// a list of strings in a JSON body. A path list is a text/plain file uploaded
// to POST /api/v1/resources. Each is sent in the one form its schema admits.

const redirects3150 = "/old/pricing.html /pricing/ 301\n/docs/v1/* /docs/:splat 302\n"

func files3150() []map[string]any {
	return []map[string]any{
		// A _layouts folder makes the release render, as a content page needs.
		{"path": "_layouts/plain.html", "content": "{{ content }}"},
		{"path": "index.html", "content": "<h1>home</h1>"},
		{"path": "about/index.html", "content": "<h1>about</h1>"},
		{"path": "pricing/index.html", "content": "<h1>pricing</h1>"},
		{"path": "logo.svg", "content": `<svg xmlns="http://www.w3.org/2000/svg"/>`},
		{"path": "404.html", "content": "<h1>We can't find that page</h1>"},
		{"path": "_redirects", "content": redirects3150},
		{"path": "post.html", "content": "---\nfor_each: posts\npermalink: /posts/{{ item.slug }}/\n---\n<h1>{{ item.title }}</h1>"},
	}
}

// site3150 is a site with a release, a _redirects file, a not-found page and
// a page from a content folder, stage at a public domain.
func site3150(t *testing.T) (*site2604, library2591) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3150-")
	lib := newLibrary2591(t, keyOwner2604)
	lib.post(t, "hello.json", `{"slug":"hello","title":"Hello"}`)
	mount := lib.mount("/content/")
	mount["content"] = true
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{mount}})
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files3150()})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	s.promote(t, "dev", "stage")
	s.publicDomain(t, "stage")
	return s, lib
}

// answers3150 is a check's answers by path: the paths that are not pages,
// and "page" for the rest of those given.
func answers3150(check map[string]any, paths []string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, p := range paths {
		out[p] = map[string]any{"result": "page"}
	}
	for _, a := range asList2955(check["not_pages"]) {
		out[fmt.Sprint(a["path"])] = a
	}
	return out
}

// checked3150 polls check_paths on stage until the content page answers as a
// page: the content render runs in the background.
func checked3150(t *testing.T, c *client, s *site2604, paths []string) map[string]any {
	t.Helper()
	var got map[string]any
	pollUntil2518(t, func() (pageResponse, bool) {
		got = c.call("manage_site", map[string]any{"command": "check_paths", "site": s.name, "environment": "stage", "paths": paths})
		return pageResponse{}, answers3150(got, paths)["/posts/hello/"]["result"] == "page"
	})
	return got
}

// TestIssue3150_EachPathAnswersWhatStageServes: /, /about/, a _redirects
// path with its status and target, a missing path and a content page answer
// as stage serves them, the same as a request to its public domain; no body
// comes back.
func TestIssue3150_EachPathAnswersWhatStageServes(t *testing.T) {
	s, _ := site3150(t)
	c := connectAs(t, keyOwner2604)
	paths := []string{"/", "/about/", "/old/pricing.html", "/docs/v1/intro", "/missing/", "/logo.svg", "/posts/hello/", "https://www.example.com/about/"}
	got := checked3150(t, c, s, paths)
	if fmt.Sprint(got["checked"]) != fmt.Sprint(len(paths)) {
		t.Errorf("checked is %v, not %d", got["checked"], len(paths))
	}
	a := answers3150(got, paths)
	want := map[string]struct {
		result string
		status int
		target string
	}{
		"/":                              {"page", http.StatusOK, ""},
		"/about/":                        {"page", http.StatusOK, ""},
		"/posts/hello/":                  {"page", http.StatusOK, ""},
		"https://www.example.com/about/": {"page", http.StatusOK, ""},
		"/old/pricing.html":              {"redirect", http.StatusMovedPermanently, "/pricing/"},
		"/docs/v1/intro":                 {"redirect", http.StatusFound, "/docs/intro"},
		"/missing/":                      {"not_found", http.StatusNotFound, ""},
		"/logo.svg":                      {"file", http.StatusOK, ""},
	}
	for p, w := range want {
		if a[p]["result"] != w.result {
			t.Errorf("%s answers %v, not %s", p, a[p], w.result)
		}
		if w.target != "" && a[p]["target"] != w.target {
			t.Errorf("%s redirects to %v, not %s", p, a[p]["target"], w.target)
		}
		if w.result != "page" && fmt.Sprint(a[p]["status"]) != fmt.Sprint(w.status) {
			t.Errorf("%s answers status %v, not %d", p, a[p]["status"], w.status)
		}
		if strings.HasPrefix(p, "https://") {
			continue
		}
		served := getMedia2591(t, s, p, nil)
		if served.status != w.status {
			t.Errorf("%s: the check says %d, the public domain answers %d", p, w.status, served.status)
		}
		if w.target != "" && served.header.Get("Location") != w.target {
			t.Errorf("%s: the check says %s, the public domain redirects to %q", p, w.target, served.header.Get("Location"))
		}
	}
	body := asJSON(got)
	for _, leaked := range []string{"<h1>", "We can't find that page"} {
		if strings.Contains(body, leaked) {
			t.Errorf("the answer holds a body: %q", leaked)
		}
	}
}

// TestIssue3150_TwoThousandPathsFromAResource: a text resource of 2,000 paths,
// one per line, is checked in one call, and the portal route takes a pasted
// list; a list over 5,000 is refused.
func TestIssue3150_TwoThousandPathsFromAResource(t *testing.T) {
	s, lib := site3150(t)
	c := connectAs(t, keyOwner2604)
	lines := make([]string, 0, 2000)
	for i := range 1999 {
		lines = append(lines, fmt.Sprintf("/old/page-%04d.html", i))
	}
	lines = append(lines, "/about/")
	id := lib.upload(t, keyOwner2604, "lists", "old-paths.txt", "text/plain", []byte(strings.Join(lines, "\n")+"\n"))
	got := c.call("manage_site", map[string]any{"command": "check_paths", "site": s.name, "environment": "stage", "paths_ref": "mcp:resource:" + id})
	if fmt.Sprint(got["checked"]) != "2000" {
		t.Fatalf("the resource's 2,000 paths were not checked in one call: %v", got["checked"])
	}
	counts, _ := got["counts"].(map[string]any)
	if fmt.Sprint(counts["page"]) != "1" || fmt.Sprint(counts["not_found"]) != "1999" {
		t.Errorf("counts are %v, not 1 page and 1,999 not found", counts)
	}

	status, portal := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/stage/check-paths"), map[string]any{"paths": []string{"/", "/old/pricing.html", "/missing/"}})
	if status != http.StatusOK {
		t.Fatalf("the portal check: %d %v", status, portal)
	}
	if fmt.Sprint(portal["checked"]) != "3" || len(asList2955(portal["not_pages"])) != 2 {
		t.Errorf("the portal check answers %v", portal)
	}

	tooMany := make([]string, 5001)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("/p/%d", i)
	}
	res, text, err := c.callRaw("manage_site", map[string]any{"command": "check_paths", "site": s.name, "environment": "stage", "paths": tooMany})
	if err != nil || res == nil || !res.IsError || !strings.Contains(text, "5000") {
		t.Errorf("5,001 paths were not refused naming the limit: %v %s", err, text)
	}
}

// TestIssue3150_OnlyWhoeverSeesTheEnvironmentChecksIt: a stranger's check is
// refused as if the site were not there, through the tool and the portal; a
// person the site is shared with to view checks it, and a private source map
// answers not found to them and a file to its manager.
func TestIssue3150_OnlyWhoeverSeesTheEnvironmentChecksIt(t *testing.T) {
	admin := connect(t)
	s := newSite2604(t, keyOwner2604, "acc3150m-")
	owner := connectAs(t, keyOwner2604)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "compiled", "files": files2784(`"private"`)})
	paths := []string{"/", "/app.js", "/app.js.map"}

	peer := connectAs(t, devPeerAPIKey)
	res, text, err := peer.callRaw("manage_site", map[string]any{"command": "check_paths", "site": s.name, "paths": paths})
	if err != nil || res == nil || !res.IsError {
		t.Errorf("a stranger checked the site's paths: %s", text)
	}
	if status, _ := rest2559(t, devPeerAPIKey, http.MethodPost, s.path("/environments/dev/check-paths"), map[string]any{"paths": paths}); status != http.StatusNotFound {
		t.Errorf("a stranger's portal check answered %d, not 404", status)
	}

	managed := answers3150(owner.call("manage_site", map[string]any{"command": "check_paths", "site": s.name, "paths": paths}), paths)
	if managed["/app.js.map"]["result"] != "file" {
		t.Errorf("the private map answers %v to the site's manager, not a file", managed["/app.js.map"])
	}

	admin.call("manage_site", map[string]any{"command": "grant", "site": s.name, "email": devPeerEmailAddr, "level": "view"})
	viewed := answers3150(peer.call("manage_site", map[string]any{"command": "check_paths", "site": s.name, "paths": paths}), paths)
	if viewed["/app.js.map"]["result"] != "not_found" {
		t.Errorf("the private map answers %v to a viewer, not not_found", viewed["/app.js.map"])
	}
	if viewed["/app.js"]["result"] != "file" {
		t.Errorf("app.js answers %v to a viewer, not a file", viewed["/app.js"])
	}
}
