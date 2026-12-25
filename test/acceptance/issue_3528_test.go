//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3528: a person with several personas gets the most generous of their
// draft limits.
//
// Wire forms: PUT /api/v1/admin/settings/personas takes combine as a string and
// PUT .../draft-limits personas as an array of objects; run_draft takes timeout_seconds as a number.

func TestIssue3528_TheMostGenerousLimitHolds(t *testing.T) {
	admin := connect(t)
	name := "acc-3528-" + unique1579()
	status, out := admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{
		"name": name, "roles": []any{"inventory_analyst", roleOfCollaborator3528(t, admin)}, "description": "Acceptance #3528",
	}))
	key := asString(out["key"])
	if key == "" {
		t.Fatalf("creating the key answered %d %v", status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	t.Cleanup(func() { setLimits3246(t, admin, []map[string]any{}) })
	const combining = "/api/v1/admin/settings/personas"
	before := asString(admin.got(combining)["combine"])
	t.Cleanup(func() { admin.rest(http.MethodPut, combining, jsonBody(t, map[string]any{"combine": before})) })
	if status, out := admin.rest(http.MethodPut, combining, jsonBody(t, map[string]any{"combine": "all"})); status != http.StatusOK {
		t.Fatalf("letting several personas add up: %d %v", status, out)
	}
	c := connectAs(t, key)
	source := "def main():\n    \"\"\"Answers.\"\"\"\n    platform.result({\"ok\": True})\n"
	// Whichever of the two counts first, the larger limit holds.
	for _, limits := range [][]map[string]any{
		{{"persona": "collaborator", "seconds": 300}},
		{{"persona": "inventory-analyst", "seconds": 300}},
	} {
		setLimits3246(t, admin, limits)
		pollUntil(t, "the larger limit to hold", channelWait, func() (bool, string) {
			got := c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source, "timeout_seconds": 240})
			return !strings.Contains(asJSON(got["timeout_note"]), "lowered"), asJSON(got)
		})
	}
}

// roleOfCollaborator3528 is a role that gives the persona collaborator.
func roleOfCollaborator3528(t *testing.T, admin *client) string {
	t.Helper()
	roles, _ := admin.got("/api/v1/admin/personas/collaborator")["roles"].([]any)
	if len(roles) == 0 {
		t.Fatal("the persona collaborator has no role")
	}
	return asString(roles[0])
}
