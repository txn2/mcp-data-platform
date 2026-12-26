//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3407: the run form.
//
// Wire forms: manage_script create takes params as an array of objects, and a schedule its
// args as an object. Both are JSON values only.

// TestIssue3407_ThePatternHasTheAuthorsWords, a refusal uses them, and the
// person is offered the values they gave before.
func TestIssue3407_ThePatternHasTheAuthorsWords(t *testing.T) {
	const words = "An order number is ORD- and 5 digits."
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3407", "def main():\n    \"\"\"Hands back the order.\"\"\"\n    platform.result({\"order\": run.params[\"order\"]})\n", map[string]any{"order": "ORD-10000"},
		map[string]any{"params": []map[string]any{{"name": "order", "type": "string", "required": true, "pattern": "^ORD-[0-9]{5}$", "pattern_help": words}}})
	c.ran(name, "succeeded", map[string]any{"order": "ORD-10048"})
	status, out := c.based(http.MethodPost, automationsAPI+"/"+id+"/runs", "", map[string]any{"params": map[string]any{"order": "10048"}})
	if status < 400 || !strings.Contains(fmt.Sprint(out["detail"]), words) {
		t.Errorf("a wrong number is answered %d %v", status, out)
	}
	used := asJSON(c.got(automationsAPI + "/" + id + "/used-values"))
	if !strings.Contains(used, "ORD-10048") {
		t.Errorf("the values used before are %s", used)
	}
	if other := asJSON(connectAs(t, devPeerAPIKey).got(automationsAPI + "/" + id + "/used-values")); strings.Contains(other, "ORD-10048") {
		t.Errorf("another member is offered the owner's values: %s", other)
	}
}

// TestIssue3407_ARangeFollowsTheRun: the first and the last day of the month
// before the run are values a schedule can have.
func TestIssue3407_ARangeFollowsTheRun(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3407", "def main():\n    \"\"\"Hands back the days.\"\"\"\n    platform.result({\"first\": run.params[\"first\"], \"last\": run.params[\"last\"]})\n",
		map[string]any{"first": "2026-11-01", "last": "2026-11-30"},
		map[string]any{"params": []map[string]any{{"name": "first", "type": "date", "required": true}, {"name": "last", "type": "date", "required": true}}})
	c.starts(id, map[string]any{"kind": "schedule", "cron": "0 6 1 * *", "timezone": "UTC", "args": map[string]any{"first": "${last_month_first}", "last": "${last_month_last}"}})
}
