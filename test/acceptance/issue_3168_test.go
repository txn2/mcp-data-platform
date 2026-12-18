//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3168: test and run_draft take the edits patch takes, made to
// the caller's pending change or the saved source, and the next call that
// sends no source reads what they left; a patch with dry_run says what a save
// would, test results and replayed differences included; an edit that does not
// resolve is refused naming it. Never: a draft or a dry run saves a version, a
// dry run changes the pending change, a refused edit leaves one, or another
// person reads, edits or drafts it.
//
// Wire forms: manage_script takes command and name as JSON strings, dry_run
// and discard_pending as JSON booleans, and edits as a JSON array of objects
// whose op, find and replace are strings, one form each, sent as literal
// tools/call params.

// manage3168 sends one manage_script command about name.
func manage3168(c *client, command, name string, args map[string]any) map[string]any {
	sent := map[string]any{"command": command, "name": name}
	for k, v := range args {
		sent[k] = v
	}
	return c.call("manage_script", sent)
}

func TestIssue3168_EditsAreTestedDraftedAndSavedWithoutTheSource(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	still := func(when string) {
		t.Helper()
		if v, src := c.saved2919(name); v != 1 || strings.Count(src, `{"v": 1}`) != 2 {
			t.Fatalf("%s changed the saved script: version %v, %s", when, v, src)
		}
	}

	// One edit of the test: it runs against the edited source and fails.
	failing := manage3168(c, "test", name, map[string]any{"edits": []any{edit2919(`result, {"v": 1}`, `result, {"v": 2}`)}})
	if failing["ok"] != false || failing["source_used"] != "pending_change" || !strings.Contains(asJSON(failing["tests"]), "test_publishes") {
		t.Fatalf("the edited test was not the one that ran: %v", failing)
	}
	still("test with edits")

	// run_draft runs the edited source, and the next test reads the same one.
	drafted := manage3168(c, "run_draft", name, map[string]any{"edits": []any{edit2919(`result({"v": 1})`, `result({"v": 2})`)}})
	if drafted["status"] != "succeeded" || !strings.Contains(asJSON(drafted["result"]), `"v":2`) {
		t.Fatalf("the draft did not run the edited source: %v", drafted)
	}
	if tested := manage3168(c, "test", name, nil); tested["ok"] != true || tested["source_used"] != "pending_change" {
		t.Fatalf("test with no source did not test what the draft ran: %v", tested)
	}
	if checked := manage3168(c, "validate", name, nil); checked["source_used"] != "pending_change" {
		t.Errorf("validate with no source read %v", checked["source_used"])
	}
	still("run_draft with edits")

	// A dry run says what a save would and leaves the pending change alone.
	before := asJSON(manage3168(c, "get", name, nil)["pending_change"])
	dry := manage3168(c, "patch", name, map[string]any{
		"dry_run": true, "edits": []any{edit2919(`"""Publishes a number."""`, `"""Publishes the number two."""`)},
	})
	diffs, _ := dry["differences"].([]any)
	replayed, _ := dry["replayed"].([]any)
	if !strings.Contains(asJSON(dry["tests"]), "test_publishes") || len(diffs) == 0 || len(replayed) == 0 || dry["change_needed"] != true || dry["ok"] != false {
		t.Errorf("the dry run does not say what a save would: %v", dry)
	}
	if after := asJSON(manage3168(c, "get", name, nil)["pending_change"]); after != before || strings.Contains(after, "number two") {
		t.Errorf("the dry run changed the pending change:\nbefore %s\nafter  %s", before, after)
	}
	still("a dry run")

	// Nobody else reads it, and their own draft of the name does not run it.
	other := connectAs(t, devOwnerAPIKey)
	if got := manage3168(other, "get", name, nil); got["pending_change"] != nil {
		t.Errorf("someone else reads the pending change: %v", got)
	}
	for _, command := range []string{"test", "run_draft", "validate"} {
		_, text, err := other.callRaw("manage_script", map[string]any{
			"command": command, "name": name, "edits": []any{edit2919(`result({"v": 2})`, `result({"v": 9})`)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "pending_change") || strings.Contains(text, `{\"v\": 2}`) || strings.Contains(text, `"v":9`) {
			t.Errorf("%s by someone else acted on the author's pending change: %s", command, text)
		}
	}
	if after := asJSON(manage3168(c, "get", name, nil)["pending_change"]); after != before {
		t.Errorf("someone else changed the author's pending change: %s", after)
	}

	// discard_pending drops it: the same call reads the saved version.
	if saved := manage3168(c, "test", name, map[string]any{"discard_pending": true}); saved["source_used"] != "saved_version" || saved["ok"] != true {
		t.Errorf("after discarding, test read %v: %v", saved["source_used"], saved)
	}
}

func TestIssue3168_AnEditThatDoesNotResolveIsRefusedNamingIt(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	edits := []any{edit2919(`result({"v": 1})`, `result({"v": 2})`), edit2919("absent_from_the_source()", "x")}
	for _, command := range []string{"patch", "test", "run_draft", "validate"} {
		res, text, err := c.callRaw("manage_script", map[string]any{"command": command, "name": name, "edits": edits})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || !strings.Contains(text, "PATCH_NO_MATCH") || !strings.Contains(text, "edit 1") {
			t.Errorf("%s did not refuse the second edit by name: %s", command, text)
		}
	}
	if got := manage3168(c, "get", name, nil); got["pending_change"] != nil {
		t.Errorf("a refused edit left a pending change: %v", got["pending_change"])
	}
}
