//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3414: handlers for calls, tried before they are saved.
//
// Wire forms: a handler is a JSON object with strings and arrays of strings, and an answer
// to change a JSON object. No
// parameter admits a second form.

// TestIssue3414_APolicyIsTriedOnPastCalls: what it would do with a call that was
// made, though no handler was saved and nothing was sent.
func TestIssue3414_APolicyIsTriedOnPastCalls(t *testing.T) {
	admin := connect(t)
	trace := handlerNonce("acc3414")
	since := time.Now()
	echoPut(t, admin, trace, map[string]any{"subscribers": []string{"a", "b"}})
	name := handlerNonce("acc-3414")
	saveHandlerScript(t, admin, name, denyPolicy, "decide")
	id := fmt.Sprint(admin.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
	path := "/api/v1/admin/scripts/" + id + "/call-try"
	body := map[string]any{"kind": "policy", "connection": handlerConnection, "operations": []string{}, "approve": true}
	var out map[string]any
	awaited(t, "a past call is found", func() bool {
		out = admin.does(http.StatusOK, http.MethodPost, path, "", body)
		return len(rows(t, out, "calls")) > 0
	})
	for _, call := range rows(t, out, "calls") {
		if call["does"] != "refused" || call["says"] != "Nothing runs on Fridays." {
			t.Errorf("a call reads %v", call)
		}
	}
	if n := fixtureReceived(t, since, trace); n != 1 {
		t.Errorf("the call was sent %d times, want once", n)
	}
	body["approve"] = false
	if out := admin.does(http.StatusOK, http.MethodPost, path, "", body); out["problem"] != "none_approved" {
		t.Errorf("with no approved version it answers %v", out)
	}
	if held := admin.got(automationsAPI + "/" + id + "/handlers"); len(rows(t, held, "handlers")) != 0 {
		t.Error("a try left a handler")
	}
	if status, _ := connectAs(t, devOwnerAPIKey).based(http.MethodPost, path, "", body); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a member tries a policy: %d", status)
	}
}
