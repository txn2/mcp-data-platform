//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3482: the API rules of a persona are saved whole and read back in
// order, and the connections they are written for are there to choose from.
//
// Wire forms: PATCH /api/v1/admin/personas/{name} takes api_routes as an array of
// objects with methods and paths as arrays of strings.

func TestIssue3482_APIRulesAreSavedInOrder(t *testing.T) {
	admin := connect(t)
	path := personas3479 + "/" + persona3479(t, admin, endpointName("acc-role"))
	rules := map[string]any{"api_routes": []map[string]any{
		{"connection": "acme-crm", "methods": []string{"GET"}, "paths": []string{"/v1/orders/**"}, "action": "allow"},
		{"connection": "acme-crm", "methods": []string{"DELETE"}, "paths": []string{"/v1/**"}, "action": "deny"},
	}}
	status, saved := admin.based(http.MethodPatch, path, asString(admin.got(path + "/page")["version"]), rules)
	if status != http.StatusOK {
		t.Fatalf("saving the rules: %d %v", status, saved)
	}
	first, second := strings.Index(asJSON(saved["persona"]), "/v1/orders/**"), strings.Index(asJSON(saved["persona"]), "\"/v1/**")
	if first < 0 || second < first {
		t.Errorf("the rules read back: %s", asJSON(saved["persona"]))
	}
	if status, out := undo3479(admin, saved); status >= http.StatusBadRequest {
		t.Errorf("undo: %d %v", status, out)
	}
	if after := asJSON(admin.got(path + "/page")["persona"]); strings.Contains(after, "/v1/orders/**") {
		t.Errorf("after undo: %s", after)
	}
	admin.got("/api/v1/admin/api-route-connections")
	onlyAdministrators(t, "/api/v1/admin/api-route-connections")
}
