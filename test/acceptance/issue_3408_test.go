//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3408: Flow.
//
// Wire forms: addresses only. No
// parameter admits a second form.

// TestIssue3408_StepsHavePlainNames, and a failed run says at which one it
// stopped.
func TestIssue3408_StepsHavePlainNames(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3408", "def main():\n    \"\"\"Lists the connections.\"\"\"\n    platform.call(\"list_connections\", {})\n    fail(\"stopped here\")\n", nil, nil)
	run := c.ran(name, "failed", nil)
	graph := c.got(automationsAPI + "/" + id + "/versions/1/graph")
	names, _ := graph["step_names"].(map[string]any)
	if len(names) == 0 {
		t.Fatalf("the steps have no names: %v", graph)
	}
	for step, words := range names {
		if under(asMap(words), "name") == "" {
			t.Errorf("step %s has no name", step)
		}
	}
	flow := c.got(automationsAPI + "/" + id + "/runs/" + run + "/flow")
	if flow["structure_failed"] == nil || flow["step_names"] == nil {
		t.Errorf("the run does not say where it failed: %v", flow)
	}
}
