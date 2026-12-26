//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3170: a failed run can be marked as looked at, with a note,
// by whoever may change its script. The run says who, when and what they
// found; the script leaves the failing automations and its next failed run is
// a new failure; somebody who cannot change the script is refused and reads
// who and when, never the note; and help describes the state. The page's
// button, tag and note box are held by the portal's own tests
// (ui/src/pages/automations), over the route these criteria call.
//
// Wire forms: manage_script mark_looked_at takes command, run_id and note as
// JSON strings, and PUT /api/v1/portal/scripts/{id}/runs/{runID}/looked one
// JSON object holding note as a string. No parameter admits a second form.

// note3170 is markup, so a page or an answer that rendered it would show.
const note3170 = "The input was <b>empty</b>. Load the region file first."

// failing3170 saves an automation of owner's that fails, runs it and returns
// its name, its id and the failed run's.
func failing3170(t *testing.T, owner *client) (name, scriptID, runID string) {
	t.Helper()
	name = "acc-3170-" + unique1579()
	owner.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3170: an automation that fails.",
		"source": "def main():\n    \"\"\"Fails on its input.\"\"\"\n    fail(\"no rows to load\")\n",
	}, nil)
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	scriptID, _ = owner.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
	return name, scriptID, failAgain3170(t, owner, name)
}

func failAgain3170(t *testing.T, owner *client, name string) string {
	t.Helper()
	run := owner.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if run["status"] != "failed" {
		t.Fatalf("the run did not fail: %v", run)
	}
	id, _ := run["run_id"].(string)
	return id
}

func runPath3170(scriptID, runID string) string {
	return "/api/v1/portal/scripts/" + scriptID + "/runs/" + runID
}

// lastRun3170 is the newest run the automations listing shows for the script.
func lastRun3170(t *testing.T, c *client, name string) map[string]any {
	t.Helper()
	status, page := c.rest(http.MethodGet, "/api/v1/portal/scripts?scope=mine&search="+name, http.NoBody)
	rows := asList(page["data"])
	if status != http.StatusOK || len(rows) != 1 {
		t.Fatalf("the listing answered %d with %d rows for %s", status, len(rows), name)
	}
	last := asMap(rows[0]["last_run"])
	last["failing_count"] = page["failing"]
	return last
}

// Criteria 1 and 3: mark_looked_at records the note, get_run shows who, when
// and it; the automation leaves the briefing and the listing's failing count;
// a new failed run of it is a new failure, counted from one.
func TestIssue3170_AnExaminedFailureLeavesTheFailingOnesAndANewOneReturns(t *testing.T) {
	owner := connectAtFor(t, baseURL(), devOwnerAPIKey, 5*time.Minute)
	name, _, first := failing3170(t, owner)
	failAgain3170(t, owner, name)
	latest := failAgain3170(t, owner, name)

	owner.call("manage_script", map[string]any{"command": "mark_looked_at", "run_id": first, "note": "The oldest of three."})
	if entry := issue1934Failing(connectAs(t, devOwnerAPIKey).info, name); entry == nil || entry["consecutive_failures"] != float64(2) {
		t.Errorf("looking at an older run left the newer failures standing as %v, want 2", entry)
	}
	if last := lastRun3170(t, owner, name); last["failing_count"] != float64(1) {
		t.Errorf("the listing counts %v failing before the newest run is looked at, want 1", last["failing_count"])
	}

	marked := owner.call("manage_script", map[string]any{"command": "mark_looked_at", "run_id": latest, "note": note3170})
	got := owner.call("manage_script", map[string]any{"command": "get_run", "run_id": latest})
	for what, run := range map[string]map[string]any{"mark_looked_at": marked, "get_run": got} {
		if run["looked_note"] != note3170 || run["looked_by"] != "asset.owner@example.com" {
			t.Errorf("%s does not say who looked and what they found: %v", what, run)
		}
		raw, _ := run["looked_at"].(string)
		if at, err := time.Parse(time.RFC3339Nano, raw); err != nil || time.Since(at).Abs() > 5*time.Minute {
			t.Errorf("%s looked_at = %q", what, raw)
		}
	}
	if got["status"] != "failed" || got["error"] == nil {
		t.Errorf("the run no longer says it failed: %v", got)
	}
	if entry := issue1934Failing(connectAs(t, devOwnerAPIKey).info, name); entry != nil {
		t.Errorf("an examined failure is still among the failing automations: %v", entry)
	}
	if last := lastRun3170(t, owner, name); last["failing_count"] != float64(0) || last["looked_at"] == nil {
		t.Errorf("the listing still counts it failing: %v", last)
	}

	again := failAgain3170(t, owner, name)
	entry := issue1934Failing(connectAs(t, devOwnerAPIKey).info, name)
	if entry == nil || entry["run_id"] != again || entry["consecutive_failures"] != float64(1) {
		t.Errorf("a new failed run is not a new failure: %v", entry)
	}
	if last := lastRun3170(t, owner, name); last["failing_count"] != float64(1) || last["looked_at"] != nil {
		t.Errorf("the listing does not count the new failure: %v", last)
	}
}

