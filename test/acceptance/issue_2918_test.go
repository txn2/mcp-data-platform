//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2918: run_script and get_run answer with a state's size and
// return the state when asked.
//
// Wire forms: run_script's name and manage_script's command, name, source and
// run_id are strings, wait_seconds a number, and include_state a string, sent
// as full, as summary and left out. No parameter touched admits a second form.

func TestIssue2918_ARunAnswersWithTheSizeOfItsState(t *testing.T) {
	c := connect(t)
	name := saved2003(t, c, "2918", `def main():
    """Saves fifty kilobytes."""
    platform.save_state({"pad": "x" * 50000, "n": run.state.get("n", 0) + 1})
`)
	c.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	res, text, err := c.callRaw("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if err != nil || res.IsError || len(text) > 2048 {
		t.Fatalf("run_script answered %d bytes: %v %s", len(text), err, firstRunes(text, 300))
	}
	for _, include := range []string{"", "summary", "full"} {
		args := func(extra map[string]any) map[string]any {
			if include != "" {
				extra["include_state"] = include
			}
			return extra
		}
		run := c.call("run_script", args(map[string]any{"name": name, "wait_seconds": 60}))
		got := c.call("manage_script", args(map[string]any{"command": "get_run", "run_id": run["run_id"]}))
		for tool, out := range map[string]map[string]any{"run_script": run, "get_run": got} {
			s := asJSON(out)
			if full := strings.Contains(s, "xxxxxxxxxx"); full != (include == "full") {
				t.Errorf("%s include_state=%q returns the state: %v", tool, include, full)
			}
			read, written := number2588(out["state_revision"]), number2588(out["state_revision_written"])
			if read < 2 || written != read+1 {
				t.Errorf("%s include_state=%q reads revision %d and wrote %d: %s", tool, include, read, written, firstRunes(s, 600))
			}
			if include != "full" && (number2588(out["state_read_bytes"]) < 50000 || number2588(out["state_written_bytes"]) < 50000) {
				t.Errorf("%s include_state=%q carries no sizes: %s", tool, include, firstRunes(s, 600))
			}
		}
	}
}
