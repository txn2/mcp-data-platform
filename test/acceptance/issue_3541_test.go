//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3541: when the people a settings page tells cannot be
// loaded, the page says so and offers no Save, so nothing is saved over the
// stored list. What the pages show is the vitest cases of
// ui/src/pages/settings/settingsLoadFailed.test.tsx, which fail each section's
// read; these criteria hold the routes the two pages read to what the pages
// tell a loaded list from a failed one by.
//
// Wire forms: GET /api/v1/admin/settings/script-run-alert and GET
// /api/v1/admin/settings/api-changes take no parameters.

var settings3541 = []string{"/api/v1/admin/settings/script-run-alert", "/api/v1/admin/settings/api-changes"}

// TestIssue3541_AStoredListArrivesAsAValue: an administrator's read answers
// 200 with the recipients present, which is the only answer the form opens on.
func TestIssue3541_AStoredListArrivesAsAValue(t *testing.T) {
	c := connect(t)
	for _, path := range settings3541 {
		status, out := c.rest(http.MethodGet, path, http.NoBody)
		if status != http.StatusOK || out["recipients"] == nil {
			t.Errorf("GET %s: %d %v, want the stored recipients", path, status, out)
		}
	}
}

// TestIssue3541_ARefusedReadIsAnErrorAndNotAnEmptyList: somebody who may not
// read the settings is answered an error naming why, and no list.
func TestIssue3541_ARefusedReadIsAnErrorAndNotAnEmptyList(t *testing.T) {
	c := connectAs(t, devPeerAPIKey)
	for _, path := range settings3541 {
		status, out := c.rest(http.MethodGet, path, http.NoBody)
		if status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("GET %s as an ordinary person: %d %v, want a refusal", path, status, out)
		}
		if _, listed := out["recipients"]; listed {
			t.Errorf("GET %s refused, and still answered a list: %v", path, out)
		}
	}
}
