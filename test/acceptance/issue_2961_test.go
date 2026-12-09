//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2961: a call no script run may make is refused when the
// script is validated or saved, not on its first run.
//
// Wire forms: manage_script takes command, name, source and description as
// strings, and edits as an array of objects of strings. Every call below sends
// those JSON types, and no parameter admits a second form.

const (
	plain2961 = `def main():
    """Adds one."""
    return 1 + 1

def test_adds():
    """Checks it."""
    assert.eq(main(), 2)
`
	disables2961 = `def main():
    """Turns a handler off."""
    return platform.call("manage_script", {"command": "handler_disable", "name": "other", "handler": "h"})["ok"]

def test_it():
    """Checks it."""
    testing.answer("manage_script", {"command": "handler_disable"}, %s)
    %s
`
)

func source2961(answer, check string) string {
	return strings.Replace(strings.Replace(disables2961, "%s", answer, 1), "%s", check, 1)
}

func TestIssue2961_ARefusedCallIsRefusedAtValidateAndEverySave(t *testing.T) {
	c := connect(t)
	name := "acceptance-2961-" + unique1579()
	c.call("manage_script", map[string]any{"command": "create", "name": name, "source": plain2961, "description": "Acceptance #2961"})
	t.Cleanup(func() { c.call("manage_script", map[string]any{"command": "delete", "name": name}) })
	bad := source2961(`error = "refused"`, `assert.fails(main)`)

	said := c.call("manage_script", map[string]any{"command": "validate", "source": bad})
	if text := asJSON(said); said["ok"] != false || !strings.Contains(text, "manage_script handler_disable") || !strings.Contains(text, `"line":3`) {
		t.Errorf("validate: %s", text)
	}
	before := asString(c.call("manage_script", map[string]any{"command": "get", "name": name})["source"])
	for _, save := range []map[string]any{
		{"command": "create", "name": name + "-new", "source": bad, "description": "Acceptance #2961"},
		{"command": "patch", "name": name, "edits": []map[string]any{
			{"find": "    return 1 + 1", "replace": "    platform.call(\"manage_script\", {\"command\": \"handler_disable\", \"name\": \"o\", \"handler\": \"h\"})\n    return 1 + 1"},
		}},
		{"command": "update", "name": name, "source": bad},
	} {
		refusal := asJSON(c.call("manage_script", save)) // a save the gates refuse answers with its findings
		if !strings.Contains(refusal, "manage_script handler_disable") || !strings.Contains(refusal, "line 3") {
			t.Errorf("%s was not refused naming the call and its line: %s", save["command"], refusal)
		}
		if !strings.Contains(refusal, "outbox table") || !strings.Contains(refusal, "webhook handler") {
			t.Errorf("%s does not say how one script starts another: %s", save["command"], refusal)
		}
	}
	if after := asString(c.call("manage_script", map[string]any{"command": "get", "name": name})["source"]); before == "" || after != before {
		t.Errorf("the saved script changed from %q to %q", before, after)
	}
}

func TestIssue2961_ATestMayNotDeclareTheAnswerARunNeverGets(t *testing.T) {
	c := connect(t)
	out := c.call("manage_script", map[string]any{"command": "test", "name": "acc-2961", "source": source2961(`{"ok": True}`, `assert.eq(main(), True)`)})
	if failure, _ := firstTest1939(t, out)["failure"].(string); out["ok"] != false || !strings.Contains(failure, "no run may make this call") {
		t.Errorf("declaring a successful answer: %v", out)
	}
	out = c.call("manage_script", map[string]any{"command": "test", "name": "acc-2961", "source": source2961(`error = "refused"`, `assert.fails(main)`)})
	if firstTest1939(t, out)["passed"] != true {
		t.Errorf("declaring the failure: %v", out)
	}
}

func TestIssue2961_ReadsOfTheScriptSurfaceStillSave(t *testing.T) {
	c := connect(t)
	name := "acceptance-2961-reads-" + unique1579()
	c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #2961", "source": `def main():
    """Reads scripts."""
    got = platform.call("manage_script", {"command": "get", "name": "a"})
    all = platform.call("manage_script", {"command": "list"})
    handlers = platform.call("manage_script", {"command": "handler_list", "name": "a"})
    return [got["n"], all["n"], handlers["n"]]

def test_reads():
    """Checks it."""
    testing.answer("manage_script", {"command": "get"}, {"n": 1})
    testing.answer("manage_script", {"command": "list"}, {"n": 2})
    testing.answer("manage_script", {"command": "handler_list"}, {"n": 3})
    assert.eq(main(), [1, 2, 3])
`})
	t.Cleanup(func() { c.call("manage_script", map[string]any{"command": "delete", "name": name}) })
}

// The command is computed, so nothing at save reads it: the run refuses it.
func TestIssue2961_AComputedCommandIsRefusedWhenItRuns(t *testing.T) {
	c := connect(t)
	ran := asJSON(c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-2961", "allow_writes": true, "source": `def main():
    """Computes a command."""
    platform.call("manage_script", {"command": "handler_" + "disable", "name": "a", "handler": "h"})
`}))
	if !strings.Contains(ran, "cannot be called from inside a script run") {
		t.Errorf("a computed command: %s", ran)
	}
}
