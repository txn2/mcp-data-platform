//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3167: with a change pending from a refused patch, one patch
// carrying the edits, change_summary and user_agreed saves when its tests
// pass; the same patch without the agreement is refused with change_needed
// listing the differences; and the version's history shows the summary and who
// agreed. The agreement is to the source that call saves, so it is never read
// off an earlier refusal: edits sent later without it are refused.
//
// Wire forms: manage_script takes command, name and change_summary as JSON
// strings, user_agreed as a JSON boolean, and edits as a JSON array of objects
// whose op, find and replace are strings, one form each, sent as literal
// tools/call params.

func TestIssue3167_APatchCarryingTheAgreementSavesInOneCall(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	patch := func(args map[string]any) map[string]any {
		args["command"], args["name"] = "patch", name
		return c.call("manage_script", args)
	}

	// The change pending from a refused patch: main publishes two, untested.
	c.refusedChange2919(name, patch(map[string]any{
		"change_summary": "Publishes two.", "user_agreed": true,
		"edits": []any{edit2919(`result({"v": 1})`, `result({"v": 2})`)},
	}))

	// The fix without the agreement: refused, with the differences.
	three := []any{edit2919(`result({"v": 2})`, `result({"v": 3})`), edit2919(`result, {"v": 1}`, `result, {"v": 3}`)}
	refused := patch(map[string]any{"edits": three})
	c.refusedChange2919(name, refused)
	if diffs, _ := refused["differences"].([]any); refused["change_needed"] != true || len(diffs) == 0 {
		t.Fatalf("the refusal does not list what changed: %v", refused)
	}

	// Further edits with the agreement, in one call.
	out := patch(map[string]any{
		"change_summary": "Publishes four.", "user_agreed": true,
		"edits": []any{edit2919(`result({"v": 3})`, `result({"v": 4})`), edit2919(`result, {"v": 3}`, `result, {"v": 4}`)},
	})
	if out["status"] != "updated" {
		t.Fatalf("the edits and the agreement did not save in one call: %v", out)
	}
	if v, src := c.saved2919(name); v != 2 || strings.Count(src, `{"v": 4}`) != 2 {
		t.Errorf("version %v holds %s", v, src)
	}

	// The history shows the summary and who agreed.
	history, _ := c.call("manage_script", map[string]any{"command": "versions", "name": name})["versions"].([]any)
	if len(history) != 2 {
		t.Fatalf("the script has %d versions, want 2", len(history))
	}
	latest, _ := history[0].(map[string]any)
	if latest["change_summary"] != "Publishes four." || latest["change_agreed_by"] != "admin@example.com" {
		t.Errorf("the version does not show the agreement: %v", latest)
	}

	// That agreement does not cover the next change.
	if run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60}); run["status"] != "succeeded" {
		t.Fatalf("the saved script did not run: %v", run)
	}
	next := patch(map[string]any{"edits": []any{edit2919(`result({"v": 4})`, `result({"v": 5})`), edit2919(`result, {"v": 4}`, `result, {"v": 5}`)}})
	if next["status"] == "updated" || next["change_needed"] != true {
		t.Errorf("a later change saved on an earlier agreement: %v", next)
	}
}
