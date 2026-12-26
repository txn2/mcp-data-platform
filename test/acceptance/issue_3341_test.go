//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3341: what a person's assistant remembers about them.
//
// Wire forms: a correction is strings and the bulk action an array of ids; no
// parameter admits a second form.

// TestIssue3341_AMemoryIsCorrectedForgottenRememberedAndDeleted, and is never
// shown to somebody else.
func TestIssue3341_AMemoryIsCorrectedForgottenRememberedAndDeleted(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3341")
	id := captureMemory1625(t, c, "I want charts of "+word+" with numbers.", "personal_preference", nil)
	row := named(rows(t, c.got(memoryAPI+"/list?q="+word), "items"), "id", id)
	if row == nil || row["status"] != "in_use" || row["kind"] != "personal_preference" {
		t.Fatalf("in the list: %v", row)
	}
	peer := connectAs(t, devPeerAPIKey)
	if number(t, peer.got(memoryAPI+"/list?q="+word), "total") != 0 {
		t.Error("another person finds it")
	}
	says(t, peer.does(http.StatusNotFound, http.MethodGet, memoryAPI+"/"+id, "", nil), "This memory was deleted or you do not have access to it.")

	says(t, c.does(http.StatusBadRequest, http.MethodPut, memoryAPI+"/"+id, "", map[string]any{"text": "Short"}), "Enter at least 10 characters")
	fixed := c.does(http.StatusOK, http.MethodPut, memoryAPI+"/"+id, asString(row["version"]), map[string]any{"text": "I want charts of " + word + " without numbers."})
	c.does(http.StatusConflict, http.MethodPut, memoryAPI+"/"+id, asString(row["version"]), map[string]any{"text": "A second window says otherwise."})
	c.undoes(fixed)

	c.does(http.StatusConflict, http.MethodDelete, memoryAPI+"/"+id, "", nil)
	gone := c.does(http.StatusOK, http.MethodPost, memoryAPI+"/bulk", "", map[string]any{"action": "forget", "ids": []any{id}})
	if applied, _ := gone["applied"].([]any); len(applied) != 1 {
		t.Fatalf("forgetting it: %v", gone)
	}
	if back := c.does(http.StatusOK, http.MethodPost, memoryAPI+"/"+id+"/remember", "", nil); back["status"] != "in_use" {
		t.Errorf("remembered again: %v", back)
	}
	c.does(http.StatusOK, http.MethodPost, memoryAPI+"/"+id+"/forget", "", nil)
	c.does(http.StatusNoContent, http.MethodDelete, memoryAPI+"/"+id, "", nil)
	c.does(http.StatusNotFound, http.MethodGet, memoryAPI+"/"+id, "", nil)
}

// TestIssue3341_AnAssistantListsThePersonsOwn: memory_manage list answers the
// caller's own memories to a member, and everybody's to an administrator.
func TestIssue3341_AnAssistantListsThePersonsOwn(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3341own")
	captureMemory1625(t, c, "I want charts of "+word+" with numbers.", "personal_preference", nil)
	list := map[string]any{"command": "list", "limit": 100}
	if got := asJSON(c.call("memory_manage", list)); !strings.Contains(got, word) {
		t.Error("the author does not find it")
	}
	if got := asJSON(connect(t).call("memory_manage", list)); !strings.Contains(got, word) {
		t.Error("an administrator does not find it")
	}
	if got := asJSON(connectAs(t, devPeerAPIKey).call("memory_manage", list)); strings.Contains(got, word) {
		t.Error("another member finds it")
	}
}
