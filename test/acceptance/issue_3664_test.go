//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3664: the widget Assets of Home reads the assets the person can open as
// its settings say: whose, with which status, of which project, in which order.
// Opens are counted for the person's own assets only.
//
// Wire forms: GET /api/v1/portal/assets/list takes only, f.scope, f.status,
// f.project, sort and per_page in the query; an open is POST
// /api/v1/portal/recents with a JSON object of strings.

const assets3664 = "/api/v1/portal/assets/list?only=rows&per_page=20"

func TestIssue3664_EachSettingChangesTheList(t *testing.T) {
	w := newWork3259(t, "Assets 3664")
	p := newPair3349(t, "3664")
	w.member(t, p.ann.email, "member")
	plan := saveAsset2502(t, p.ann.c, "Plan", "text/markdown", "# Plan\n", map[string]any{"status": "draft"})
	report := saveAsset2502(t, p.ann.c, "Report", "text/markdown", "# Report\n", map[string]any{"status": "published"})
	given := saveAsset2502(t, p.bob.c, "Given", "text/markdown", "# Given\n", nil)
	hidden := saveAsset2502(t, p.bob.c, "Hidden", "text/markdown", "# Hidden\n", nil)
	share2502(t, p.bob.c, given, p.ann.email, "viewer")
	share2502(t, p.ann.c, report, p.bob.email, "viewer")
	p.ann.c.call("manage_project", map[string]any{"command": "link", "project": w.id, "kind": "asset", "item": report})
	for range 2 {
		if status, out := p.bob.c.rest(http.MethodPost, "/api/v1/portal/recents", jsonBody(t, map[string]any{"kind": "asset", "id": report})); !succeeded(status) {
			t.Fatalf("opening it: %d %v", status, out)
		}
	}
	for query, want := range map[string]string{
		"&f.scope=mine&sort=-updated":             report + " " + plan,
		"&f.scope=mine&sort=-created":             report + " " + plan,
		"&f.scope=mine&sort=name":                 plan + " " + report,
		"&f.scope=mine&sort=-opens":               report + " " + plan,
		"&f.scope=mine&f.status=draft":            plan,
		"&f.scope=shared":                         given,
		"&sort=name":                              given + " " + plan + " " + report,
		"&f.project=" + w.id:                      report,
		"&f.scope=shared&f.project=" + w.id:       "",
		"&f.scope=mine&f.status=published&sort=x": "refused",
	} {
		if want == "refused" {
			if status, _ := p.ann.c.rest(http.MethodGet, assets3664+query, http.NoBody); status != http.StatusBadRequest {
				t.Errorf("an order there is not answers %d", status)
			}
			continue
		}
		out := p.ann.c.got(assets3664 + query)
		if got := ids3349(t, out); got != want {
			t.Errorf("with %s: %s, want %s", query, got, want)
		}
		if strings.Contains(asJSON(out), hidden) {
			t.Errorf("with %s the answer names an asset she cannot open", query)
		}
	}
	for _, it := range rows(t, p.ann.c.got(assets3664), "items") {
		if mine := it["id"] != given; it["mine"] != mine || (it["opens"] != nil) != mine {
			t.Errorf("%v is hers: %v, and its opens are %v", it["name"], it["mine"], it["opens"])
		}
	}
	if out := p.bob.c.got(assets3664 + "&f.project=" + w.id); !strings.Contains(asJSON(out["removed_filters"]), "project") {
		t.Errorf("a person who is not on the project is not told that the filter was left out: %s", asJSON(out))
	}
}
