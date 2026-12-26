//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3373 and #3367's list of what can be added: scripts that are free or
// held by another application are found by the server, and several are added and
// taken out at once.
//
// Wire forms: GET .../candidates/list takes q, f.kind, f.free and sort; POST
// .../parts/bulk takes action (add, remove) as a string, ids as an array of strings and
// args as an object.

func TestIssue3373_SeveralPartsAreFoundAddedAndTakenOut(t *testing.T) {
	c, admin := connect(t), connect(t)
	app, other := app2539(t, c, admin, "parts3373"), app2539(t, c, admin, "other3373")
	stamp := unique1579()
	ids := []string{}
	for _, label := range []string{"a", "b"} {
		made := c.saveScript(map[string]any{
			"command": "create", "name": "acc-3373-" + stamp + "-" + label, "description": "Acceptance #3373.",
			"source": "def main():\n    \"\"\"Does nothing.\"\"\"\n    platform.result(1)\n\ndef test_result():\n    \"\"\"Checks the result.\"\"\"\n    main()\n    assert.eq(testing.outputs().result, 1)\n",
		}, map[string]any{})
		ids = append(ids, "script:"+asString(made["id"]))
	}
	c.application(map[string]any{"command": "add_part", "application": other, "kind": "script", "part_id": ids[1][len("script:"):]})

	base := "/api/v1/portal/applications/" + app
	found := c.got(base + "/candidates/list?q=acc-3373-" + stamp + "&f.kind=script&sort=name")
	items := rows(t, found, "items")
	if len(items) != 2 || items[0]["application"] != nil || items[1]["application"] != other {
		t.Fatalf("what can be added: %s", asJSON(found))
	}
	if free := c.got(base + "/candidates/list?q=acc-3373-" + stamp + "&f.free=yes"); number2588(free["total"]) != 1 {
		t.Errorf("the free ones: %v", free)
	}
	bulk := func(action string) map[string]any {
		status, out := c.rest(http.MethodPost, base+"/parts/bulk", jsonBody(t, map[string]any{"action": action, "ids": ids}))
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", action, status, out)
		}
		return out
	}
	added := bulk("add")
	if skipped := rows(t, added, "skipped"); len(skipped) != 1 || skipped[0]["id"] != ids[1] || asString(skipped[0]["reason"]) == "" {
		t.Errorf("adding both: %s", asJSON(added))
	}
	if parts := rows(t, asMap(c.got(base)["application"]), "parts"); len(parts) != 1 {
		t.Errorf("the parts: %v", parts)
	}
	// The second is the other application's part, so there is nothing of it to
	// take out here.
	removed := bulk("remove")
	if applied, _ := removed["applied"].([]any); len(applied) != 1 || applied[0] != ids[0] {
		t.Errorf("taking both out: %s", asJSON(removed))
	}
	if skipped := rows(t, removed, "skipped"); len(skipped) != 1 || skipped[0]["id"] != ids[1] || skipped[0]["reason"] != "not found or no access" {
		t.Errorf("taking both out: %s", asJSON(removed))
	}
	if parts := rows(t, asMap(c.got(base)["application"]), "parts"); len(parts) != 0 {
		t.Errorf("the parts after they were taken out: %v", parts)
	}
}
