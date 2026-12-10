//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #2979: a site-wide locate pages past its limit. 49 matching
// pages with a limit of 20 answer 20 files, truncated and a next_offset; two
// more calls with that offset and the version the first page read return the
// other 29 with no file repeated; an offset call naming a version that is no
// longer current reads that version, never the current one.
//
// Wire forms: manage_asset locate takes action, asset_id and find as strings
// and limit, offset and version as JSON numbers.

func site2979(t *testing.T, c *client) *siteClient {
	t.Helper()
	s := newSite2518(t, c)
	files := []map[string]any{}
	for i := range 49 {
		files = append(files, map[string]any{"path": fmt.Sprintf("pages/p%02d.html", i), "content": fmt.Sprintf("<p>needle %d</p>", i)})
	}
	files = append(files, map[string]any{"path": "other.html", "content": "<p>hay</p>"})
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "pages", "files": files})
	return s
}

func locate2979(c *client, s *siteClient, offset, version int) map[string]any {
	args := map[string]any{"action": "locate", "asset_id": s.ref(""), "find": "needle", "limit": 20}
	if offset > 0 {
		args["offset"], args["version"] = offset, version
	}
	return c.call("manage_asset", args)
}

func TestIssue2979_ALocatePagesPastItsLimit(t *testing.T) {
	c := connect(t)
	s := site2979(t, c)
	first := locate2979(c, s, 0, 0)
	version := number2588(first["version"])
	if len(listOf(first, "files")) != 20 || first["truncated"] != true || number2588(first["next_offset"]) != 20 {
		t.Fatalf("the first page: %.400s", asJSON(first))
	}
	seen := map[string]bool{}
	pages := []map[string]any{first}
	next := number2588(first["next_offset"])
	for next > 0 {
		page := locate2979(c, s, next, version)
		pages = append(pages, page)
		next = number2588(page["next_offset"])
		if len(pages) > 5 {
			t.Fatal("the pages do not end")
		}
	}
	if len(pages) != 3 {
		t.Errorf("%d pages, want 3", len(pages))
	}
	for _, p := range pages {
		for _, f := range listOf(p, "files") {
			path := asString(f["path"])
			if seen[path] {
				t.Errorf("%s is listed twice", path)
			}
			seen[path] = true
		}
	}
	if len(seen) != 49 {
		t.Errorf("%d files across the pages, want 49", len(seen))
	}
}

func TestIssue2979_AnOffsetReadsTheVersionItNames(t *testing.T) {
	c := connect(t)
	s := site2979(t, c)
	first := locate2979(c, s, 0, 0)
	version := number2588(first["version"])
	// A newer release removes every match after the first ten.
	c.call("manage_asset", map[string]any{"action": "patch", "asset_id": s.ref(""), "path_pattern": "pages/p[2-4]*.html", "edits": editOf("needle", "thread")})
	page := locate2979(c, s, 20, version)
	if number2588(page["version"]) != version {
		t.Errorf("the offset call read version %v, want %d", page["version"], version)
	}
	if !strings.Contains(asJSON(page["files"]), "pages/p20.html") {
		t.Errorf("the offset call did not read the release it names: %.400s", asJSON(page["files"]))
	}
}
