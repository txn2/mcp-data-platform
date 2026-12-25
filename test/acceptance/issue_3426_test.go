//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3426: My prompts: find one, keep them in collections, change several.
//
// Wire forms: query strings, and JSON objects of strings and arrays of
// strings. No parameter admits a second form.

// TestIssue3426_MyPromptsHoldsMineAndNobodyElseFindsThem, in the list, in its
// numbers and by the address.
func TestIssue3426_MyPromptsHoldsMineAndNobodyElseFindsThem(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	word := nonce("acc3426")
	made := owner.promptMade(word, "Read the sales of the week.", nil)
	query := promptsAPI + "/list?show=mine&q=" + word
	mine := owner.got(query)
	if list := rows(t, mine, "items"); len(list) != 1 || list[0]["id"] != made["id"] || list[0]["mine"] != true || list[0]["may_change"] != true {
		t.Fatalf("my prompts: %v", list)
	}
	for _, show := range []string{"mine", "library", ""} {
		if out := peer.got(promptsAPI + "/list?show=" + show + "&q=" + word); out["total"] != float64(0) || strings.Contains(asJSON(out["filters"]), devOwnerEmail) {
			t.Errorf("somebody else finds the prompt with show=%q: %v", show, out)
		}
	}
	if status, out := peer.rest(http.MethodGet, promptsAPI+"/"+asString(made["id"])+"/detail", http.NoBody); status != http.StatusNotFound {
		t.Errorf("somebody else opens the prompt: %d %v", status, out)
	}
}

// TestIssue3426_SeveralMoveToACollectionAndBack.
func TestIssue3426_SeveralMoveToACollectionAndBack(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	word := nonce("acc3426c")
	first := owner.promptMade(word+"-a", "One.", nil)
	second := owner.promptMade(word+"-b", "Two.", nil)
	collections := "/api/v1/portal/prompt-collections"
	collection := owner.does(http.StatusCreated, http.MethodPost, collections, "", map[string]any{"name": word})
	id := asString(collection["id"])
	t.Cleanup(func() { owner.rest(http.MethodDelete, collections+"/"+id, http.NoBody) })
	moved := owner.does(http.StatusOK, http.MethodPost, promptsAPI+"/bulk", "", map[string]any{
		"action": "collection", "ids": []any{first["id"], second["id"]}, "args": map[string]any{"collection_id": id},
	})
	inside := promptsAPI + "/list?show=mine&f.collection=" + id
	if out := owner.got(inside); out["total"] != float64(2) {
		t.Fatalf("the collection holds %v prompts, want 2: %v", out["total"], moved)
	}
	owner.undoes(moved)
	if out := owner.got(inside); out["total"] != float64(0) {
		t.Errorf("after the undo the collection holds %v prompts", out["total"])
	}
}
