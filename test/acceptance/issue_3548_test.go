//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Acceptance for #3548: a decision on an insight that the server refuses says
// why, and the review note stays in the drawer. The message and the kept note
// are the vitest case of ui/src/pages/knowledge (InsightDrawer); this
// criterion makes the refusal happen the way it does for two reviewers, one
// deciding after the other, and holds the answer to carrying the reason the
// drawer shows.
//
// Wire forms: PUT /api/v1/admin/knowledge/insights/{id}/status takes a JSON
// object of status and review_notes strings.

func TestIssue3548_ARefusedDecisionCarriesItsReasonAndChangesNothing(t *testing.T) {
	c := connect(t)
	id := capture3022(t, c, "Acceptance 3548: store 12 closes early on Sundays "+time.Now().Format(time.RFC3339Nano)+".")
	path := "/api/v1/admin/knowledge/insights/" + id
	decide := func(status, note string) (int, map[string]any) {
		return c.rest(http.MethodPut, path+"/status", jsonBody(t, map[string]any{"status": status, "review_notes": note}))
	}
	if status, out := decide("rejected", "Not so since May."); status != http.StatusOK {
		t.Fatalf("the first decision: %d %v", status, out)
	}
	status, out := decide("approved", "Confirmed with the store.")
	if status != http.StatusConflict || asString(out["detail"]) == "" {
		t.Errorf("the second decision answered %d %v, want a refusal with its reason", status, out)
	}
	if _, row := c.rest(http.MethodGet, path, http.NoBody); row["status"] != "rejected" || row["review_notes"] != "Not so since May." {
		t.Errorf("the refused decision changed the insight: %v", row)
	}
}
