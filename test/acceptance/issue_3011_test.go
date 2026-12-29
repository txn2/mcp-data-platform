//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3011: locate takes context_lines (0 to 10) and then
// answers each match with its whole line and that many whole lines around
// it, numbered, in place of the byte window, on site folders, assets,
// prompts and scripts alike. A line it returns, used as a patch find
// anchor, replaces exactly that occurrence. Without context_lines locate
// answers as before.
//
// Wire forms: manage_site locate takes command, site, path and find as JSON
// strings and context_lines as a JSON number, 0 included (a zero is sent,
// not left out); patch takes edits as a JSON array of objects with find and
// replace strings. manage_prompt and manage_script locate take command,
// name and find as JSON strings and context_lines as a JSON number.

// doc3011 holds "old term" on lines 3 and 6.
const doc3011 = "<h1>Glossary</h1>\n" +
	"<p>Intro.</p>\n" +
	"<p>The old term is defined here.</p>\n" +
	"<p>Between.</p>\n" +
	"<p>More.</p>\n" +
	"<li>See the old term list.</li>\n" +
	"<p>End.</p>\n"

// lines3011 is the numbered lines of a match, as "n:text".
func lines3011(match map[string]any) []string {
	out := []string{}
	for _, l := range listOf(match, "lines") {
		out = append(out, asJSON(l["number"])+":"+asString(l["text"]))
	}
	return out
}

// firstLines3011 is the numbered lines of a locate answer's first match.
func firstLines3011(t *testing.T, out map[string]any) string {
	t.Helper()
	matches := listOf(out, "matches")
	if len(matches) == 0 {
		t.Fatalf("locate found nothing: %.600s", asJSON(out))
	}
	return strings.Join(lines3011(matches[0]), "|")
}

// site3011 publishes doc3011 as two pages of a site.
func site3011(t *testing.T, c *client) *siteClient {
	t.Helper()
	s := newSite2518(t, c)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "glossary", "files": []map[string]any{
		{"path": "a.html", "content": doc3011}, {"path": "b.html", "content": doc3011},
	}})
	return s
}

// assertWholeLines3011 asserts a file's two matches are each its one whole
// numbered line, with no byte window.
func assertWholeLines3011(t *testing.T, f map[string]any) {
	t.Helper()
	matches := listOf(f, "matches")
	if len(matches) != 2 {
		t.Fatalf("%s: %d matches; want 2", asString(f["path"]), len(matches))
	}
	want := []string{"3:<p>The old term is defined here.</p>", "6:<li>See the old term list.</li>"}
	for i, m := range matches {
		if got := strings.Join(lines3011(m), "|"); got != want[i] || number2588(m["line"]) != 3+3*i {
			t.Errorf("%s match %d: line %v lines %s; want %s", asString(f["path"]), i, m["line"], got, want[i])
		}
		if m["context"] != nil {
			t.Errorf("%s match %d carries the byte window as well: %v", asString(f["path"]), i, m["context"])
		}
	}
}

func TestIssue3011_ZeroLinesOnASiteFolderIsTheWholeLineAndPatchesIt(t *testing.T) {
	c := connect(t)
	s := site3011(t, c)
	found := c.call("manage_site", map[string]any{"command": "locate", "site": s.name, "find": "old term", "context_lines": 0})
	files := listOf(found, "files")
	if len(files) != 2 {
		t.Fatalf("locate found %d files; want a.html and b.html: %.600s", len(files), asJSON(found))
	}
	for _, f := range files {
		assertWholeLines3011(t, f)
	}

	// The line, copied whole, is a patch anchor for that occurrence alone.
	c.call("manage_site", map[string]any{
		"command": "patch", "site": s.name, "path": "a.html",
		"edits": editOf("<p>The old term is defined here.</p>", "<p>The new term is defined here.</p>"),
	})
	got, _ := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": "a.html"})["content"].(string)
	if !strings.Contains(got, "The new term is defined here.") || !strings.Contains(got, "See the old term list.") {
		t.Errorf("after the patch a.html reads:\n%s", got)
	}
	other, _ := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": "b.html"})["content"].(string)
	if other != doc3011 {
		t.Errorf("the patch of a.html changed b.html:\n%s", other)
	}
}

