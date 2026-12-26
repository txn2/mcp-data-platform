//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3308: General feedback finds a like thread before a new one
// is sent, an answer does not cross another person's, and a deleted message
// comes back.
//
// Wire forms: POST .../events takes body and after as strings; PATCH
// /api/v1/portal/threads/{id} takes status and after as strings.

func TestIssue3308_AlikeThreadIsFoundBeforeSending(t *testing.T) {
	analyst, peer := connectAs(t, devAnalystKey), connectAs(t, devPeerAPIKey)
	word := endpointName("acc3308")
	id := open2908(t, analyst, map[string]any{"kind": "suggestion", "target_type": "standalone", "body": "Show the " + word + " totals by region"})
	t.Cleanup(func() { analyst.rest(http.MethodDelete, threads3307+id, http.NoBody) })
	if thread3307(t, analyst, "general?q="+word, id) == nil {
		t.Error("General does not list the thread")
	}
	if thread3307(t, analyst, "general/alike?text="+url.QueryEscape("the "+word+" totals"), id) == nil {
		t.Error("the like thread was not found")
	}
	if peer.got(threads3307 + "general?q=" + word)["total"] == nil {
		t.Error("General has no count for another member")
	}
}

func TestIssue3308_AnAnswerWaitsForWhatSomebodyElseWrote(t *testing.T) {
	owner, analyst := connectAs(t, devOwnerAPIKey), connectAs(t, devAnalystKey)
	asset, _ := asset2907(t, owner, "answers")
	share2908(t, owner, asset, devAnalystEmail, "viewer")
	id := open2908(t, analyst, map[string]any{"kind": "question", "target_type": "asset", "asset_id": asset, "body": "Which week?"})
	events := rows(t, owner.got(threads3307+id+"/conversation"), "events")
	read := asString(events[len(events)-1]["id"])
	if status, out := analyst.rest(http.MethodPost, threads3307+id+"/events", jsonBody(t, map[string]any{"event_type": "comment", "body": "The last one."})); status != http.StatusCreated {
		t.Fatalf("writing: %d %v", status, out)
	}
	change := map[string]any{"status": "resolved", "after": read}
	status, out := owner.rest(http.MethodPatch, threads3307+id, jsonBody(t, change))
	if status != http.StatusConflict || asMap(out["event"])["body"] != "The last one." {
		t.Fatalf("closing over an unread message: %d %v", status, out)
	}
	change["after"] = out["newest"]
	status, closed := owner.rest(http.MethodPatch, threads3307+id, jsonBody(t, change))
	if status != http.StatusOK || closed["status"] != "resolved" {
		t.Fatalf("closing after reading it: %d %v", status, closed)
	}
	if status, out := undo3479(owner, closed); status >= http.StatusBadRequest || owner.got(threads3307 + id + "/conversation")["status"] == "resolved" {
		t.Errorf("opening it again: %d %v", status, out)
	}
}

func TestIssue3308_ADeletedMessageComesBack(t *testing.T) {
	owner, analyst := connectAs(t, devOwnerAPIKey), connectAs(t, devAnalystKey)
	asset, _ := asset2907(t, owner, "message")
	share2908(t, owner, asset, devAnalystEmail, "viewer")
	id := open2908(t, analyst, map[string]any{"target_type": "asset", "asset_id": asset, "body": "First"})
	_, said := analyst.rest(http.MethodPost, threads3307+id+"/events", jsonBody(t, map[string]any{"event_type": "comment", "body": "Second"}))
	answers := func() int { return number2588(owner.got(threads3307 + id + "/conversation")["answers"]) }
	before := answers()
	status, gone := analyst.rest(http.MethodDelete, threads3307+id+"/events/"+asString(said["id"]), http.NoBody)
	if status != http.StatusOK || answers() != before-1 {
		t.Fatalf("deleting a message: %d %v", status, gone)
	}
	if status, out := undo3479(analyst, gone); status >= http.StatusBadRequest || answers() != before {
		t.Errorf("restoring it: %d %v", status, out)
	}
}
