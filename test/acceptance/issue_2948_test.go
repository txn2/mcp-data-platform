//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #2948: one patch edits several files of a site and writes one
// release, or none.
//
// Wire forms: manage_asset patch takes asset_id and path_pattern as JSON
// strings, edits as a JSON array of objects whose find and replace are
// strings, files as a JSON array of objects whose path is a string and edits
// such an array, base_version as a number and dry_run as a boolean.

const head2948 = "<head><title>Page</title></head>"

// site2948 is a site of 40 pages, a stylesheet and an image.
func site2948(t *testing.T) (*client, *siteClient) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc2948-")
	c := connectAs(t, keyOwner2604)
	files := []map[string]any{
		{"path": "css/site.css", "content": "body { color: red }\n"},
		{"path": "about.txt", "content": "About us."},
		{"path": "logo.png", "content": "iVBORw0KGgo=", "encoding": "base64"},
	}
	for i := range 40 {
		files = append(files, map[string]any{"path": fmt.Sprintf("pages/p%02d.html", i), "content": head2948 + fmt.Sprintf("<p>page %d</p>", i)})
	}
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": files})
	return c, &siteClient{name: s.name}
}

func patch2948(args map[string]any) map[string]any {
	args["action"] = "patch"
	return args
}

func newest2948(t *testing.T, s *siteClient) int {
	t.Helper()
	site := &site2604{name: s.name, key: keyOwner2604}
	return site.release2617(t, "dev")
}

func TestIssue2948_OnePatchOfFortyPagesIsOneRelease(t *testing.T) {
	c, s := site2948(t)
	edits := editOf("</head>", `<meta name="robots" content="all"></head>`)
	dry := c.call("manage_asset", patch2948(map[string]any{"asset_id": s.ref(""), "path_pattern": "*.html", "edits": edits, "dry_run": true}))
	if number2588(dry["files_changed"]) != 40 || dry["dry_run"] != true || newest2948(t, s) != 1 {
		t.Fatalf("the dry run: %.500s", asJSON(dry))
	}
	out := c.call("manage_asset", patch2948(map[string]any{"asset_id": s.ref(""), "edits": edits, "base_version": 1, "change_summary": "Robots"}))
	if number2588(out["version"]) != 2 || number2588(out["files_changed"]) != 40 || number2588(out["files_unmatched"]) != 2 || number2588(out["files_skipped"]) != 1 {
		t.Fatalf("the patch: %.500s", asJSON(out))
	}
	if n := len(listOf(out, "files")); n != 40 || newest2948(t, s) != 2 {
		t.Errorf("%d files listed; dev serves release %d", n, newest2948(t, s))
	}
	for _, p := range []string{"pages/p00.html", "pages/p39.html"} {
		got := c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": s.ref(p)})
		if !strings.Contains(asString(got["content"]), "robots") {
			t.Errorf("%s: %v", p, got)
		}
	}
	// The environment has moved since version 1.
	if msg := refused2588(t, c, patch2948(map[string]any{"asset_id": s.ref("pages/"), "edits": editOf("robots", "bots"), "base_version": 1})); !strings.Contains(msg, "PATCH_STALE_BASE") {
		t.Errorf("a patch of an older version: %s", msg)
	}
	if n := newest2948(t, s); n != 2 {
		t.Errorf("a refused patch left dev at release %d", n)
	}
}

func TestIssue2948_DifferentEditsForNamedFiles(t *testing.T) {
	c, s := site2948(t)
	named := func(paths ...string) []any {
		out := []any{}
		for _, p := range paths {
			edits := editOf("Page", "Home")
			if strings.HasSuffix(p, ".css") {
				edits = editOf("red", "blue")
			}
			out = append(out, map[string]any{"path": p, "edits": edits})
		}
		return out
	}
	out := c.call("manage_asset", patch2948(map[string]any{"asset_id": s.ref(""), "files": named("pages/p00.html", "css/site.css")}))
	if number2588(out["version"]) != 2 || number2588(out["files_changed"]) != 2 {
		t.Fatalf("the patch: %v", out)
	}
	for what, files := range map[string][]any{
		"a file that is not there":   named("pages/p01.html", "gone.html"),
		"a path leaving the site":    named("../../etc/passwd"),
		"an edit matching nothing":   named("pages/p01.html", "about.txt"),
		"a path that is named twice": named("pages/p01.html", "pages/p01.html"),
	} {
		if msg := refused2588(t, c, patch2948(map[string]any{"asset_id": s.ref(""), "files": files})); msg == "" {
			t.Errorf("%s was not refused", what)
		}
	}
	if n := newest2948(t, s); n != 2 {
		t.Errorf("a refused patch left dev at release %d", n)
	}
	// Somebody with no access to the site changes none of it.
	if msg := refused2588(t, connectAs(t, keyPeer2604), patch2948(map[string]any{"asset_id": s.ref(""), "edits": editOf("Page", "x")})); strings.Contains(msg, "p00") {
		t.Errorf("a stranger is told its files: %s", msg)
	}
	// One file answers as it always has.
	one := c.call("manage_asset", patch2948(map[string]any{"asset_id": s.ref("pages/p02.html"), "edits": editOf("Page", "Two")}))
	if one["asset_id"] != s.ref("pages/p02.html") || number2588(one["version"]) != 3 || one["files"] != nil {
		t.Errorf("a patch of one file: %v", one)
	}
}

func TestIssue2948_OneAmbiguousFileWritesNothing(t *testing.T) {
	c, s := site2948(t)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": []map[string]any{
		{"path": "pages/p07.html", "content": head2948 + head2948}, {"path": "pages/p31.html", "content": head2948 + head2948},
	}})
	was := newest2948(t, s)
	msg := refused2588(t, c, patch2948(map[string]any{"asset_id": s.ref("pages/"), "edits": editOf("</head>", "<x></head>")}))
	if !strings.Contains(msg, "p07.html") || !strings.Contains(msg, "p31.html") || strings.Contains(msg, "p08.html") {
		t.Errorf("the refusal does not name the files that failed: %s", msg)
	}
	if now := newest2948(t, s); now != was {
		t.Errorf("dev moved from release %d to %d", was, now)
	}
	if msg := refused2588(t, c, patch2948(map[string]any{"asset_id": s.ref("pages/"), "edits": editOf("in no page at all", "x")})); msg == "" {
		t.Error("an edit that matches no file was not refused")
	}
}
