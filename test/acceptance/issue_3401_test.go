//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Issue #3401: the runs of all automations.
//
// Wire forms: query strings, and a JSON object with an array of ids and a note. No
// parameter admits a second form. handler_set takes kind "watch" as a string.

// TestIssue3401_FailedRunsAreFoundAndMarked together, with one note.
func TestIssue3401_FailedRunsAreFoundAndMarked(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, name := c.automation("acc3401", "def main():\n    \"\"\"Fails on its input.\"\"\"\n    fail(\"no rows to load\")\n", nil, nil)
	first, second := c.ran(name, "failed", nil), c.ran(name, "failed", nil)
	out := c.got(automationsAPI + "/runs/list?f.show=attention&f.automation=" + id)
	if out["total"] != float64(2) {
		t.Fatalf("%v runs need attention, want 2", out["total"])
	}
	row := named(rows(t, out, "items"), "id", second)
	if row == nil || row["result"] != "failed" || under(row, "failure", "message") == "" {
		t.Errorf("the newer run reads %v", row)
	}
	done := c.does(http.StatusOK, http.MethodPost, automationsAPI+"/runs/bulk", "",
		map[string]any{"action": "looked", "ids": []string{first, second}, "args": map[string]any{"note": "The file was empty."}})
	if len(listIn(done["applied"])) != 2 {
		t.Errorf("marking answered %v", done)
	}
	if out := c.got(automationsAPI + "/runs/list?f.show=attention&f.automation=" + id); out["total"] != float64(0) {
		t.Errorf("%v still need attention", out["total"])
	}
}

// failingWatch stops at its fourth line on the call it watches, with a value of
// that call in its error. A draft has no call and passes.
const failingWatch = `def main():
    """Checks the record that a watched call changed."""
    if run.call != None:
        fail("cannot use " + run.call["body"]["marker"])
`

// TestIssue3401_AFailedWatchRun: the owner of the automation learns what kind
// of failure it was and at which line, and an administrator reads the error,
// which can repeat what somebody else sent.
func TestIssue3401_AFailedWatchRun(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	// It exists to fail on a call, which no draft can do.
	name := nonce("acc3401-")
	id, _ := owner.seedPreGate(t, map[string]any{"command": "create", "name": name, "source": failingWatch})["id"].(string)
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	bindHandler(t, admin, name, devOwnerEmail, "watch", map[string]any{"operations": []string{"PUT /v1/echo"}, "users": []string{devPeerEmailAddr}})
	marker := nonce("marker3401-")
	echoPut(t, peer, nonce("t3401-"), map[string]any{"marker": marker})
	awaitWatchRuns(t, admin, name, 1, devOwnerEmail)

	list := automationsAPI + "/runs/list?f.automation=" + id
	failure := func(c *client) (string, map[string]any) {
		items := rows(t, c.got(list), "items")
		if len(items) != 1 || items[0]["result"] != "failed" {
			t.Fatalf("one failed run is listed: %v", items)
		}
		run, _ := items[0]["id"].(string)
		return run, asMap(items[0]["failure"])
	}
	run, read := failure(admin)
	if message, _ := read["message"].(string); !strings.Contains(message, marker) || read["withheld"] == true {
		t.Errorf("an administrator reads the error: %v", read)
	}

	_, told := failure(owner)
	if told["withheld"] != true || told["cause"] != "script" || told["line"] != float64(4) {
		t.Errorf("the owner is told the kind and the line, and that there is more: %v", told)
	}
	if told["message"] != nil {
		t.Errorf("the owner is given the error: %v", told["message"])
	}
	for _, path := range []string{list, automationsAPI + "/" + id + "/runs/list", automationsAPI + "/" + id + "/runs", automationsAPI + "/" + id + "/runs/" + run, automationsAPI + "/runs/" + run} {
		status, out := owner.rest(http.MethodGet, path, http.NoBody)
		if raw, _ := json.Marshal(out); strings.Contains(string(raw), marker) {
			t.Errorf("GET %s (%d) gives the owner what the watched call sent: %s", path, status, raw)
		}
	}
	if out := owner.got(list + "&q=" + q(marker)); out["total"] != float64(0) {
		t.Errorf("a search for the error's words finds the run for its owner: %v", out["total"])
	}
	if out := admin.got(list + "&q=" + q(marker)); out["total"] != float64(1) {
		t.Errorf("a search for the error's words finds nothing for an administrator: %v", out["total"])
	}
}

// TestIssue3401_TheNumbersAreForAdministrators, failed and skipped apart.
func TestIssue3401_TheNumbersAreForAdministrators(t *testing.T) {
	const path = "/api/v1/admin/scripts/runs/numbers?at=24h&tz=UTC"
	out := connect(t).got(path)
	for _, key := range []string{"runs", "failed", "skipped"} {
		if _, ok := under(out, "now", key).(float64); !ok {
			t.Errorf("the numbers have no %s: %v", key, out["now"])
		}
	}
	rows(t, out, "steps")
	onlyAdministrators(t, path)
}
