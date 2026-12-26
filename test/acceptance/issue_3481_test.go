//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3481: what a rule would change is told before it is saved, by the
// same decision as a call, and a call follows the saved rule.
//
// Wire forms: PATCH /api/v1/admin/personas/{name} and POST .../check take rules as an
// object of four arrays of strings.

func TestIssue3481_TheAnswerBeforeSavingIsWhatACallMeets(t *testing.T) {
	admin := connect(t)
	name := persona3479(t, admin, endpointName("acc-role"))
	path := personas3479 + "/" + name
	allow := map[string]any{"rules": map[string]any{"allow_tools": []string{"platform_info", "search", "trino_*"}, "deny_tools": []string{"trino_execute"}, "allow_connections": []string{"*"}, "deny_connections": []string{}}}
	status, check := admin.based(http.MethodPost, path+"/check", "", allow)
	gains := asJSON(asMap(check["tools"])["gains"])
	if status != http.StatusOK || !strings.Contains(gains, "trino_query") || strings.Contains(gains, "trino_execute") {
		t.Fatalf("what would change: %d %s", status, asJSON(check))
	}
	if status, out := admin.based(http.MethodPatch, path, asString(admin.got(path + "/page")["version"]), allow); status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	// A key with the persona meets the same answer when it calls.
	key := key3486(t, admin, map[string]any{"persona": name})
	caller := connectAs(t, key)
	tools := asJSON(caller.tools())
	if !strings.Contains(tools, "trino_query") || strings.Contains(tools, "trino_execute") {
		t.Errorf("the key's tools: %s", tools)
	}
	bad := map[string]any{"rules": map[string]any{"allow_tools": []string{"[a-"}, "deny_tools": []string{}, "allow_connections": []string{}, "deny_connections": []string{}}}
	if status, out := admin.based(http.MethodPatch, path, "", bad); status != http.StatusBadRequest {
		t.Errorf("a pattern that fits nothing: %d %v", status, out)
	}
}
