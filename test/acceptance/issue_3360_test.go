//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3360: Collections lists what a person can open with the number
// of assets and the first of them, and deletes many at once, which
// Trash gives back.
//
// Wire forms: GET /api/v1/portal/collections/list takes q, f.assets, f.starred
// and sort in the query; POST /api/v1/portal/collections/bulk and
// /api/v1/portal/trash/bulk a JSON object.

const collections3360 = "/api/v1/portal/collections"

// collection3360 is a collection of the caller holding the assets, in one
// section each.
func collection3360(t *testing.T, c *client, name string, assets ...string) string {
	t.Helper()
	id, _ := change3349(t, c, http.MethodPost, collections3360, map[string]any{"name": name}, http.StatusCreated)["id"].(string)
	t.Cleanup(func() { c.rest(http.MethodDelete, collections3360+"/"+id, http.NoBody) })
	if len(assets) > 0 {
		sections := []any{}
		for _, a := range assets {
			sections = append(sections, map[string]any{"title": "Part", "items": []any{map[string]any{"asset_id": a}}})
		}
		change3349(t, c, http.MethodPut, collections3360+"/"+id+"/sections", map[string]any{"sections": sections}, http.StatusOK)
	}
	return id
}

func TestIssue3360_CollectionsWithTheirAssetsAreListedAndDeletedTogether(t *testing.T) {
	p := newPair3349(t, "3360")
	a, b := save2507(t, p.ann.c, "Alpha", "north"), save2507(t, p.ann.c, "Beta")
	full, empty := collection3360(t, p.ann.c, "Monday pack", a, b), collection3360(t, p.ann.c, "Archive")
	got := p.ann.c.got(collections3360 + "/list?sort=name")
	items := rows(t, got, "items")
	if ids3349(t, got) != empty+" "+full || number2588(items[1]["assets"]) != 2 || len(rows(t, items[1], "first")) != 2 || asJSON(items[1]["tags"]) != `["north"]` {
		t.Fatalf("two collections by name with what is inside: %s", asJSON(got))
	}
	if got := ids3349(t, p.ann.c.got(collections3360+"/list?f.assets=none")); got != empty {
		t.Errorf("the ones without assets: %q", got)
	}
	if n := number2588(p.bob.c.got(collections3360 + "/list")["total"]); n != 0 {
		t.Errorf("somebody else sees %d", n)
	}
	done := change3349(t, p.ann.c, http.MethodPost, collections3360+"/bulk", map[string]any{"action": "trash", "ids": []string{full, empty}}, http.StatusOK)
	if len(done["applied"].([]any)) != 2 || number2588(p.ann.c.got(collections3360 + "/list")["total"]) != 0 {
		t.Fatalf("both are deleted: %s", asJSON(done))
	}
	change3349(t, p.ann.c, http.MethodPost, "/api/v1/portal/trash/bulk", map[string]any{"action": "restore", "ids": []string{"collection:" + full, "collection:" + empty}}, http.StatusOK)
	if n := number2588(p.ann.c.got(collections3360 + "/list")["total"]); n != 2 {
		t.Errorf("%d are back from Trash", n)
	}
}
