//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3305: Home shows what waits for the person, what they opened
// last, their favorites and drafts, and the sites shared with them with the
// person to ask when one does not answer.
//
// Wire forms: GET routes without a body; POST /api/v1/portal/recents takes the
// JSON object {kind, id}, both strings.

func TestIssue3305_ACollectionSaysHowManyAssetsItHolds(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	asset, _ := asset2907(t, owner, "home")
	coll := owner.call("manage_asset", map[string]any{"action": "create_collection", "name": endpointName("acc-3305"), "sections": []any{
		map[string]any{"title": "One", "items": []any{map[string]any{"asset_id": asset}}},
	}})
	id := asString(coll["id"])
	if id == "" {
		id = asString(coll["collection_id"])
	}
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_asset", map[string]any{"action": "delete_collection", "collection_id": id})
	})
	if status, out := owner.rest(http.MethodPost, "/api/v1/portal/recents", jsonBody(t, map[string]any{"kind": "collection", "id": id})); status >= http.StatusBadRequest {
		t.Fatalf("opening the collection: %d %v", status, out)
	}
	var found map[string]any
	for _, item := range rows(t, owner.got("/api/v1/portal/recents?limit=8"), "items") {
		if item["id"] == id {
			found = item
		}
	}
	if found == nil || number2588(found["assets"]) != 1 {
		t.Errorf("the collection opened last: %s", asJSON(found))
	}
}

func TestIssue3305_AnUnpublishedSiteNamesWhoToAsk(t *testing.T) {
	s := newSite2559(t, keyEngineer2559)
	s.grant(t, keyEngineer2559, devPeerEmailAddr, "view")
	peer := connectAs(t, devPeerAPIKey)
	for _, e := range rows(t, peer.got("/api/v1/portal/shared-sites"), "environments") {
		if e["site"] == s.name {
			if e["owner_email"] != "asset.owner@example.com" {
				t.Errorf("the shared site: %s", asJSON(e))
			}
			return
		}
	}
	t.Error("a site shared with the person is not on their Home")
}
