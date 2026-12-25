//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Acceptance for #3312: a session's page shows its steps, what failed, and what
// was saved from it, to the person whose session it is and to administrators.
//
// Wire forms: GET .../sessions/{id}/page and .../steps take the query alone.

func TestIssue3312_ASessionShowsWhatWasDoneAndSaved(t *testing.T) {
	admin, c, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	if res, _, err := c.callRaw("api_invoke_endpoint", map[string]any{"connection": "no-such-connection", "method": "GET", "path": "/v1/none"}); err != nil || !res.IsError {
		t.Fatalf("a call that fails: %v %v", res, err)
	}
	asset, _ := asset2907(t, c, "session")
	base := "/sessions/" + c.sessionID
	waitFor(t, "the asset and the failed call", func() (bool, string) {
		status, page := c.rest(http.MethodGet, "/api/v1/portal"+base+"/page", http.NoBody)
		if status != http.StatusOK {
			return false, fmt.Sprint(status, page)
		}
		saved := asList(page["saved_assets"])
		return len(saved) == 1 && saved[0]["id"] == asset && number2588(page["failed"]) == 1, fmt.Sprint(page)
	})
	failed := rows(t, c.got("/api/v1/portal"+base+"/steps?f.failed=yes"), "items")
	if len(failed) != 1 || failed[0]["tool"] != "api_invoke_endpoint" || asString(failed[0]["error"]) == "" {
		t.Errorf("the failed step: %s", asJSON(failed))
	}
	admin.got("/api/v1/admin" + base + "/page")
	for _, path := range []string{"/page", "/steps"} {
		if status, out := peer.rest(http.MethodGet, "/api/v1/portal"+base+path, http.NoBody); status != http.StatusNotFound {
			t.Errorf("another person opened %s: %d %v", path, status, out)
		}
	}
}
