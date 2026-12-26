//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3522: the automations that cannot be chosen for site addresses are
// listed with the reason, and an approval is of the version whose code was read.
//
// Wire forms: GET /api/v1/admin/integrations/{operation}/scripts takes search as a
// string; PUT /api/v1/admin/integrations/{operation} takes version as a number.

func TestIssue3522_AutomationsThatDoNotFitSayWhy(t *testing.T) {
	c := connect(t)
	name := "acc-3522-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3522: not written for site addresses.",
		"source": "def main():\n    \"\"\"Answers.\"\"\"\n    platform.result({\"ok\": True})\n",
	}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	out := c.got("/api/v1/admin/integrations/site_routing/scripts?search=" + name)
	not := rows(t, out, "not_fitting")
	if len(not) != 1 || not[0]["name"] != name || not[0]["kind"] != "not_written" || not[0]["reason"] != "It is not written for site addresses." {
		t.Errorf("the automation is not listed with the reason: %v", out)
	}
	for _, op := range rows(t, c.got("/api/v1/admin/integrations"), "integrations") {
		if op["binding"] != nil && float64(len(rows(t, op, "items"))) < op["total"].(float64) {
			t.Errorf("the page gets %d of %v addresses", len(rows(t, op, "items")), op["total"])
		}
	}
}

func TestIssue3522_AnApprovalIsOfTheVersionThatWasRead(t *testing.T) {
	clear2659(t)
	c, id, name := routeScript2659(t)
	issue1904Exec(t, issue1904DB(t), `UPDATE scripts SET version = 2 WHERE id = $1`, id)
	issue1904Exec(t, issue1904DB(t), `INSERT INTO script_versions (script_id, version, display_name, description, category, source_code, params, tags, author, status)
		SELECT script_id, 2, display_name, description, category, source_code, params, tags, author, status FROM script_versions WHERE script_id = $1 AND version = 1`, id)
	path := adminIntegrations2659 + "/" + op2659
	choose := func(more map[string]any) (int, map[string]any) {
		in := map[string]any{"script_id": id, "interval_seconds": 900, "approve": true}
		for k, v := range more {
			in[k] = v
		}
		return c.rest(http.MethodPut, path, jsonBody(t, in))
	}
	if status, out := choose(map[string]any{"version": 1}); status != http.StatusConflict || out["version"] != float64(1) || out["latest_version"] != float64(2) {
		t.Errorf("approving version 1 of %s, which has version 2 now: %d %v", name, status, out)
	}
	if status, out := choose(nil); status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "needs the version") {
		t.Errorf("approving without naming a version: %d %v", status, out)
	}
	if overview2659(t)["binding"] != nil {
		t.Error("a refused approval chose the automation")
	}
	t.Cleanup(func() { clear2659(t) })
	if status, out := choose(map[string]any{"version": 2}); status != http.StatusOK {
		t.Errorf("approving the version that was read: %d %v", status, out)
	}
	if running := overview2659(t)["running_version"]; running != float64(2) {
		t.Errorf("version %v runs", running)
	}
}
