//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3451: prompts for administrators: requests, and texts that wait.
//
// Wire forms: approve is a boolean, version a number, the rest are strings and
// arrays of strings. No parameter admits a second form.

// TestIssue3451_ARequestIsAnsweredOnceAndItsOwnerReadsWhy.
func TestIssue3451_ARequestIsAnsweredOnceAndItsOwnerReadsWhy(t *testing.T) {
	owner, admin := connectAs(t, devOwnerAPIKey), connect(t)
	made := owner.promptMade(nonce("acc3451"), "Read the sales.", nil)
	id := asString(made["id"])
	owner.does(http.StatusOK, http.MethodPost, promptsAPI+"/"+id+"/offer", "", map[string]any{"scope": "global"})
	decide := adminPromptsAPI + "/" + id + "/decide"
	if status, out := admin.based(http.MethodPost, decide, "", map[string]any{"approve": false}); status != http.StatusBadRequest {
		t.Fatalf("a refusal without a reason: %d %v", status, out)
	}
	admin.does(http.StatusOK, http.MethodPost, decide, "", map[string]any{"approve": false, "reason": "Name the table it reads."})
	if out := owner.got(promptsAPI + "/" + id + "/detail"); under(out, "refusal", "reason") != "Name the table it reads." {
		t.Errorf("the owner reads %v", out["refusal"])
	}
	again := admin.does(http.StatusConflict, http.MethodPost, decide, "", map[string]any{"approve": true})
	if again["type"] != "urn:mcp-data-platform:problem:already-decided" || again["approved"] != false || asString(again["changed_by"]) == "" {
		t.Errorf("the second answer: %v", again)
	}
	onlyAdministrators(t, adminPromptsAPI+"/list", adminPromptsAPI+"/"+id+"/detail")
}

// TestIssue3451_ANewTextWaitsAndTheRestIsInUse: assistants get the old text
// until it is approved.
func TestIssue3451_ANewTextWaitsAndTheRestIsInUse(t *testing.T) {
	admin := connect(t)
	name := nonce("acc3451w")
	made := admin.does(http.StatusOK, http.MethodPost, adminPromptsAPI+"/create", "", map[string]any{"name": name, "display_name": name, "content": "The old text.", "scope": "global"})
	id := asString(made["id"])
	admin.promptGone(id)
	saved := admin.does(http.StatusOK, http.MethodPatch, adminPromptsAPI+"/"+id, asString(made["base_version"]), map[string]any{"content": "The new text.", "description": "Sales of the week"})
	version, waits := saved["pending_version"].(float64)
	if !waits || saved["description"] != "Sales of the week" || saved["content"] != "The old text." {
		t.Fatalf("after the save: %v", saved)
	}
	if text := admin.promptText("global-"+name, nil); text != "The old text." {
		t.Errorf("an assistant gets %q before the approval", text)
	}
	admin.does(http.StatusOK, http.MethodPost, adminPromptsAPI+"/"+id+"/decide", "", map[string]any{"approve": true, "version": version})
	if text := admin.promptText("global-"+name, nil); text != "The new text." {
		t.Errorf("an assistant gets %q after the approval", text)
	}
}