func TestIssue3011_TwoLinesAreTheTwoBeforeAndAfter(t *testing.T) {
	c := connect(t)
	s := site3011(t, c)
	found := c.call("manage_site", map[string]any{"command": "locate", "site": s.name, "path": "a.html", "find": "defined here", "context_lines": 2})
	matches := listOf(found, "matches")
	if len(matches) != 1 {
		t.Fatalf("locate in a.html: %.600s", asJSON(found))
	}
	want := "1:<h1>Glossary</h1>|2:<p>Intro.</p>|3:<p>The old term is defined here.</p>|4:<p>Between.</p>|5:<p>More.</p>"
	if got := strings.Join(lines3011(matches[0]), "|"); got != want {
		t.Errorf("lines = %s; want %s", got, want)
	}
}

func TestIssue3011_WithoutContextLinesLocateIsUnchanged(t *testing.T) {
	c := connect(t)
	s := site3011(t, c)
	found := c.call("manage_site", map[string]any{"command": "locate", "site": s.name, "path": "a.html", "find": "old term"})
	for _, m := range listOf(found, "matches") {
		if asString(m["context"]) == "" || m["lines"] != nil {
			t.Errorf("a match without context_lines: %v; want the byte window and no lines", m)
		}
	}
	if msg := refused2588(t, c, map[string]any{"command": "locate", "site": s.name, "path": "a.html", "find": "old term", "context_lines": 11}); !strings.Contains(msg, "context_lines") {
		t.Errorf("context_lines 11: %s; want a refusal naming it", msg)
	}
}

// An asset, a prompt and a script answer context_lines as a site file does.
func TestIssue3011_AssetsPromptsAndScriptsTakeContextLines(t *testing.T) {
	c := connect(t)
	saved := c.call("save_asset", map[string]any{
		"name": "acc-3011-" + unique1579(), "content": doc3011, "content_type": "text/html",
		"description": "Acceptance #3011: locate by whole lines.",
	})
	id := asString(saved["asset_id"])
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	asset := c.call("manage_asset", map[string]any{"action": "locate", "asset_id": id, "find": "list.", "context_lines": 1})
	if got := firstLines3011(t, asset); got != "5:<p>More.</p>|6:<li>See the old term list.</li>|7:<p>End.</p>" {
		t.Errorf("asset locate lines = %s", got)
	}

	promptName := "acc-3011-" + unique1579()
	c.call("manage_prompt", map[string]any{
		"command": "create", "name": promptName, "display_name": "Acceptance 3011", "description": "Acceptance #3011 prompt.",
		"content": "# Steps\n\nFirst read the table.\nThen write the old term report.\nLast, notify.\n",
	})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_prompt", map[string]any{"command": "delete", "name": promptName}) })
	prompt := c.call("manage_prompt", map[string]any{"command": "locate", "name": promptName, "find": "old term", "context_lines": 0})
	if got := firstLines3011(t, prompt); got != "4:Then write the old term report." {
		t.Errorf("prompt locate lines = %s", got)
	}

	scriptName := "acc-3011-" + unique1579()
	c.saveScript(map[string]any{"command": "create", "name": scriptName, "source": "def main():\n    \"\"\"Reports the old term.\"\"\"\n    platform.result(\"old term\")\n"}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": scriptName}) })
	script := c.call("manage_script", map[string]any{"command": "locate", "name": scriptName, "find": "platform.result", "context_lines": 0})
	if got := firstLines3011(t, script); got != `3:    platform.result("old term")` {
		t.Errorf("script locate lines = %s", got)
	}
}
