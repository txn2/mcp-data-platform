//go:build integration

package acceptance

import (
	"strings"
	"testing"
	"time"
)

// Acceptance for #3003: an administrator's draft asking for longer than its
// limit runs in the background at the limit it was lowered to, answering its
// run id and the note at once; get_run reads it; runs with the name of a
// script never saved lists that draft; a non-administrator's long ask still
// runs inline at 60.
//
// The dev stack sets scripts.draft.max_seconds to 900 (#2117), so the
// lowering is shown past that cap, at 1200; a deployment that leaves it unset
// lowers to 60 by the same rule, which scriptlayer's
// TestALongDraftOnTheDefaultCapRunsInTheBackground runs through the handler.
//
// Wire forms: manage_script takes command, name, source and run_id as JSON
// strings, and timeout_seconds as a JSON number (1200 for the administrator,
// 300 for the non-administrator).

const quick3003 = `def main():
    """Reports where it got."""
    print("step one done")
    platform.result({"done": True})
`

func TestIssue3003_ALoweredLongDraftRunsInTheBackground(t *testing.T) {
	c := connect(t)
	name := "acc-3003-" + unique1579()
	runID := started3003(t, c, name)

	// get_run reads it until it ends, then holds what run_draft would have
	// answered.
	got := finished3003(t, c, runID)
	draft, _ := got["draft"].(map[string]any)
	if got["status"] != "succeeded" || !strings.Contains(asJSON(got["log"]), "step one done") || asJSON(draft["result"]) != `{"done":true}` {
		t.Fatalf("get_run of the finished draft: %v", got)
	}

	// The script was never saved: runs with its name lists the draft.
	listed := c.call("manage_script", map[string]any{"command": "runs", "name": name})
	if !lists3003(listed, runID) || listed["saved"] != false {
		t.Errorf("runs for the unsaved draft's name does not list it: %v", listed)
	}
}

// started3003 asks for 1200 seconds, past the dev stack's 900, and returns
// the run id answered beside the note that the limit was lowered. The answer
// says the run is still running, so it came before the run ended: that is the
// claim, not a duration measured here.
func started3003(t *testing.T, c *client, name string) string {
	t.Helper()
	out := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": name, "source": quick3003, "timeout_seconds": 1200,
	})
	runID, _ := out["run_id"].(string)
	if runID == "" || out["status"] != "running" {
		t.Fatalf("a lowered long draft did not answer with its run id: %v", out)
	}
	if note := asJSON(out["timeout_note"]); !strings.Contains(note, "lowered to 900") || asJSON(out["timeout_seconds"]) != "900" {
		t.Errorf("the answer does not say the limit was lowered: %v", out)
	}
	return runID
}

// finished3003 polls get_run, to a bound, until the draft is no longer
// running, and returns what it last answered.
func finished3003(t *testing.T, c *client, runID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		got := c.call("manage_script", map[string]any{"command": "get_run", "run_id": runID})
		if got["status"] != "running" {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("the background draft did not end: %v", got)
		}
		time.Sleep(time.Second)
	}
}

// lists3003 reports whether a runs answer lists the run.
func lists3003(listed map[string]any, runID string) bool {
	for _, r := range listOf(listed, "runs") {
		if r["run_id"] == runID {
			return true
		}
	}
	return false
}

func TestIssue3003_RunsOfANameWithNoDraftSaysHowToRead(t *testing.T) {
	c := connect(t)
	res, text, _ := c.callRaw("manage_script", map[string]any{"command": "runs", "name": "acc-3003-none-" + unique1579()})
	if !res.IsError || !strings.Contains(text, "not found") || !strings.Contains(text, "get_run") {
		t.Errorf("runs of a name with no script and no draft: %s", text)
	}
}

func TestIssue3003_ANonAdministratorStillRunsInline(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	out := owner.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3003-owner-" + unique1579(), "source": quick3003, "timeout_seconds": 300,
	})
	// Inline, the draft answers finished with its result; in the background
	// it would answer running with no result. An inline draft's run_id is
	// its recording, so it does not tell the two apart.
	if out["status"] != "succeeded" || out["result"] == nil || !strings.Contains(asJSON(out["timeout_note"]), "lowered to 60") {
		t.Errorf("a non-administrator's 300 seconds did not run inline at 60: %v", out)
	}
}
