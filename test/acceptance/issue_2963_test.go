//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #2963: one get_content call reads every file of a site folder.
//
// Wire forms: manage_asset takes action, asset_id and path_pattern as JSON
// strings, offset and version as numbers and rendered as a boolean.

// site2963 is a site whose dev holds n JSON records of size bytes, and a logo.
func site2963(t *testing.T, n, size int) (*client, *siteClient) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc2963-")
	c := connectAs(t, keyOwner2604)
	publish2963(c, s.name, n, size, "a")
	return c, &siteClient{name: s.name}
}

func publish2963(c *client, name string, n, size int, fill string) {
	files := []map[string]any{{"path": "data/logo.png", "content": "iVBORw0KGgo=", "encoding": "base64"}, {"path": "index.html", "content": "<p>home</p>"}}
	for i := range n {
		files = append(files, map[string]any{"path": fmt.Sprintf("data/r%03d.json", i), "content": `{"v":"` + strings.Repeat(fill, size) + `"}`})
	}
	c.call("manage_site", map[string]any{"command": "publish", "site": name, "files": files})
}

func folder2963(args map[string]any) map[string]any {
	args["action"] = "get_content"
	return args
}

// follow2963 reads a folder to its end, calling between each answer and the
// next.
func follow2963(t *testing.T, c *client, args map[string]any, between func()) map[string]string {
	t.Helper()
	got, calls := map[string]string{}, 0
	for {
		out := c.call("manage_asset", folder2963(args))
		calls++
		for _, m := range listOf(out, "files") {
			p := asString(m["path"])
			if _, twice := got[p]; twice {
				t.Errorf("%s was returned twice", p)
			}
			got[p] = asString(m["content"])
		}
		if out["truncated"] != true {
			break
		}
		if calls > 100 {
			t.Fatal("the folder never ends")
		}
		args["offset"], args["version"] = out["next_offset"], out["version"]
		between()
	}
	if calls < 2 {
		t.Errorf("the folder was one answer, which proves nothing about following it")
	}
	return got
}

func TestIssue2963_AScriptReadsAFolderInOneCallAndSaves(t *testing.T) {
	c, s := site2963(t, 200, 40)
	name := "acceptance-2963-" + unique1579()
	src := `def main():
    """Counts a site's records."""
    out = platform.call("manage_asset", {"action": "get_content", "asset_id": "` + s.ref("data/") + `", "path_pattern": "*.json"})
    platform.result({"n": len(out["files"]), "truncated": out["truncated"]})

def test_counts():
    """Checks it."""
    testing.answer("manage_asset", {"action": "get_content"}, {"files": [{"path": "a", "content": "{}"}], "truncated": False})
    main()
    assert.eq(testing.outputs().result, {"n": 1, "truncated": False})
`
	c.call("manage_script", map[string]any{"command": "create", "name": name, "source": src, "description": "Acceptance #2963"})
	t.Cleanup(func() { c.call("manage_script", map[string]any{"command": "delete", "name": name}) })
	ran := asJSON(c.call("run_script", map[string]any{"name": name}))
	if !strings.Contains(ran, `"n":200`) || !strings.Contains(ran, `"truncated":false`) {
		t.Errorf("the script's read of 200 files: %.800s", ran)
	}
}

func TestIssue2963_AFolderPastTheLimitIsReadWholeAcrossAPublish(t *testing.T) {
	c, s := site2963(t, 60, 2000)
	published := false
	got := follow2963(t, c, map[string]any{"asset_id": s.ref("data/")}, func() {
		if !published {
			published = true
			publish2963(c, s.name, 10, 2000, "b")
		}
	})
	if len(got) != 60 {
		t.Errorf("%d files; want the 60 of the release the read began on", len(got))
	}
	for p, body := range got {
		if body != `{"v":"`+strings.Repeat("a", 2000)+`"}` {
			t.Errorf("%s is not whole, or is from the later release: %.60s", p, body)
		}
	}
}

func TestIssue2963_PatternEmptyFolderAndSkippedFiles(t *testing.T) {
	c, s := site2963(t, 3, 5)
	all := c.call("manage_asset", folder2963(map[string]any{"asset_id": s.ref("")}))
	if len(listOf(all, "files")) != 4 || !strings.Contains(asJSON(all["skipped"]), "data/logo.png") || !strings.Contains(asJSON(all["skipped"]), "not a text file") {
		t.Errorf("the whole site: %v", all)
	}
	only := c.call("manage_asset", folder2963(map[string]any{"asset_id": s.ref(""), "path_pattern": "*.json"}))
	if len(listOf(only, "files")) != 3 || strings.Contains(asJSON(only["files"]), "index.html") {
		t.Errorf("*.json: %v", only)
	}
	none := c.call("manage_asset", folder2963(map[string]any{"asset_id": s.ref("nothing/")}))
	if files, ok := none["files"].([]any); !ok || len(files) != 0 {
		t.Errorf("a folder with no files: %v", none)
	}
}

func TestIssue2963_RenderedReadsWhatIsServed(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2963-")
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": []map[string]any{
		{"path": "_layouts/base.html", "content": "<main>{{ content }}</main>"},
		{"path": "index.html", "content": "---\nlayout: base\n---\n<p>home</p>"},
	}})
	ref := (&siteClient{name: s.name}).ref("")
	source := asJSON(c.call("manage_asset", folder2963(map[string]any{"asset_id": ref})))
	served := asJSON(c.call("manage_asset", folder2963(map[string]any{"asset_id": ref, "rendered": true})))
	if !strings.Contains(source, "_layouts/base.html") || strings.Contains(served, "_layouts") {
		t.Errorf("source: %s\nserved: %s", source, served)
	}
}

func TestIssue2963_NoAccessIsRefusedAsForOneFile(t *testing.T) {
	_, s := site2963(t, 2, 5)
	stranger := connectAs(t, keyPeer2604)
	one := refused2588(t, stranger, folder2963(map[string]any{"asset_id": s.ref("index.html")}))
	folder := refused2588(t, stranger, folder2963(map[string]any{"asset_id": s.ref("data/"), "version": 1}))
	folder, _, _ = strings.Cut(folder, " "+issue2885Refusal) // a second refusal adds this
	if one != folder || strings.Contains(folder, "r000") {
		t.Errorf("one file: %s\nthe folder: %s", one, folder)
	}
}
