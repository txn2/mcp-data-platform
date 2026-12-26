//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3411: publishing an endpoint or a form.
//
// Wire forms: a handler is a JSON object with strings, numbers and arrays of strings. No
// parameter admits a second form.

// TestIssue3411_AnAddressIsCheckedWhileItIsTyped, and a lower limit for all is
// saved for one caller too.
func TestIssue3411_AnAddressIsCheckedWhileItIsTyped(t *testing.T) {
	admin := connect(t)
	name := publicEndpoint(t, admin, "acc-3411")
	bindEndpoint(t, admin, name, "", map[string]any{"endpoint": name, "auth_mode": "authenticated", "callers": []string{"*"}, "rate_limit": 60})
	if held := admin.endpointOf(name, ""); held["caller_rate_limit"] != float64(60) {
		t.Errorf("the limit for one caller is %v, want 60", held["caller_rate_limit"])
	}
	const path = "/api/v1/portal/endpoints/name-available?name="
	if out := admin.got(path + name); out["available"] != false || out["reason"] == "" {
		t.Errorf("a taken address reads %v", out)
	}
	if out := admin.got(path + name + "-free"); out["available"] != true {
		t.Errorf("a free address reads %v", out)
	}
	if out := admin.got(path + q("not an address")); out["available"] != false {
		t.Errorf("an impossible address reads %v", out)
	}
}

// TestIssue3411_ACallerHasToExist: a key nobody has is refused, and the owner
// chooses from the personas and keys there are.
func TestIssue3411_ACallerHasToExist(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	name := publicEndpoint(t, admin, "acc-3411")
	if _, text := endpointSet(t, admin, name, "", map[string]any{"auth_mode": "authenticated", "callers": []string{"api_key:no-such-key"}}); text == "" {
		t.Error("a key that does not exist was saved as a caller")
	}
	id, _ := owner.automation("acc3411", regionReport, nil, nil)
	if list := rows(t, owner.got(automationsAPI+"/"+id+"/principals?f.kind=persona"), "items"); len(list) == 0 {
		t.Error("the owner is offered no persona")
	}
	if status, _ := connectAs(t, devPeerAPIKey).based(http.MethodGet, automationsAPI+"/"+id+"/principals", "", nil); status == http.StatusOK {
		t.Error("another member reads the names of keys through this automation")
	}
}

// TestIssue3411_OpeningAFormApprovesTheVersionRead: an administrator's save of
// a form for everyone approves the version it names, and answers which. When a
// newer one was saved since, nothing is saved and nothing approved.
func TestIssue3411_OpeningAFormApprovesTheVersionRead(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	name := issue2494Save(t, owner, "acc-3411-form")
	id, _ := owner.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
	form := func(version int) map[string]any {
		return map[string]any{"kind": "endpoint", "endpoint": name, "auth_mode": "public", "methods": []string{"GET", "POST"}, "connection": formsConn, "version": version}
	}
	issue2494Edit(t, owner, name, 2)

	refused := admin.does(http.StatusConflict, http.MethodPost, automationsAPI+"/"+id+"/handlers", "", form(1))
	if refused["type"] != "urn:mcp-data-platform:problem:newer-version" || refused["latest_version"] != float64(2) {
		t.Errorf("approving a version that is not the newest reads %v", refused)
	}
	if out := admin.got(automationsAPI + "/" + id + "/handlers"); len(rows(t, out, "handlers")) != 0 {
		t.Errorf("the refused save left a handler: %v", out["handlers"])
	}

	saved := admin.does(http.StatusCreated, http.MethodPost, automationsAPI+"/"+id+"/handlers", "", form(2))
	if saved["approved_version"] != float64(2) {
		t.Errorf("the save says it approved %v, want 2", saved["approved_version"])
	}
	if got := endpointRequest(t, admin.base, http.MethodGet, "/endpoints/"+name, nil, ""); got.status != http.StatusOK {
		t.Errorf("the form answers everybody %d %s", got.status, got.body)
	}
	issue2494Edit(t, owner, name, 3)
	handler, _ := saved["handler"].(string)
	changed := admin.does(http.StatusOK, http.MethodPut, handlersAPI+"/"+handler, "", map[string]any{"rate_limit": 30})
	if changed["approved_version"] != nil {
		t.Errorf("a save that names no version approved %v", changed["approved_version"])
	}
}
