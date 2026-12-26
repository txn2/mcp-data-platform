//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3427: the prompts everybody can use.
//
// Wire forms: query strings, and JSON objects of strings and arrays of
// strings. No parameter admits a second form.

// TestIssue3427_TheLibraryIsReadByEverybodyAndChangedByAdministrators.
func TestIssue3427_TheLibraryIsReadByEverybodyAndChangedByAdministrators(t *testing.T) {
	admin, peer := connect(t), connectAs(t, devPeerAPIKey)
	word := nonce("acc3427")
	made := admin.does(http.StatusOK, http.MethodPost, adminPromptsAPI+"/create", "", map[string]any{
		"name": word, "display_name": word, "content": "Read the sales of the week.", "scope": "global",
	})
	id := asString(made["id"])
	admin.promptGone(id)
	list := rows(t, peer.got(promptsAPI+"/list?show=library&f.for=everyone&q="+word), "items")
	if len(list) != 1 || list[0]["library"] != true || list[0]["may_change"] != false || list[0]["status"] != "approved" {
		t.Fatalf("the library shows %v", list)
	}
	out := peer.does(http.StatusOK, http.MethodPost, promptsAPI+"/bulk", "", map[string]any{"action": "delete", "ids": []any{id}})
	if skipped := rows(t, out, "skipped"); len(skipped) != 1 || skipped[0]["id"] != id || asString(skipped[0]["reason"]) == "" {
		t.Errorf("deleting a prompt of the library: %v", out)
	}
	if status, answer := peer.based(http.MethodPatch, promptsAPI+"/"+id, "", map[string]any{"content": "Something else."}); status != http.StatusForbidden {
		t.Errorf("a person changes a prompt of the library: %d %v", status, answer)
	}
	if text := peer.promptText("global-"+word, nil); text != "Read the sales of the week." {
		t.Errorf("an assistant gets %q", text)
	}
}
