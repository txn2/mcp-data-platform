//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3552: a collection is saved in one request, all of it or
// none of it, so a failed save leaves nothing half stored and saving again
// finishes it. The question before unsaved work is lost, on a link, Back,
// Cancel and closing the tab, in the script, webhook and collection editors is
// the vitest cases of ui/src/lib/navigationGuard.test.tsx,
// ScriptSourceEditor.test.tsx, webhooks.test.tsx and
// CollectionEditorPage.test.tsx.
//
// Wire forms: PUT /api/v1/portal/collections/{id} takes a JSON object of name
// and description strings, config an object and sections an array, each sent
// and left out; sections also sent as an empty array.

func TestIssue3552_ACollectionIsSavedWholeOrNotAtAll(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	asset, _ := saveReport(t, owner, "3552")
	id := collection1832(t, owner, "Acc 3552 "+unique1579(), nil)
	path := "/api/v1/portal/collections/" + id
	body := func(name, item string) map[string]any {
		return map[string]any{
			"name": name, "description": "Edited", "config": map[string]any{"thumbnail_size": "large"},
			"sections": []any{map[string]any{"title": "Reports", "items": []any{map[string]any{"asset_id": item}}}},
		}
	}
	_, before := owner.rest(http.MethodGet, path, http.NoBody)

	// One part refused refuses the save, and no other part of it is stored.
	name := "Acc 3552 edited " + unique1579()
	if status, out := owner.rest(http.MethodPut, path, jsonBody(t, body(name, "no-such-asset-3552"))); succeeded(status) || asString(out["detail"]) == "" {
		t.Fatalf("a save naming an asset that is not there: %d %v", status, out)
	}
	if _, after := owner.rest(http.MethodGet, path, http.NoBody); asJSON(after) != asJSON(before) {
		t.Errorf("the refused save stored part of itself:\n%s\n%s", asJSON(before), asJSON(after))
	}

	// Saving again with it put right stores everything.
	if status, out := owner.rest(http.MethodPut, path, jsonBody(t, body(name, asset))); status != http.StatusOK {
		t.Fatalf("saving again: %d %v", status, out)
	}
	_, after := owner.rest(http.MethodGet, path, http.NoBody)
	got := asJSON(after)
	for _, want := range []string{name, `"description":"Edited"`, `"thumbnail_size":"large"`, `"title":"Reports"`, asset} {
		if !strings.Contains(got, want) {
			t.Errorf("the saved collection has no %s: %s", want, got)
		}
	}

	// A part left out is kept; sections sent empty are taken out.
	if status, out := owner.rest(http.MethodPut, path, jsonBody(t, map[string]any{"description": "Again"})); status != http.StatusOK || !strings.Contains(asJSON(out), asset) || !strings.Contains(asJSON(out), `"large"`) {
		t.Errorf("a save of the description alone: %d %v", status, out)
	}
	if status, out := owner.rest(http.MethodPut, path, jsonBody(t, map[string]any{"sections": []any{}})); status != http.StatusOK || strings.Contains(asJSON(out), asset) || out["name"] != name {
		t.Errorf("a save of no sections: %d %v", status, out)
	}
	// Nobody else saves it.
	if status, _ := connectAs(t, devPeerAPIKey).rest(http.MethodPut, path, jsonBody(t, body("Taken", asset))); succeeded(status) {
		t.Error("somebody the collection is not shared with saved it")
	}
}
