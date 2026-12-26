//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3503: an alert says who it tells and through which persona, and
// its test says who was told.
//
// Wire forms: POST /api/v1/admin/settings/alert-recipients/resolve and
// POST /api/v1/admin/settings/sections/{section}/test take a JSON object: people,
// personas and channels are arrays of strings; the test also takes no body.

func TestIssue3503_WhoIsToldAndThroughWhat(t *testing.T) {
	c := connect(t)
	status, out := c.rest(http.MethodPost, "/api/v1/admin/settings/alert-recipients/resolve", jsonBody(t, map[string]any{
		"people": []string{devOwnerEmail}, "personas": []string{"admin"}, "channels": []string{},
	}))
	if status != http.StatusOK {
		t.Fatalf("resolving the recipients: %d %v", status, out)
	}
	named, member := false, false
	for _, p := range rows(t, out, "told") {
		named = named || (p["email"] == devOwnerEmail && p["named"] == true)
		member = member || strings.Contains(asJSON(p["personas"]), `"admin"`)
	}
	if !named || !member {
		t.Errorf("told does not say who is named and who is told as Administrator: %v", out)
	}
}

func TestIssue3503_ATestSaysWhoWasTold(t *testing.T) {
	c := connect(t)
	const path = "/api/v1/admin/settings/sections/run-failures/test"
	status, out := c.rest(http.MethodPost, path, jsonBody(t, map[string]any{
		"recipients": map[string]any{"people": []string{devOwnerEmail}, "personas": []string{}, "channels": []string{}},
	}))
	if status != http.StatusOK || !strings.Contains(asJSON(out["people"]), devOwnerEmail) {
		t.Fatalf("the test of recipients not saved yet: %d %v", status, out)
	}
	pollUntil(t, "the test in the person's Inbox", channelWait, func() (bool, string) {
		_, inbox := connectAs(t, devOwnerAPIKey).rest(http.MethodGet, "/api/v1/portal/notifications/list", http.NoBody)
		return strings.Contains(asJSON(inbox), "Test: Run failures"), asJSON(inbox)
	})
	if status, out := connectAs(t, devAnalystKey).rest(http.MethodPost, path, http.NoBody); status != http.StatusForbidden {
		t.Errorf("an analyst sent a test: %d %v", status, out)
	}
}
