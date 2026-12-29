//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2978: a site patch creates a file in the release that
// edits the pages using it. One patch creating _includes/banner.html and
// editing two pages to include it writes one release holding all three; a
// create naming a path the site holds is refused and writes nothing; a dry
// run lists the created file beside the edited ones.
//
// Wire forms: manage_site patch takes command, site, path and note as
// strings, dry_run as a JSON boolean and files as a JSON array of objects
// whose path and content are strings, create a boolean and edits an array of
// objects of find and replace strings.

func files2978() []any {
	include := func(page string) map[string]any {
		return map[string]any{"path": page, "edits": editOf("<body>", "<body>{% include \"banner.html\" %}")}
	}
	return []any{
		map[string]any{"path": "_includes/banner.html", "create": true, "content": "<div class=\"banner\">Spring sale</div>"},
		include("index.html"), include("about.html"),
	}
}

func site2978(t *testing.T, c *client) *siteClient {
	t.Helper()
	s := newSite2518(t, c)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "first", "files": []map[string]any{
		{"path": "index.html", "content": "---\n---\n<html><body><h1>Home</h1></body></html>"},
		{"path": "about.html", "content": "---\n---\n<html><body><h1>About</h1></body></html>"},
	}})
	return s
}

func TestIssue2978_OnePatchCreatesTheIncludeAndEditsThePages(t *testing.T) {
	c := connect(t)
	s := site2978(t, c)
	dry := c.call("manage_site", map[string]any{"command": "patch", "site": s.name, "file_edits": files2978(), "dry_run": true})
	listed := asJSON(dry["files"])
	for _, p := range []string{"_includes/banner.html", "index.html", "about.html"} {
		if !strings.Contains(listed, p) {
			t.Errorf("the dry run does not list %s: %s", p, listed)
		}
	}
	if !strings.Contains(listed, `"created":true`) {
		t.Errorf("the dry run does not mark the created file: %s", listed)
	}
	before := len(releases2588(t, c, s))
	c.call("manage_site", map[string]any{"command": "patch", "site": s.name, "file_edits": files2978(), "note": "Banner"})
	if n := len(releases2588(t, c, s)); n != before+1 {
		t.Errorf("the patch wrote %d releases, want one", n-before)
	}
	for _, p := range []string{"_includes/banner.html", "index.html", "about.html"} {
		got := asString(c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": p})["content"])
		if !strings.Contains(got, "banner") {
			t.Errorf("%s in the new release: %s", p, got)
		}
	}
	s.promote2592(t)
	s.serves2592(t, "/about/", "Spring sale")
}

func TestIssue2978_ACreateOfAnExistingPathIsRefused(t *testing.T) {
	c := connect(t)
	s := site2978(t, c)
	before := len(releases2588(t, c, s))
	text := refused2588(t, c, map[string]any{"command": "patch", "site": s.name, "file_edits": []any{
		map[string]any{"path": "about.html", "create": true, "content": "<p>replaced</p>"},
	}})
	if !strings.Contains(text, "already exists, so it is not created") {
		t.Errorf("a create of an existing path: %s", text)
	}
	if n := len(releases2588(t, c, s)); n != before {
		t.Errorf("a refused create wrote a release")
	}
	if got := asString(c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": "about.html"})["content"]); strings.Contains(got, "replaced") {
		t.Errorf("the refused create replaced the file: %s", got)
	}
}
