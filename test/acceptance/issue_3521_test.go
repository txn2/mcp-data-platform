//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3521: a bot check is tried before it is saved.
//
// Wire forms: POST /api/v1/admin/settings/bot-checks/try takes a JSON object with
// difficulty as a number.

func TestIssue3521_AProofOfWorkIsTriedBeforeASave(t *testing.T) {
	const path = "/api/v1/admin/settings/bot-checks/try"
	c := connect(t)
	before := c.got("/api/v1/admin/bot-checks")
	status, out := c.rest(http.MethodPost, path, jsonBody(t, map[string]any{"provider": "pow", "difficulty": 12}))
	if status != http.StatusOK || asMap(out["challenge"]) == nil {
		t.Errorf("trying the proof of work: %d %v", status, out)
	}
	if after := c.got("/api/v1/admin/bot-checks"); asJSON(after) != asJSON(before) {
		t.Errorf("a try changed the bot checks: %v, then %v", before, after)
	}
	if status, _ := connectAs(t, devAnalystKey).rest(http.MethodPost, path, jsonBody(t, map[string]any{"provider": "pow", "difficulty": 12})); status != http.StatusForbidden {
		t.Errorf("an analyst's try answered %d", status)
	}
}
