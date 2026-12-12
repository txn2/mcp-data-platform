//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Acceptance for #3017: manage_asset add_to_collection and
// remove_from_collection file assets into one section of a collection, or
// take them out, leaving the rest as it was, and list_collections reports
// what a collection holds.
//
// Wire forms: manage_asset takes action, collection_id, section_title, name
// and description as strings and asset_ids as a JSON array of strings, the
// one form its schema admits for each, and set_sections takes sections as a
// JSON array of objects, sent as literal tools/call params; the portal's
// collection page reads GET /api/v1/portal/collections/{id}.

// fixture3017 is a collection holding one section, "Existing", of one asset,
// and three more assets to file.
func fixture3017(t *testing.T, c *client) (coll, kept string, assets []string) {
	t.Helper()
	u := unique1579()
	save := func(n int) string {
		out := c.call("save_asset", map[string]any{
			"name": fmt.Sprintf("acc-3017-%s-%d", u, n), "content": "# Acceptance 3017\n",
			"content_type": "text/markdown", "description": "Filed into a collection (#3017).",
		})
		id := asString(out["asset_id"])
		if id == "" {
			t.Fatalf("save_asset: %v", out)
		}
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
		return id
	}
	kept = save(0)
	assets = []string{save(1), save(2), save(3)}
	coll = asString(c.call("manage_asset", map[string]any{
		"action": "create_collection", "name": "acc-3017-" + u, "description": "Acceptance #3017.",
	})["collection_id"])
	if coll == "" {
		t.Fatal("create_collection returned no collection_id")
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete_collection", "collection_id": coll})
	})
	c.call("manage_asset", map[string]any{
		"action": "set_sections", "collection_id": coll,
		"sections": []any{map[string]any{"title": "Existing", "items": []any{map[string]any{"asset_id": kept}}}},
	})
	return coll, kept, assets
}

// sections3017 is the collection's sections as the portal page reads them:
// title to the asset ids it holds, in order.
func sections3017(t *testing.T, c *client, coll string) map[string][]string {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/collections/"+coll, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET /portal/collections/%s answered %d: %v", coll, status, out)
	}
	got := map[string][]string{}
	for _, s := range listOf(out, "sections") {
		ids := []string{}
		for _, it := range listOf(s, "items") {
			ids = append(ids, asString(it["asset_id"]))
		}
		got[asString(s["title"])] = ids
	}
	return got
}

// TestIssue3017_AddFilesANewSectionAndKeepsTheRest: three assets added under
// a new title make that section, the existing section keeps its item, the
// portal shows both, and an asset already in the section is skipped with
// that reason.
func TestIssue3017_AddFilesANewSectionAndKeepsTheRest(t *testing.T) {
	c := connect(t)
	coll, kept, assets := fixture3017(t, c)
	out := c.call("manage_asset", map[string]any{
		"action": "add_to_collection", "collection_id": coll, "section_title": "Findings",
		"asset_ids": []any{assets[0], assets[1], assets[2]},
	})
	if applied, _ := out["applied"].([]any); len(applied) != 3 {
		t.Fatalf("add applied %v: %v", out["applied"], out)
	}
	got := sections3017(t, c, coll)
	if fmt.Sprint(got["Findings"]) != fmt.Sprint(assets) || fmt.Sprint(got["Existing"]) != fmt.Sprint([]string{kept}) {
		t.Errorf("the portal shows %v", got)
	}

	again := c.call("manage_asset", map[string]any{
		"action": "add_to_collection", "collection_id": coll, "section_title": "Findings", "asset_ids": []any{assets[0]},
	})
	skipped := listOf(again, "skipped")
	if len(skipped) != 1 || skipped[0]["asset_id"] != assets[0] || skipped[0]["reason"] != "already in this section" {
		t.Errorf("adding an asset already there: %v", again)
	}
	if fmt.Sprint(sections3017(t, c, coll)["Findings"]) != fmt.Sprint(assets) {
		t.Error("the section changed on a skipped add")
	}
}

// TestIssue3017_RemoveTakesOutOnlyTheNamedAssets: removing one asset leaves
// the section's others and every other section as they were.
func TestIssue3017_RemoveTakesOutOnlyTheNamedAssets(t *testing.T) {
	c := connect(t)
	coll, kept, assets := fixture3017(t, c)
	c.call("manage_asset", map[string]any{
		"action": "add_to_collection", "collection_id": coll, "section_title": "Findings",
		"asset_ids": []any{assets[0], assets[1], assets[2]},
	})
	c.call("manage_asset", map[string]any{
		"action": "remove_from_collection", "collection_id": coll, "section_title": "Findings", "asset_ids": []any{assets[1]},
	})
	got := sections3017(t, c, coll)
	if fmt.Sprint(got["Findings"]) != fmt.Sprint([]string{assets[0], assets[2]}) || fmt.Sprint(got["Existing"]) != fmt.Sprint([]string{kept}) {
		t.Errorf("after the remove the portal shows %v", got)
	}
}

// TestIssue3017_ListReportsWhatACollectionHolds: list_collections reports a
// collection holding items with its sections and their counts, never an
// empty list.
func TestIssue3017_ListReportsWhatACollectionHolds(t *testing.T) {
	c := connect(t)
	coll, _, assets := fixture3017(t, c)
	c.call("manage_asset", map[string]any{
		"action": "add_to_collection", "collection_id": coll, "section_title": "Findings", "asset_ids": []any{assets[0], assets[1]},
	})
	for _, col := range listOf(c.call("manage_asset", map[string]any{"action": "list_collections"}), "collections") {
		if col["id"] != coll {
			continue
		}
		counts := map[string]float64{}
		for _, s := range listOf(col, "sections") {
			n, _ := s["item_count"].(float64)
			counts[asString(s["title"])] = n
		}
		if counts["Existing"] != 1 || counts["Findings"] != 2 || col["item_count"] != float64(3) {
			t.Errorf("list_collections reports %v", col)
		}
		return
	}
	t.Fatalf("list_collections does not list %s", coll)
}
