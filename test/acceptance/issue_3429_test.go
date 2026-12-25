//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3429: a new prompt, and changing one. Values are {{name}}.
//
// Wire forms: arguments is an array of {name, description, required}, tags an
// array of strings, the rest are strings. No parameter admits a second form.

// TestIssue3429_AnAssistantGetsTheTextWithItsValues: only a value of the prompt
// in two braces is filled in.
func TestIssue3429_AnAssistantGetsTheTextWithItsValues(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	name := nonce("acc3429")
	owner.promptMade(name, "Read {{store}}. Leave {store} and {{other}} as they are.", storeValue())
	if text := owner.promptText("personal-"+name, map[string]string{"store": "Harbor Street"}); text != "Read Harbor Street. Leave {store} and {{other}} as they are." {
		t.Errorf("an assistant gets %q", text)
	}
}

// TestIssue3429_ASaveFromAnOldPageIsToldWhoSaved and replaces nothing.
func TestIssue3429_ASaveFromAnOldPageIsToldWhoSaved(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	made := owner.promptMade(nonce("acc3429s"), "Read {{store}}.", storeValue())
	path, opened := promptsAPI+"/"+asString(made["id"]), asString(made["base_version"])
	saved := owner.does(http.StatusOK, http.MethodPatch, path, opened, map[string]any{"description": "The first save."})
	refused := owner.does(http.StatusConflict, http.MethodPatch, path, opened, map[string]any{"description": "The second save."})
	if refused["type"] != "urn:mcp-data-platform:problem:changed-since" || refused["changed_by"] != devOwnerEmail || refused["changed_at"] == nil {
		t.Errorf("the refusal says %v", refused)
	}
	if now := owner.got(path + "/detail"); now["description"] != "The first save." || now["base_version"] != saved["base_version"] {
		t.Errorf("the prompt has %v", now["description"])
	}
}

// TestIssue3429_ATakenNameIsToldBeforeAndAtTheSave, in the same words.
func TestIssue3429_ATakenNameIsToldBeforeAndAtTheSave(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	name := nonce("acc3429n")
	owner.promptMade(name, "One.", nil)
	before := owner.got(promptsAPI + "/name-available?name=" + name)
	if before["available"] != false || asString(before["reason"]) == "" {
		t.Fatalf("the taken name: %v", before)
	}
	_, refused := owner.based(http.MethodPost, promptsAPI+"/create", "", map[string]any{"name": name, "display_name": "Another", "content": "Two."})
	says(t, refused, asString(before["reason"]))
	if other := peer.got(promptsAPI + "/name-available?name=" + name); other["available"] != true {
		t.Errorf("somebody else learns of the prompt by its name: %v", other)
	}
}
