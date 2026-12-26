//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3417: one run, and running it again.
//
// Wire forms: a JSON object with the values as an object and a boolean. No
// parameter admits a second form.

// TestIssue3417_ARunIsRunAgainWithoutItsSecret: its values come back to the
// form, and a secret among them is named, never shown and never repeated.
func TestIssue3417_ARunIsRunAgainWithoutItsSecret(t *testing.T) {
	const secret = "s3cr3t-of-3417"
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3417", "def main():\n    \"\"\"Hands back the region.\"\"\"\n    platform.result({\"region\": run.params[\"region\"], \"set\": len(run.params[\"api_token\"]) > 0})\n",
		map[string]any{"region": "north", "api_token": "example"},
		map[string]any{"params": []map[string]any{{"name": "region", "type": "string", "required": true}, {"name": "api_token", "type": "string", "required": true}}})
	first := c.ran(name, "succeeded", map[string]any{"region": "south", "api_token": secret})
	run := automationsAPI + "/" + id + "/runs/" + first
	for _, path := range []string{run, run + "/again", run + "/more", automationsAPI + "/" + id + "/used-values"} {
		if status, text := c.restText(path); status != http.StatusOK || strings.Contains(text, secret) {
			t.Errorf("%s answers %d and may hold the secret: %.300s", path, status, text)
		}
	}
	again := c.got(run + "/again")
	if under(again, "values", "region") != "south" || !strings.Contains(asJSON(again["enter"]), "api_token") {
		t.Errorf("the values for the form are %v", again)
	}
	if status, out := c.based(http.MethodPost, run+"/again", "", map[string]any{}); status < 400 || !strings.Contains(fmt.Sprint(out["detail"]), "api_token") {
		t.Errorf("run again without the secret: %d %v", status, out)
	}
	next := c.does(http.StatusAccepted, http.MethodPost, run+"/again", "", map[string]any{"values": map[string]any{"region": "south", "api_token": "another"}})
	if text := asJSON(next); text == "" || strings.Contains(text, first) {
		t.Errorf("the new run is %s", text)
	}
	if status, _ := connectAs(t, devPeerAPIKey).rest(http.MethodGet, run+"/again", http.NoBody); status == http.StatusOK {
		t.Error("another member reads the values of a run that is not theirs")
	}
}
