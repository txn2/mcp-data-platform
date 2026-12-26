//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3324: the editor of a project's page saves its text and its place
// together, from the version it was opened at, and the second of two people is told.
//
// Wire forms: PUT .../pages/{page} takes a JSON object of strings with tags as an array
// of strings, and the version in the If-Match header.

func TestIssue3324_TheSecondEditorIsToldAndNothingIsLost(t *testing.T) {
	w := newWork3259(t, "Editor")
	w.member(t, emailPeer2892, "member")
	above, page := page3323(t, w, "Tills", "", ""), page3323(t, w, "Cards", "Ask for another.", "")
	at := w.path("/pages/" + page)
	status, saved := w.peer.based(http.MethodPut, at, "1", map[string]any{"title": "Cards", "body": "Ask for cash.", "tags": []string{"tills"}, "under": above, "change_summary": "Cash too"})
	if status != http.StatusOK || number2588(saved["version"]) != 2 || saved["parent_page_id"] != above {
		t.Fatalf("saving text and place: %d %v", status, saved)
	}
	status, out := w.lead.based(http.MethodPut, at, "1", map[string]any{"title": "Cards", "body": "Ask twice."})
	if status != http.StatusConflict || out["changed_by"] != emailPeer2892 {
		t.Errorf("the second editor: %d %v", status, out)
	}
	if got := w.lead.got(at); got["body"] != "Ask for cash." {
		t.Errorf("what is stored: %v", got)
	}
	status, out = w.lead.rest(http.MethodPut, at, jsonBody(t, map[string]any{"title": strings.Repeat("a", 201), "body": ""}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "200") {
		t.Errorf("a title of 201 letters: %d %v", status, out)
	}
}
