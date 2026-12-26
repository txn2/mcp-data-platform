//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Issue #3614: the call history shows how an export that went on in the
// background ended, and a session's failed calls count one that failed.
//
// Wire forms: api_export takes async as a boolean; the lists take their
// filters in the query. No parameter used here admits a second form.

// TestIssue3614_AFailedBackgroundExportIsAFailedCall: the service answers
// the first page with 500 after the call was handed over. The call, its page, the
// session's calls and the session's number of failed calls all say it failed.
func TestIssue3614_AFailedBackgroundExportIsAFailedCall(t *testing.T) {
	c := connect(t)
	started := c.call("api_export", map[string]any{
		"connection": apiTestConnection, "method": "GET", "path": "/v1/status/500",
		"name": nonce("acc3614") + ".json", "async": true, "paginate": map[string]any{"items": "items"},
		"purpose": "Acceptance #3614: an export that fails in the background.",
	})
	if started["status"] != "running" {
		t.Fatalf("the export did not go on in the background: %v", started)
	}

	call := export3614(t, c, func(call map[string]any) bool { return call["success"] == false })
	if asString(call["error_message"]) == "" {
		t.Errorf("the call does not say why it failed: %v", call)
	}
	calls := listOf(c.got("/api/v1/portal/sessions/"+c.sessionID), "timeline")
	if row := named(calls, "tool_name", "api_export"); row == nil || row["success"] != false {
		t.Errorf("the session's own calls say %v", row)
	}
	if failed := failed3614(t, c); failed != 1 {
		t.Errorf("the session has %v failed calls, want 1", failed)
	}
}

// TestIssue3614_AFinishedBackgroundExportIsNoFailure: one that succeeds is a
// call with the time the whole export took, and no failed one.
func TestIssue3614_AFinishedBackgroundExportIsNoFailure(t *testing.T) {
	c := connect(t)
	started := c.call("api_export", map[string]any{
		"connection": apiTestConnection, "method": "GET", "path": "/v1/pagination/cursor",
		"name": nonce("acc3614") + ".json", "async": true,
		"paginate": map[string]any{"items": "items", "cursor_param": "cursor"},
		"purpose":  "Acceptance #3614: an export that ends well in the background.",
	})
	key := asString(started["idempotency_key"])
	if started["status"] != "running" || key == "" {
		t.Fatalf("the export did not go on in the background: %v", started)
	}
	issue2212Await(t, c, "api_export", map[string]any{
		"connection": apiTestConnection, "method": "GET", "path": "/v1/pagination/cursor", "name": "read again",
		"purpose": "Acceptance #3614: reading the export again.",
	}, key)
	if call := export3614(t, c, func(map[string]any) bool { return true }); call["success"] != true {
		t.Errorf("the call says %v", call)
	}
	if failed := failed3614(t, c); failed != 0 {
		t.Errorf("the session has %v failed calls, want none", failed)
	}
}

// export3614 is the first api_export of this session in the call history, once
// done says it is as it should be.
func export3614(t *testing.T, c *client, done func(map[string]any) bool) map[string]any {
	t.Helper()
	var last map[string]any
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(recordRetryPause) {
		for _, raw := range c.list("/api/v1/portal/calls?per_page=50&session_id=" + c.sessionID) {
			if call, _ := raw.(map[string]any); call["tool_name"] == "api_export" {
				last = call
			}
		}
		if last != nil && done(last) {
			return last
		}
	}
	t.Fatalf("the call history still says %v", last)
	return nil
}

// failed3614 is how many failed calls the list of sessions gives this session.
func failed3614(t *testing.T, c *client) float64 {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/sessions/list?q="+c.sessionID, http.NoBody)
	row := named(listOf(out, "items"), "id", c.sessionID)
	if status != http.StatusOK || row == nil {
		t.Fatalf("the list of sessions: %d %v", status, out)
	}
	failed, _ := row["failed"].(float64)
	return failed
}
