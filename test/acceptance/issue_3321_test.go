//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3321: closing an epic moves its open items to another epic in the
// same change, and is refused when more or fewer are open than the person was shown.
//
// Wire forms: PATCH .../work/{ref} takes a JSON object with status and move_open_to as
// strings and open as an integer.

func TestIssue3321_ClosingAnEpicMovesItsOpenWork(t *testing.T) {
	w := newWork3259(t, "Epics")
	epic := func(title string) map[string]any { return w.do(t, "epic_create", map[string]any{"title": title}) }
	from, to := epic("Opening"), epic("After opening")
	refs := []string{}
	for _, title := range []string{"one", "two"} {
		refs = append(refs, asString(w.item(t, map[string]any{"title": title, "epic": from["reference"]})["reference"]))
	}
	closing := func(open int) (int, map[string]any) {
		return w.lead.rest(http.MethodPatch, w.path("/work/"+asString(from["reference"])), jsonBody(t, map[string]any{"status": "closed", "move_open_to": to["reference"], "open": open}))
	}
	if status, out := closing(1); status != http.StatusConflict {
		t.Errorf("closing it when another item was added since: %d %v", status, out)
	}
	if got := w.get(t, w.lead, refs[0]); got["epic"] != from["id"] {
		t.Errorf("a refused change moved an item: %v", got)
	}
	status, out := closing(2)
	closed := asMap(out["epic"])
	moved, _ := closed["moved"].([]any)
	if status != http.StatusOK || closed["status"] != "closed" || len(moved) != 2 {
		t.Fatalf("closing it: %d %v", status, out)
	}
	for _, ref := range refs {
		if got := w.get(t, w.lead, ref); got["epic"] != to["id"] || got["state"] != "backlog" {
			t.Errorf("%s is in the other epic, in the state it had: %v", ref, got)
		}
	}
}
