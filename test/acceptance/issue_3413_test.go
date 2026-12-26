//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3413: the data event form.
//
// Wire forms: query strings; a handler is a JSON object with a string and an array of
// strings. No
// parameter admits a second form.

// TestIssue3413_AFileIsFoundByItsReference by its owner, and one that is not
// theirs answers like one that is not there.
func TestIssue3413_AFileIsFoundByItsReference(t *testing.T) {
	c, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	name := "Prices " + nonce("acc3413")
	asset := c.call("save_asset", map[string]any{"name": name, "content": "a,b\n1,2\n", "content_type": "text/csv", "description": "Prices for an acceptance run."})
	id, _ := asset["asset_id"].(string)
	if id == "" {
		t.Fatalf("the file was not saved: %v", asset)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal/assets/"+id, http.NoBody) })
	script, _ := c.automation("acc3413", "def main():\n    \"\"\"Takes a version.\"\"\"\n    platform.result({\"data\": run.data != None})\n", nil, nil)
	path := automationsAPI + "/" + script + "/handler-file?ref="
	if f := c.got(path + "mcp:asset:" + id); f["name"] != name || f["version"] != float64(1) {
		t.Errorf("the reference finds %v", f)
	}
	theirs, _ := peer.automation("acc3413", regionReport, nil, nil)
	for _, ref := range []string{"mcp:asset:" + id, "mcp:asset:nothing"} {
		if status, out := peer.rest(http.MethodGet, automationsAPI+"/"+theirs+"/handler-file?ref="+ref, http.NoBody); status != http.StatusNotFound {
			t.Errorf("%s answers another member %d %v", ref, status, out)
		}
	}
	h := c.starts(script, map[string]any{"kind": "data", "file": "mcp:asset:" + id})
	if under(h, "file_now", "owner") == nil || under(h, "file_now", "version") != float64(1) {
		t.Errorf("the data event reads %v", h)
	}
	if out := c.got(automationsAPI + "/" + script + "/handlers"); out["asks_approval"] != "no" {
		t.Errorf("the code is said to ask for an approval: %v", out["asks_approval"])
	}
}
