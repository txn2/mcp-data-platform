//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3485: a user's page says what they can use and why, and somebody
// without access can use nothing.
//
// Wire forms: GET /api/v1/admin/people/{email}/page and /use take no body; POST
// /access takes no_access as a boolean, with the version in If-Match.

func TestIssue3485_ThePageSaysWhatAPersonCanUseAndWhy(t *testing.T) {
	admin := connect(t)
	name := persona3479(t, admin, endpointName("acc-role"))
	path := personas3479 + "/" + name
	if status, out := admin.based(http.MethodPatch, path, "", map[string]any{"rules": map[string]any{
		"allow_tools": []string{"trino_query"}, "deny_tools": []string{}, "allow_connections": []string{"*"}, "deny_connections": []string{},
	}}); status != http.StatusOK {
		t.Fatalf("the persona's rules: %d %v", status, out)
	}
	email := user3484(t, admin, name)
	page := admin.got(people3484 + "/" + email + "/page")
	if asString(page["version"]) == "" || page["place"] == nil || page["owns"] == nil || len(rows(t, page, "addresses")) != 1 {
		t.Errorf("the page: %s", asJSON(page))
	}
	var can map[string]any
	for _, line := range rows(t, admin.got(people3484+"/"+email+"/use"), "tools") {
		if line["name"] == "trino_query" {
			can = line
		}
	}
	if can["can"] != true || !strings.Contains(asJSON(can["by"]), name) {
		t.Errorf("the tool the persona allows: %s", asJSON(can))
	}
	status, ended := admin.based(http.MethodPost, people3484+"/access", asString(page["version"]), map[string]any{"people": []string{email}, "no_access": true})
	if status != http.StatusOK {
		t.Fatalf("ending access: %d %v", status, ended)
	}
	for _, line := range rows(t, admin.got(people3484+"/"+email+"/use"), "tools") {
		if line["can"] == true {
			t.Errorf("without access they still can use %v", line["name"])
		}
	}
	if status, out := undo3479(admin, ended); status >= http.StatusBadRequest {
		t.Errorf("undo: %d %v", status, out)
	}
	if status, _ := admin.rest(http.MethodGet, people3484+"/nobody-3485@example.com/page", http.NoBody); status != http.StatusNotFound {
		t.Errorf("somebody there is not: %d", status)
	}
	onlyAdministrators(t, people3484+"/"+email+"/page", people3484+"/"+email+"/use")
}
