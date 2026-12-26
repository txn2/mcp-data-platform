//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3530: the page of a shared collection lists its sections and items
// before its script runs; an item opens inside the share, with the way back
// and to its neighbors; and an item the collection does not hold is refused
// without saying what it is.
//
// Wire forms: the collection's sections are a JSON array of objects; the pages
// are GETs. No parameter touched admits a second form.
func TestIssue3530_ASharedCollectionListsItsItemsAndOpensThem(t *testing.T) {
	c := connect(t)
	first := saveAsset2502(t, c, "Acceptance 3530 one", "text/markdown", "# One", nil)
	second := saveAsset2502(t, c, "Acceptance 3530 two", "text/markdown", "# Two", nil)
	outside := saveAsset2502(t, c, "Acceptance 3530 outside", "text/markdown", "# Outside", nil)
	status, made := c.rest(http.MethodPost, "/api/v1/portal/collections", jsonBody(t, map[string]any{"name": "Acceptance 3530", "description": "Two reports"}))
	id := asString(made["id"])
	if status != http.StatusCreated || id == "" {
		t.Fatalf("creating the collection: %d %v", status, made)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal/collections/"+id, nil) })
	if status, out := c.rest(http.MethodPut, "/api/v1/portal/collections/"+id+"/sections", jsonBody(t, map[string]any{"sections": []map[string]any{
		{"title": "Reports", "items": []map[string]any{{"asset_id": first}, {"asset_id": second}}},
	}})); status != http.StatusOK {
		t.Fatalf("filling the collection: %d %v", status, out)
	}
	status, shared := c.rest(http.MethodPost, "/api/v1/portal/collections/"+id+"/shares", jsonBody(t, map[string]any{"access_mode": "public", "expires_in": "1h"}))
	link := asString(shared["share_url"])
	i := strings.Index(link, "/portal/")
	if status != http.StatusCreated || i < 0 {
		t.Fatalf("sharing the collection: %d %v", status, shared)
	}
	link = link[i:]

	status, _, page := page3289(t, baseURL()+link, "")
	if status != http.StatusOK || !strings.Contains(page, "<h1>Acceptance 3530</h1>") || !strings.Contains(page, "<h2>Reports</h2>") {
		t.Fatalf("the shared collection: %d\n%.900s", status, page)
	}
	if !strings.Contains(page, ">Acceptance 3530 one</a>") || !strings.Contains(page, ">Acceptance 3530 two</a>") || strings.Contains(page, "@example.com") {
		t.Errorf("the collection does not list its items, or names an address:\n%.900s", page)
	}

	status, _, page = page3289(t, baseURL()+link+"/items/"+first+"/view", "")
	item, _ := sharedData3529(t, page)["item"].(map[string]any)
	if status != http.StatusOK || !strings.Contains(asString(item["next"]), second) || item["back"] == "" || !strings.Contains(asString(item["backTo"]), "Acceptance 3530") {
		t.Errorf("an item of the collection: %d %v", status, item)
	}

	status, _, page = page3289(t, baseURL()+link+"/items/"+outside+"/view", "")
	if status != http.StatusForbidden || !strings.Contains(page, "Item not found in this collection") || strings.Contains(page, "Acceptance 3530 outside") {
		t.Errorf("an item the collection does not hold: %d\n%.900s", status, page)
	}
}
