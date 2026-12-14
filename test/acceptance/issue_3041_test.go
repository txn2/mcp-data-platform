//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3041: a section replaced or moved by a patch never takes the
// next heading into its own last line.
//
// Wire forms: manage_asset takes action, asset_id, section, position and op as
// strings, dry_run as a boolean, and edits as a list of objects whose section
// and text are strings; text is sent ending in no line break, in one and in
// two. apply_knowledge takes action and sink as strings, confirm as a boolean,
// and page as an object whose id is a string and whose edits are the same
// list. All are sent as literal tools/call params.

const doc3041 = "## Scope\nOld text.\n\n## Method\nSteps here.\n"

func saved3041(t *testing.T, c *client, name, contentType, body string) string {
	t.Helper()
	out := c.call("save_asset", map[string]any{"name": "Acceptance 3041 " + name + " " + unique1579(), "content": body, "content_type": contentType})
	id := asString(out["asset_id"])
	if id == "" {
		t.Fatalf("save_asset returned no asset_id: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

func replace3041(section, text string) []map[string]any {
	return []map[string]any{{"op": "replace_section", "section": section, "text": text}}
}

// headings3041 is the headings manage_asset's outline lists, in order.
func headings3041(t *testing.T, c *client, assetID string) []string {
	t.Helper()
	out := c.call("manage_asset", map[string]any{"action": "outline", "asset_id": assetID})
	list, _ := out["sections"].([]any)
	var got []string
	for _, raw := range list {
		s, _ := raw.(map[string]any)
		got = append(got, asString(s["heading"]))
	}
	return got
}

func content3041(t *testing.T, c *client, assetID string) string {
	t.Helper()
	out := c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": assetID})
	return asString(out["content"])
}

func TestIssue3041_AReplacedSectionKeepsTheNextHeadingInAnAsset(t *testing.T) {
	c := connect(t)
	for name, ending := range map[string]string{"none": "", "one": "\n", "two": "\n\n"} {
		id := saved3041(t, c, name, "text/markdown", doc3041)
		c.call("manage_asset", map[string]any{"action": "patch", "asset_id": id, "edits": replace3041("Scope", "## Scope\nNew text."+ending)})
		if got := headings3041(t, c, id); !slices.Equal(got, []string{"## Scope", "## Method"}) {
			t.Errorf("text ending in %s line break: the outline is %q", name, got)
		}
	}
}

func TestIssue3041_AReplacedSectionKeepsTheNextHeadingInAKnowledgePage(t *testing.T) {
	c := connect(t)
	for name, ending := range map[string]string{"none": "", "one": "\n", "two": "\n\n"} {
		slug := "acc-3041-" + name + "-" + unique1579()
		made := c.call("apply_knowledge", apply2917(map[string]any{"slug": slug, "title": "Acceptance " + slug, "body": doc3041, "force_new": true}))
		id := asString(made["page_id"])
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
		c.call("apply_knowledge", apply2917(map[string]any{"id": id, "edits": replace3041("Scope", "## Scope\nNew text."+ending)}))
		if body := asString(fetch2917(t, c, "mcp:knowledge_page:"+id)["body"]); body != "## Scope\nNew text.\n\n## Method\nSteps here.\n" {
			t.Errorf("text ending in %s line break: the page reads %q", name, body)
		}
	}
}

func TestIssue3041_AMovedLastSectionKeepsEveryHeading(t *testing.T) {
	c := connect(t)
	id := saved3041(t, c, "moved", "text/markdown", "## One\n1\n\n## Two\n2\n\n## Three\n3")
	c.call("manage_asset", map[string]any{"action": "patch", "asset_id": id, "edits": []map[string]any{{"op": "move_section", "section": "Three", "position": "start"}}})
	if got := headings3041(t, c, id); !slices.Equal(got, []string{"## Three", "## One", "## Two"}) {
		t.Errorf("the outline is %q", got)
	}
}

func TestIssue3041_TheLastSectionGainsNothing(t *testing.T) {
	c := connect(t)
	id := saved3041(t, c, "last", "text/markdown", doc3041)
	c.call("manage_asset", map[string]any{"action": "patch", "asset_id": id, "edits": replace3041("Method", "## Method\nNew steps.")})
	if got := content3041(t, c, id); got != "## Scope\nOld text.\n\n## Method\nNew steps." {
		t.Errorf("the document reads %q", got)
	}
}

func TestIssue3041_AnHTMLSectionIsWrittenAsSent(t *testing.T) {
	c := connect(t)
	id := saved3041(t, c, "html", "text/html", "<h2>Scope</h2><p>Old.</p><h2>Method</h2><p>Steps.</p>")
	c.call("manage_asset", map[string]any{"action": "patch", "asset_id": id, "edits": replace3041("Scope", "<h2>Scope</h2><p>New.</p>")})
	if got := content3041(t, c, id); got != "<h2>Scope</h2><p>New.</p><h2>Method</h2><p>Steps.</p>" {
		t.Errorf("the page reads %q", got)
	}
}

func TestIssue3041_ADryRunShowsTheSeparation(t *testing.T) {
	c := connect(t)
	id := saved3041(t, c, "dry", "text/markdown", "## Scope\nOld text.\n## Method\nSteps here.\n")
	out := c.call("manage_asset", map[string]any{"action": "patch", "asset_id": id, "dry_run": true, "edits": replace3041("Scope", "## Scope\nNew text.")})
	if diff := asString(out["diff"]); !strings.Contains(diff, "+New text.\n+\n ## Method") {
		t.Errorf("the diff does not show the blank line added before the next heading:\n%s", diff)
	}
	if got := content3041(t, c, id); !strings.Contains(got, "Old text.") {
		t.Errorf("a dry run wrote the document: %q", got)
	}
}
