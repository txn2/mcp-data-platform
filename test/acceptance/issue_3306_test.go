//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3306, and for the request #3434's page sends: a request for
// access says what it wants, is taken back by its sender, is declined with a
// reason, and names who was faster. A person asks for a part of the portal too.
//
// Wire forms: POST .../access-requests takes message and wanted as strings;
// .../approve takes permission and .../decline takes reason as strings; DELETE
// and the undo route take no body.

const requests3306 = "/api/v1/portal/access-requests/"

func ask3306(t *testing.T, c *client, asset, wanted string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodPost, "/api/v1/portal/assets/"+asset+"/access-requests",
		jsonBody(t, map[string]any{"message": "acc-3306 for the review", "wanted": wanted}))
	if status != http.StatusCreated || out["wanted"] != wanted {
		t.Fatalf("asking to be %s: %d %v", wanted, status, out)
	}
	return out
}

func TestIssue3306_ARequestSaysWhatItWantsAndIsTakenBack(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	asset, _ := asset2907(t, owner, "request")
	id := asString(ask3306(t, peer, asset, "editor")["id"])
	entry := entry2907(t, owner, "access_request", id)
	if entry == nil || asMap(entry["record"])["wanted"] != "editor" {
		t.Fatalf("the owner's entry: %s", asJSON(entry))
	}
	if status, _ := owner.rest(http.MethodDelete, requests3306+id, http.NoBody); status != http.StatusNotFound {
		t.Errorf("somebody else took the request back: %d", status)
	}
	status, taken := peer.rest(http.MethodDelete, requests3306+id, http.NoBody)
	if status != http.StatusOK || entry2907(t, owner, "access_request", id) != nil {
		t.Fatalf("taking it back: %d %v", status, taken)
	}
	if status, out := undo3479(peer, taken); status >= http.StatusBadRequest || entry2907(t, owner, "access_request", id) == nil {
		t.Errorf("undoing that: %d %v", status, out)
	}
}

func TestIssue3306_ARequestIsDeclinedWithAReasonOnce(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	asset, _ := asset2907(t, owner, "decline")
	path := "/api/v1/portal/assets/" + asset
	id := asString(ask3306(t, peer, asset, "viewer")["id"])
	body := map[string]any{"reason": "Only for the finance team."}
	if status, out := owner.rest(http.MethodPost, requests3306+id+"/decline", jsonBody(t, body)); status != http.StatusOK || out["reason"] != body["reason"] {
		t.Fatalf("declining: %d %v", status, out)
	}
	if last := asMap(peer.got(path + "/access-request")["last"]); last["reason"] != body["reason"] {
		t.Errorf("the sender reads: %s", asJSON(last))
	}
	status, out := owner.rest(http.MethodPost, requests3306+id+"/approve", jsonBody(t, map[string]any{"permission": "viewer"}))
	if status != http.StatusConflict || out["decided_by"] != devOwnerEmail || out["outcome"] != "declined" {
		t.Errorf("answering it again: %d %v", status, out)
	}
}

func TestIssue3306_GivingAccessIsUndone(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	asset, _ := asset2907(t, owner, "approve")
	path := "/api/v1/portal/assets/" + asset
	id := asString(ask3306(t, peer, asset, "viewer")["id"])
	status, given := owner.rest(http.MethodPost, requests3306+id+"/approve", jsonBody(t, map[string]any{"permission": "viewer"}))
	if status != http.StatusOK {
		t.Fatalf("approving: %d %v", status, given)
	}
	peer.got(path)
	if status, out := undo3479(owner, given); status >= http.StatusBadRequest {
		t.Fatalf("undo: %d %v", status, out)
	}
	if status, _ := peer.rest(http.MethodGet, path, http.NoBody); status < http.StatusBadRequest {
		t.Errorf("the asset still opens after the undo: %d", status)
	}
}

func TestIssue3306_APersonAsksForMoreOfThePortal(t *testing.T) {
	admin := connect(t)
	me := newKeyed2907(t, admin, newPersona2290(t, admin, "3306", nil), "3306")
	status, out := me.c.rest(http.MethodPost, requests3306+"portal", jsonBody(t, map[string]any{"message": "I join the finance team."}))
	if status != http.StatusCreated || out["wanted"] != "more" {
		t.Fatalf("asking: %d %v", status, out)
	}
	id := asString(out["id"])
	// It waits on the administrators together, not on one of them (#3600).
	if queued3600(t, admin, id) == nil {
		t.Error("no administrator sees the request")
	}
	peer := connectAs(t, devPeerAPIKey)
	if entry2907(t, peer, "access_request", id) != nil || queued3600(t, peer, id) != nil {
		t.Error("a member sees it")
	}
	if status, out := admin.rest(http.MethodPost, requests3306+id+"/decline", jsonBody(t, map[string]any{"reason": "Ask again in January."})); status != http.StatusOK {
		t.Errorf("declining: %d %v", status, out)
	}
}
