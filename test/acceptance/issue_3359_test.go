//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3359: a saved view keeps every filter of the asset list, and
// a collection in it that its reader cannot open is counted, not named.
//
// Wire forms: POST /api/v1/portal/views and PATCH /{id} take a JSON object whose
// list holds q, filters, attributes and sort; GET /{id} nothing.

func TestIssue3359_AViewRunsForItsReaderAndNamesNothingHidden(t *testing.T) {
	p := newPair3349(t, "3359")
	a := save2507(t, p.ann.c, "Alpha", "north")
	coll, _ := change3349(t, p.ann.c, http.MethodPost, "/api/v1/portal/collections", map[string]any{"name": "Board papers", "asset_id": a}, http.StatusCreated)["id"].(string)
	t.Cleanup(func() { p.ann.c.rest(http.MethodDelete, "/api/v1/portal/collections/"+coll, http.NoBody) })
	id := view3358(t, p.ann.c, map[string]any{"name": "North", "list": map[string]any{
		"filters": map[string]any{"collection": []string{coll}, "tag": []string{"north", "south"}, "starred": []string{"yes"}}, "sort": "-opens",
	}})
	list := asMap(p.ann.c.got(views3358 + "/" + id)["list"])
	filters := asMap(list["filters"])
	if asJSON(filters["tag"]) != `["north","south"]` || asJSON(filters["starred"]) != `["yes"]` || list["sort"] != "-opens" || !strings.Contains(asJSON(list["names"]), "Board papers") {
		t.Errorf("the owner's view keeps every filter: %s", asJSON(list))
	}
	change3349(t, p.ann.c, http.MethodPost, views3358+"/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email}, http.StatusCreated)
	seen := p.bob.c.got(views3358 + "/" + id)
	if number2588(asMap(seen["list"])["hidden_collections"]) != 1 || strings.Contains(asJSON(seen), "Board papers") || strings.Contains(asJSON(seen["list"]), coll) {
		t.Errorf("the reader is told more than that a collection is hidden: %s", asJSON(seen))
	}
	if status, _ := p.bob.c.rest(http.MethodPatch, views3358+"/"+id, jsonBody(t, map[string]any{"name": "Mine now"})); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("a reader renaming it answers %d", status)
	}
}
