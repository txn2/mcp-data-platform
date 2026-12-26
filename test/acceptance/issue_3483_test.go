//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3483: what a persona may do in the portal is saved as one part, and
// the page says what else names the persona.
//
// Wire forms: PATCH /api/v1/admin/personas/{name} takes portal as an object of words
// and two booleans; GET .../removal and /compare take no body.

func TestIssue3483_PortalAccessIsOnePart(t *testing.T) {
	admin := connect(t)
	name := persona3479(t, admin, endpointName("acc-role"))
	path := personas3479 + "/" + name
	opened := admin.got(path + "/page")
	part := asMap(asMap(opened["persona"])["portal"])
	part["assets"] = "shared"
	status, saved := admin.based(http.MethodPatch, path, asString(opened["version"]), map[string]any{"portal": map[string]any{"portal": part, "sharing": false, "messages": false}})
	if status != http.StatusOK || asMap(asMap(saved["persona"])["portal"])["assets"] != "shared" {
		t.Fatalf("saving portal access: %d %s", status, asJSON(saved))
	}
	key3486(t, admin, map[string]any{"persona": name})
	if refs := asMap(admin.got(path + "/removal")["references"]); refs["api_keys"] == nil {
		t.Errorf("what names the persona: %s", asJSON(refs))
	}
	both := admin.got(personas3479 + "/compare?a=" + name + "&b=inventory-analyst")
	if asMap(both["a"])["name"] != name || asMap(both["b"])["name"] != "inventory-analyst" {
		t.Errorf("the comparison: %s", asJSON(both))
	}
	admin.got("/api/v1/admin/resources/folder-grants?persona=" + name)
	onlyAdministrators(t, path+"/page", path+"/removal", path+"/members", personas3479+"/compare?a="+name+"&b=inventory-analyst")
}