// Criteria 2 and 4: the run's page records it and shows the note as the text
// it was written as; somebody who cannot change the script is refused on both
// surfaces, and reads who looked and when, never the note.
func TestIssue3170_ThePageRecordsItAndAReaderIsRefusedAndNotShownTheNote(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	_, scriptID, runID := failing3170(t, owner)
	path := runPath3170(scriptID, runID)
	body := map[string]any{"note": note3170}

	if status, _ := peer.rest(http.MethodPut, path+"/looked", jsonBody(t, body)); status != http.StatusForbidden {
		t.Errorf("a person who cannot change the script marked its run: %d", status)
	}
	res, text, err := peer.callRaw("manage_script", map[string]any{"command": "mark_looked_at", "run_id": runID, "note": note3170})
	if err != nil || !res.IsError {
		t.Errorf("mark_looked_at by a person who cannot change the script was not refused: %v %s", err, text)
	}
	if _, run := owner.rest(http.MethodGet, path, http.NoBody); run["looked_at"] != nil {
		t.Fatalf("a refused mark was recorded: %v", run)
	}

	status, run := owner.rest(http.MethodPut, path+"/looked", jsonBody(t, body))
	if status != http.StatusOK || run["looked_note"] != note3170 || run["status"] != "failed" {
		t.Fatalf("the page's action answered %d %v", status, run)
	}
	if _, run = owner.rest(http.MethodGet, path, http.NoBody); run["looked_note"] != note3170 || run["looked_by"] != "asset.owner@example.com" {
		t.Errorf("the run's page does not show the note: %v", run)
	}
	status, run = peer.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK || run["looked_by"] != "asset.owner@example.com" || run["looked_at"] == nil {
		t.Errorf("a reader is not told who looked and when: %d %v", status, run)
	}
	if strings.Contains(asJSON(run), "region file") {
		t.Errorf("a reader a run is withheld from reads the note: %v", run)
	}
	for _, listing := range []string{"/api/v1/portal/scripts/" + scriptID + "/runs", "/api/v1/portal/scripts/" + scriptID} {
		if _, text := peer.restText(listing); strings.Contains(text, "region file") {
			t.Errorf("%s shows the note to a reader the run is withheld from", listing)
		}
	}
}

// The note is required and bounded, only a failed run is looked at, and a
// refusal records nothing. help describes the state.
func TestIssue3170_TheNoteIsBoundedAndHelpDescribesTheState(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	_, scriptID, runID := failing3170(t, owner)
	for what, note := range map[string]string{"no note": "  ", "2001 characters": strings.Repeat("a", 2001)} {
		if text := refused2539(t, owner, "manage_script", map[string]any{"command": "mark_looked_at", "run_id": runID, "note": note}); !strings.Contains(text, "note") {
			t.Errorf("%s: the refusal does not name the note: %s", what, text)
		}
		if status, _ := owner.rest(http.MethodPut, runPath3170(scriptID, runID)+"/looked", jsonBody(t, map[string]any{"note": note})); status != http.StatusBadRequest {
			t.Errorf("%s: the page's action answered %d, want 400", what, status)
		}
	}
	if run := owner.call("manage_script", map[string]any{"command": "get_run", "run_id": runID}); run["looked_at"] != nil {
		t.Errorf("a refused note was recorded: %v", run)
	}

	fine := fmt.Sprintf("acc-3170-fine-%s", unique1579())
	owner.saveScript(map[string]any{"command": "create", "name": fine, "source": "def main():\n    \"\"\"Succeeds.\"\"\"\n    print(\"ok\")\n"}, nil)
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": fine}) })
	ok := owner.call("run_script", map[string]any{"name": fine, "wait_seconds": 60})
	refused2539(t, owner, "manage_script", map[string]any{"command": "mark_looked_at", "run_id": ok["run_id"], "note": "Nothing to find."})

	help := asJSON(owner.call("manage_script", map[string]any{"command": "help"}))
	for _, says := range []string{"mark_looked_at", "looked_note", "next failed run is a new failure"} {
		if !strings.Contains(help, says) {
			t.Errorf("help does not say %q", says)
		}
	}
}
