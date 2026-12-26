//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3307: Recent lists the conversations a person can open, says
// which have something new, finds one by any message, and a deleted thread
// comes back.
//
// Wire forms: POST /api/v1/portal/threads takes a JSON object of strings and a
// boolean; the read, delete and undo routes take no body.

const threads3307 = "/api/v1/portal/threads/"

// thread3307 is one thread in a list of c, or nil.
func thread3307(t *testing.T, c *client, list, id string) map[string]any {
	t.Helper()
	for _, item := range rows(t, c.got(threads3307+list), "items") {
		if item["id"] == id {
			return item
		}
	}
	return nil
}

func TestIssue3307_RecentSaysWhatIsNew(t *testing.T) {
	owner, analyst, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devAnalystKey), connectAs(t, devPeerAPIKey)
	asset, name := asset2907(t, owner, "recent")
	share2908(t, owner, asset, devAnalystEmail, "viewer")
	word := endpointName("acc3307")
	id := open2908(t, analyst, map[string]any{"target_type": "asset", "asset_id": asset, "body": "Which week is " + word})
	query := "list?q=" + url.QueryEscape(word)
	row := thread3307(t, owner, query, id)
	if row == nil || row["new"] != true || asMap(row["about"])["name"] != name || row["author_email"] != devAnalystEmail {
		t.Fatalf("the owner's row: %s", asJSON(row))
	}
	if row := thread3307(t, analyst, query, id); row == nil || row["new"] != false {
		t.Errorf("the writer's own row: %s", asJSON(row))
	}
	hidden := peer.got(threads3307 + query)
	if number2588(hidden["total"]) != 0 {
		t.Errorf("a person who cannot open the asset counts its thread: %s", asJSON(hidden))
	}
	if status, out := owner.rest(http.MethodPost, threads3307+id+"/read", http.NoBody); status >= http.StatusBadRequest {
		t.Fatalf("reading: %d %v", status, out)
	}
	if thread3307(t, owner, query+"&f.new=yes", id) != nil {
		t.Error("a thread that was read is still new")
	}
}

func TestIssue3307_ADeletedThreadComesBack(t *testing.T) {
	owner, analyst := connectAs(t, devOwnerAPIKey), connectAs(t, devAnalystKey)
	asset, _ := asset2907(t, owner, "restore")
	share2908(t, owner, asset, devAnalystEmail, "viewer")
	word := endpointName("acc3307")
	id := open2908(t, analyst, map[string]any{"target_type": "asset", "asset_id": asset, "body": word})
	status, gone := analyst.rest(http.MethodDelete, threads3307+id, http.NoBody)
	if status != http.StatusOK || thread3307(t, owner, "list?q="+word, id) != nil {
		t.Fatalf("deleting: %d %v", status, gone)
	}
	if status, _ := undo3479(owner, gone); status < http.StatusBadRequest {
		t.Error("somebody else restored it")
	}
	if status, out := undo3479(analyst, gone); status >= http.StatusBadRequest || thread3307(t, owner, "list?q="+word, id) == nil {
		t.Errorf("restoring: %d %v", status, out)
	}
}
