//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Acceptance for #2913: a script set to queue its runs reads its state when a
// run starts, so a run that waited sees what the run ahead of it saved.
//
// Wire forms: manage_script's command, name, source, run_id and state_action
// are strings, exclusive the string "queue", and state a JSON object;
// run_script's name and include_state are strings and wait_seconds a number; a
// form submission is a JSON object. No parameter touched admits a second form.

// counter2913 counts its runs in its state, holding each open for a moment.
func counter2913(t *testing.T, c *client, label string, holdMS int) string {
	t.Helper()
	name := endpointName("acc-2913-" + label)
	c.saveScript(map[string]any{"command": "create", "name": name, "source": fmt.Sprintf(`def main():
    """Counts its runs."""
    platform.call(%q, {"milliseconds": %d})
    platform.save_state({"n": run.state.get("n", 0) + 1})
`, slowTool1986, holdMS)}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if out := c.call("manage_script", map[string]any{"command": "update", "name": name, "exclusive": "queue"}); out["status"] != "updated" {
		t.Fatalf("queueing its runs: %v", out)
	}
	return name
}

func (c *client) queue2913(t *testing.T, name string) string {
	t.Helper()
	id, _ := c.call("run_script", map[string]any{"name": name, "wait_seconds": -1})["run_id"].(string)
	if id == "" {
		t.Fatal("run_script named no run")
	}
	return id
}

func TestIssue2913_AQueuedRunReadsWhatTheRunAheadSaved(t *testing.T) {
	c := connect(t)
	name := counter2913(t, c, "tool", 2000)
	first, second := c.queue2913(t, name), c.queue2913(t, name)
	await1986(t, c, first, "succeeded")
	await1986(t, c, second, "succeeded")
	if state := state2003(c, name); state["n"] != float64(2) {
		t.Errorf("two runs left the state at %v, want 2", state)
	}
	got := c.call("manage_script", map[string]any{"command": "get_run", "run_id": second, "include_state": "full"})
	if read, _ := got["state_read"].(map[string]any); got["state_revision"] != float64(1) || read["n"] != float64(1) {
		t.Errorf("get_run does not report the state read when the run started: %v", got)
	}
}

func TestIssue2913_TwoEventsTogetherBothSave(t *testing.T) {
	c := connect(t)
	form, _ := bindForm(t, c, "acc-2913-form", formFields, map[string]any{"auth_mode": "public"})
	name := counter2913(t, c, "event", 500)
	c.webhookSet(name, "form-"+form)
	t.Cleanup(func() { c.webhookOff(name, "form-"+form) })
	issue2332Submit(t, form, "ana@example.com")
	issue2332Submit(t, form, "bo@example.com")
	for _, r := range issue2332Runs(t, c, name, 2) {
		if r["status"] != "succeeded" {
			t.Errorf("an event's run: %v", r)
		}
	}
	if state := state2003(c, name); state["n"] != float64(2) {
		t.Errorf("two events left the state at %v, want 2", state)
	}
}

func TestIssue2913_AStateSetByHandDuringARunStillConflicts(t *testing.T) {
	c := connect(t)
	name := counter2913(t, c, "hand", 8000)
	id := c.queue2913(t, name)
	await1986(t, c, id, "running")
	scriptID := issue2179ScriptID(t, c, name)
	if status, out := c.rest(http.MethodPut, "/api/v1/portal/scripts/"+scriptID+"/state", jsonBody(t, map[string]any{"state": map[string]any{"n": 40}})); status != http.StatusOK {
		t.Fatalf("setting the state: %d %v", status, out)
	}
	got := await1986(t, c, id, "failed")
	if got["cause"] != "state_conflict" {
		t.Errorf("the run ended with cause %v: %v", got["cause"], got)
	}
	if state := state2003(c, name); state["n"] != float64(40) {
		t.Errorf("the run replaced the state set by hand: %v", state)
	}
}
