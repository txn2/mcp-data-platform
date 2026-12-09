//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2960: a publish warns about _data files nothing reads and
// site.data names that resolve to nothing.
//
// Wire forms: manage_site publish takes files as a JSON array of objects whose
// path and content are strings, dry_run as a boolean and base as a number;
// manage_asset patch takes edits as a JSON array of objects.

const (
	layout2960 = "<main>{{ content }}</main>"
	page2960   = "---\nlayout: base\n---\n"
)

func publish2960(c *client, site string, dryRun bool, files map[string]string) map[string]any {
	list := []map[string]any{{"path": "_layouts/base.html", "content": layout2960}, {"path": "_data/banners/a.json", "content": "{}"}}
	for p, body := range files {
		list = append(list, map[string]any{"path": p, "content": body})
	}
	return c.call("manage_site", map[string]any{"command": "publish", "site": site, "files": list, "dry_run": dryRun})
}

func TestIssue2960_APublishWarnsOfWhatResolvesToNothing(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2960-")
	c := connectAs(t, keyOwner2604)
	wrong := map[string]string{
		"index.html":         page2960 + "<p>\n{% for b in site.data.baners %}{% endfor %}",
		"_data/banners.json": "[]",
	}
	dry := publish2960(c, s.name, true, wrong)
	out := publish2960(c, s.name, false, wrong)
	if asJSON(dry["warnings"]) != asJSON(out["warnings"]) {
		t.Errorf("a dry run warns %v; the publish %v", dry["warnings"], out["warnings"])
	}
	got := listOf(out, "warnings")
	if len(got) != 2 {
		t.Fatalf("warnings: %v", out["warnings"])
	}
	if got[0]["file"] != "_data/banners.json" || !strings.Contains(asString(got[0]["message"]), "_data/banners/<record>.json") {
		t.Errorf("the file nothing reads: %v", got[0])
	}
	if got[1]["file"] != "index.html" || number2588(got[1]["line"]) != 5 || !strings.Contains(asString(got[1]["message"]), "site.data.baners") {
		t.Errorf("the name that resolves to nothing: %v", got[1])
	}

	// The release's page lists them for the site's managers.
	_, detail := c.rest(http.MethodGet, "/api/v1/portal/sites/"+s.name+"/releases/1", http.NoBody)
	if asJSON(detail["warnings"]) != asJSON(out["warnings"]) {
		t.Errorf("the release's page: %v", detail["warnings"])
	}

	// A patch that leaves them warns again, and one that fixes them does not.
	patched := c.call("manage_asset", map[string]any{"action": "patch", "asset_id": (&siteClient{name: s.name}).ref("index.html"), "edits": editOf("<p>", "<p>Hi")})
	if len(listOf(patched, "warnings")) != 2 {
		t.Errorf("a patch: %v", patched)
	}
	fixed := publish2960(c, s.name, false, map[string]string{"index.html": page2960 + "{% for b in site.data.banners %}{% endfor %}"})
	if _, warned := fixed["warnings"]; warned {
		t.Errorf("a correct tree: %v", fixed["warnings"])
	}
}
