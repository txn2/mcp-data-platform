//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3166: help lists the most one tool result may hand a
// script; a platform.query whose answer is past it fails naming the limit and
// the size, suggests a smaller page, and leaves the run's session open, so the
// next platform.query in the same run succeeds; and an answer just under the
// limit arrives whole. An answer past the transport's own 16 MiB frame, which
// used to close the session, is the same failure. Never in the error: any part
// of a row.
//
// Wire forms: manage_script takes command, name, description and source as
// strings and params as an array of objects; run_script takes args as an
// object whose values are an integer and a string, and wait_seconds as an
// integer. No parameter admits a second form.

// limit3166 is the most one tool call hands a script.
const limit3166 = 8 << 20

// paged3166 asks the query engine for as many 16,000-character rows as its
// run names, then runs a second query on the same session.
const paged3166 = `def main():
    """Reads rows of a known size, then one more row."""
    out = platform.query(
        "SELECT rpad('canaryrow', 16000, 'canaryrow') AS v FROM UNNEST(sequence(1, :n)) AS t(i)",
        connection = "acme",
        params = {"n": run.params["rows"]},
        on_error = run.params["on_error"],
    )
    print("first", json.encode({"rows": len(out.get("rows") or []), "chars": len("".join([r["v"] for r in out.get("rows") or []])), "error": out.get("error")}))
    print("second", platform.query("SELECT 42 AS n", connection = "acme")["rows"][0]["n"])
`

func TestIssue3166_AResultPastTheLimitFailsItsCallAndNotTheSession(t *testing.T) {
	admin := connectFor(t, 8*time.Minute)

	// Criterion 1: help lists the limit.
	limits := asMap(admin.call("manage_script", map[string]any{"command": "help"})["limits"])
	if limits["tool_result_max_bytes"] != float64(limit3166) {
		t.Fatalf("help reports tool_result_max_bytes = %v, want %d", limits["tool_result_max_bytes"], limit3166)
	}

	name := "acc-3166-" + unique1579()
	admin.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3166: results of a known size.", "source": paged3166,
		"params": []any{
			map[string]any{"name": "rows", "type": "int", "default": 1, "description": "How many rows to read."},
			map[string]any{"name": "on_error", "type": "string", "default": "return", "description": "What a failed read does."},
		},
	}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	run := func(rows int, onError string) map[string]any {
		return admin.call("run_script", map[string]any{
			"name": name, "args": map[string]any{"rows": rows, "on_error": onError}, "wait_seconds": 120,
		})
	}

	// Criterion 3: 520 rows are 8.32 of the limit's 8.39 million bytes.
	whole := run(520, "raise")
	if log := fmt.Sprint(whole["log"]); whole["status"] != "succeeded" ||
		!strings.Contains(log, `"rows":520`) || !strings.Contains(log, `"chars":8320000`) || !strings.Contains(log, "second 42") {
		t.Errorf("an answer just under the limit was not returned whole: %v", whole)
	}

	// Criterion 2: past the limit, and past the transport's frame.
	for _, rows := range []int{540, 1200} {
		got := run(rows, "return")
		log := fmt.Sprint(got["log"])
		if got["status"] != "succeeded" || !strings.Contains(log, "second 42") {
			t.Errorf("the query after a %d-row answer did not succeed: %v", rows, got)
		}
		for _, want := range []string{
			`"code":"result_too_large"`, fmt.Sprintf(`"tool_result_max_bytes":%d`, limit3166), `"result_bytes":`, "a smaller page",
		} {
			if !strings.Contains(log, want) {
				t.Errorf("a %d-row answer's failure does not say %s: %s", rows, want, log)
			}
		}
		if strings.Contains(log, "canaryrow") {
			t.Errorf("a %d-row answer's failure carries a row", rows)
		}
	}
	failed := run(540, "raise")
	errText := fmt.Sprint(failed["error"])
	if failed["status"] != "failed" || !strings.Contains(errText, fmt.Sprint(limit3166)) || !strings.Contains(errText, "tool_result_max_bytes") {
		t.Errorf("the run's error does not name the limit: %v", failed)
	}
	if strings.Contains(errText, "canaryrow") {
		t.Errorf("the run's error carries a row: %s", errText)
	}
}
