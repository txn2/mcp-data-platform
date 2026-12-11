//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3012: a value main() returns is the run's result when the
// script called no platform.result, through run_draft and through a saved
// script's run_script; when it did call platform.result, that value wins and
// the log says the returned one was ignored.
//
// Wire forms: manage_script takes command, name, source and description as
// JSON strings; run_script takes name as a JSON string and wait_seconds as a
// JSON number. Each answer's result is read as the JSON object the run
// handed back.

// returning3012 ends main() with a return, and its test asserts on what main
// returns, as a test calls main as an ordinary function.
const returning3012 = `def main():
    """Counts the rows it read."""
    rows = [1, 2, 3]
    return {"rows": len(rows)}

def test_counts():
    """Three rows are counted."""
    assert.eq(main(), {"rows": 3})
`

// both3012 sets its result with platform.result and then returns another
// value.
const both3012 = `def main():
    """Reports a and returns b."""
    platform.result({"a": 1})
    return {"b": 2}
`

func TestIssue3012_RunDraftAnswersWhatMainReturns(t *testing.T) {
	c := connect(t)
	out := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3012-draft-" + unique1579(), "source": returning3012,
	})
	if out["status"] != "succeeded" || asJSON(out["result"]) != `{"rows":3}` {
		t.Fatalf("run_draft of a main() returning {\"rows\": 3}: %v", out)
	}
}

func TestIssue3012_RunScriptReturnsTheSameResult(t *testing.T) {
	c := connect(t)
	name := "acc-3012-saved-" + unique1579()
	created := c.call("manage_script", map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3012: main returns its result.", "source": returning3012,
	})
	if created["status"] != "created" {
		t.Fatalf("the script was not saved: %v", created)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if run["status"] != "succeeded" || asJSON(run["result"]) != `{"rows":3}` {
		t.Fatalf("run_script of the saved script: %v", run)
	}
}

func TestIssue3012_PlatformResultWinsAndTheReturnIsNoted(t *testing.T) {
	c := connect(t)
	out := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3012-both-" + unique1579(), "source": both3012,
	})
	if out["status"] != "succeeded" || asJSON(out["result"]) != `{"a":1}` {
		t.Fatalf("platform.result({\"a\": 1}) then return {\"b\": 2}: %v", out)
	}
	if log, _ := out["log"].(string); !strings.Contains(log, "main() returned a value, which was ignored") {
		t.Errorf("the answer does not note the ignored return: log %q", log)
	}
}
