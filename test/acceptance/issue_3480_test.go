//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3480: a persona's page changes one part at a time, refuses a part
// changed by somebody else since, takes a change back, and the last administrator stays.
//
// Wire forms: PATCH /api/v1/admin/personas/{name} and POST .../check take JSON objects
// with the version in If-Match; roles is an array of strings.

func TestIssue3480_OnePartChangesAndComesBack(t *testing.T) {
	admin := connect(t)
	path := personas3479 + "/" + persona3479(t, admin, endpointName("acc-role"))
	opened := admin.got(path + "/page")
	about := map[string]any{"about": map[string]any{"display_name": "Renamed 3480", "description": "", "for": "internal"}}
	status, saved := admin.based(http.MethodPatch, path, asString(opened["version"]), about)
	if status != http.StatusOK || saved["display_name"] != "Renamed 3480" || saved["version"] == opened["version"] {
		t.Fatalf("renaming: %d %s", status, asJSON(saved))
	}
	if status, out := admin.based(http.MethodPatch, path, asString(opened["version"]), about); status != http.StatusConflict {
		t.Errorf("saving the page opened before the change: %d %v", status, out)
	}
	if status, out := undo3479(admin, saved); status >= http.StatusBadRequest {
		t.Fatalf("undo: %d %v", status, out)
	}
	if after := admin.got(path + "/page"); after["display_name"] != opened["display_name"] {
		t.Errorf("after undo: %s", asJSON(after["display_name"]))
	}
}

func TestIssue3480_SomebodyStaysAdministrator(t *testing.T) {
	admin := connect(t)
	var name string
	for _, p := range rows(t, admin.got(personas3479+"/list?per_page=200"), "personas") {
		if p["administrator"] == true {
			name = asString(p["name"])
		}
	}
	if status, out := admin.rest(http.MethodDelete, personas3479+"/"+name, http.NoBody); status < http.StatusBadRequest {
		t.Fatalf("the administrators' persona was deleted: %d %v", status, out)
	}
	// The configuration file gives this persona by the role dp_admin too, before
	// any other, so no roles set here leave nobody. Where the file does not, the
	// change is refused (personaapi_realdb_integration_test.go).
	status, check := admin.based(http.MethodPost, personas3479+"/"+name+"/check", "", map[string]any{"roles": []string{endpointName("nobody-has")}})
	if status != http.StatusOK || asString(check["refused"]) != "" || number2588(check["administrators_after"]) == 0 {
		t.Errorf("a role nobody has, beside the one of the configuration file: %d %s", status, asJSON(check))
	}
}
