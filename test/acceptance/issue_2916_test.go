//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #2916: what a patch answers is the size of the edit.
//
// Wire forms: manage_asset patch and manage_prompt patch take action or
// command, asset_id and name as strings, edits as a list of objects whose find
// and replace are strings, and verbose as a boolean, sent true and left out. No
// parameter touched admits a second form.

// patched2916 patches and returns the answer's text.
func patched2916(t *testing.T, c *client, tool string, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil || res.IsError {
		t.Fatalf("%s patch: %v %s", tool, err, firstRunes(text, 400))
	}
	return text
}

func TestIssue2916_AOneWordPatchOfALongLineIsSmall(t *testing.T) {
	c := connect(t)
	line := strings.Repeat("lorem ipsum ", 900) + "needle " + strings.Repeat("dolor sit ", 1000)
	s := newSite2518(t, c)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": []map[string]any{{"path": "index.html", "content": line}}})
	asset, _ := c.call("save_asset", map[string]any{"name": "acc-2916-" + unique1579(), "content": line, "content_type": "text/plain"})["asset_id"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": asset}) })
	prompt := "acc-2916-" + unique1579()
	c.call("manage_prompt", map[string]any{"command": "create", "name": prompt, "content": line, "description": "Acceptance 2916"})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_prompt", map[string]any{"command": "delete", "name": prompt}) })

	for _, target := range []struct {
		tool string
		args map[string]any
	}{
		{"manage_asset", map[string]any{"action": "patch", "asset_id": asset}},
		{"manage_site", map[string]any{"command": "patch", "site": s.name, "path": "index.html"}},
		{"manage_prompt", map[string]any{"command": "patch", "name": prompt}},
	} {
		target.args["edits"] = editOf("needle", "thread")
		text := patched2916(t, c, target.tool, target.args)
		if len(text) > 2048 || !strings.Contains(text, "thread") {
			t.Errorf("%v answered %d bytes: %s", target.args, len(text), firstRunes(text, 300))
		}
		target.args["edits"], target.args["verbose"] = editOf("thread", "needle"), true
		if text = patched2916(t, c, target.tool, target.args); !strings.Contains(text, strings.Repeat("lorem ipsum ", 900)+"needle") {
			t.Errorf("verbose did not return the line whole: %d bytes", len(text))
		}
	}
}

func TestIssue2916_TwoEditsFarApartAreTwoHunks(t *testing.T) {
	c := connect(t)
	var b strings.Builder
	for i := range 3200 {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	asset, _ := c.call("save_asset", map[string]any{"name": "acc-2916-" + unique1579(), "content": b.String(), "content_type": "text/plain"})["asset_id"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": asset}) })
	got := c.call("manage_asset", map[string]any{"action": "patch", "asset_id": asset, "edits": append(editOf("line 50\n", "first\n"), editOf("line 3050\n", "second\n")...)})
	diff, _ := got["diff"].(string)
	if n := strings.Count(diff, "@@ -"); n != 2 || len(diff) > 1000 {
		t.Errorf("the diff has %d hunks in %d bytes: %s", n, len(diff), firstRunes(diff, 600))
	}
}
