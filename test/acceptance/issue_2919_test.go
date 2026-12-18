//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #2919: a patch or update a save gate refuses is kept for its
// author as a pending change, the next call sends only what was missing, and
// one refusal lists every gate that failed.
//
// Wire forms: manage_script takes command, name, source and change_summary as
// JSON strings, user_agreed and discard_pending as JSON booleans, and edits as
// a JSON array of objects whose op, find and replace are strings, one form
// each, sent as literal tools/call params.

// source2919 is a script publishing v, and the test of it expecting want.
func source2919(v, want int) string {
	return fmt.Sprintf(`def main():
    """Publishes a number."""
    platform.result({"v": %d})

def test_publishes():
    """The number is published."""
    main()
    assert.eq(testing.outputs().result, {"v": %d})
`, v, want)
}

// script2919 is a saved script that has run once, so an edit that changes
// what it publishes is a change of behavior.
func script2919(t *testing.T, c *client) string {
	t.Helper()
	name := "acc-2919-" + unique1579()
	out := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #2919.", "source": source2919(1, 1)})
	if out["status"] != "created" {
		t.Fatalf("the script was not saved: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60}); run["status"] != "succeeded" {
		t.Fatalf("the script did not run: %v", run)
	}
	return name
}

func edit2919(find, with string) map[string]any {
	return map[string]any{"op": "replace", "find": find, "replace": with}
}

func (c *client) saved2919(name string) (version float64, source string) {
	c.t.Helper()
	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	source, _ = got["source"].(string)
	return number(c.t, got, "version"), source
}

// refusedChange2919 fails the test unless out is a refusal that kept the
// change and saved nothing.
func (c *client) refusedChange2919(name string, out map[string]any) {
	c.t.Helper()
	if out["status"] == "updated" || !strings.Contains(asJSON(out["pending"]), "command=patch name="+name) {
		c.t.Fatalf("the change was not refused and kept: %v", out)
	}
	if v, _ := c.saved2919(name); v != 1 {
		c.t.Fatalf("a refused change saved version %v", v)
	}
}

func TestIssue2919_AgreementAloneSavesTheRefusedPatch(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	c.refusedChange2919(name, c.call("manage_script", map[string]any{"command": "patch", "name": name, "edits": []any{
		edit2919(`result({"v": 1})`, `result({"v": 2})`), edit2919(`result, {"v": 1}`, `result, {"v": 2}`),
	}}))
	// Nobody but its author reads the pending change.
	if got := c.call("manage_script", map[string]any{"command": "get", "name": name}); !strings.Contains(asJSON(got["pending_change"]), "base_version") {
		t.Errorf("the author's get does not show the pending change: %v", got)
	}
	other := connectAs(t, devOwnerAPIKey).call("manage_script", map[string]any{"command": "get", "name": name})
	if _, shown := other["pending_change"]; shown || strings.Contains(asJSON(other), `\"v\": 2`) {
		t.Errorf("someone else reads the pending change: %v", other)
	}

	// Editing it again without the agreement is refused and kept too; the
	// agreement is to the source the call carrying it saves (#3167).
	again := c.call("manage_script", map[string]any{
		"command": "patch", "name": name,
		"edits": []any{edit2919(`result({"v": 2})`, `result({"v": 3})`), edit2919(`result, {"v": 2}`, `result, {"v": 3}`)},
	})
	c.refusedChange2919(name, again)

	out := c.call("manage_script", map[string]any{"command": "patch", "name": name, "change_summary": "Publishes three.", "user_agreed": true})
	if out["status"] != "updated" {
		t.Fatalf("the agreement alone did not save the change: %v", out)
	}
	if v, src := c.saved2919(name); v != 2 || !strings.Contains(src, `{"v": 3}`) {
		t.Errorf("version %v holds %s", v, src)
	}
}

func TestIssue2919_ASecondPatchHoldingOnlyTheFixSavesBoth(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	c.refusedChange2919(name, c.call("manage_script", map[string]any{
		"command": "patch", "name": name, "change_summary": "Publishes two.", "user_agreed": true,
		"edits": []any{edit2919(`result({"v": 1})`, `result({"v": 2})`)},
	}))
	out := c.call("manage_script", map[string]any{
		"command": "patch", "name": name, "edits": []any{edit2919(`result, {"v": 1}`, `result, {"v": 2}`)},
	})
	if out["status"] != "updated" { // the fix described: agree to what it now is
		out = c.call("manage_script", map[string]any{"command": "patch", "name": name, "change_summary": "Publishes two.", "user_agreed": true})
	}
	if out["status"] != "updated" {
		t.Fatalf("the fix did not save both edits: %v", out)
	}
	if v, src := c.saved2919(name); v != 2 || strings.Count(src, `{"v": 2}`) != 2 {
		t.Errorf("version %v holds %s", v, src)
	}
}

// An update that fails the lint and leaves half of itself untested reports
// both, and is dropped by discard_pending.
func TestIssue2919_OneRefusalListsEveryGate(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	out := c.call("manage_script", map[string]any{"command": "update", "name": name, "source": `def main():
    platform.result({"v": 1})

def never(x):
    """Covered by nothing."""
    a = x + 1
    b = a + 1
    d = b + 1
    e = d + 1
    f = e + 1
    return f

def other(x):
    """Reached by no test."""
    if x:
        return never(x)
    return 0

def test_publishes():
    """The number is published."""
    main()
    assert.eq(testing.outputs().result, {"v": 1})
`})
	c.refusedChange2919(name, out)
	text := asJSON(out)
	if !strings.Contains(text, "docstring") || !strings.Contains(text, "coverage") {
		t.Errorf("the refusal does not name both the missing docstring and the coverage: %s", text)
	}
	done := c.call("manage_script", map[string]any{
		"command": "patch", "name": name, "discard_pending": true,
		"edits": []any{edit2919(`"""Publishes a number."""`, `"""Publishes the number one."""`)},
	})
	if done["status"] != "updated" {
		t.Fatalf("a patch of the saved version after discarding: %v", done)
	}
	if _, src := c.saved2919(name); strings.Contains(src, "never") {
		t.Errorf("the discarded change was saved: %s", src)
	}
}

func TestIssue2919_APendingChangeToAnOlderVersionIsRefused(t *testing.T) {
	c := connect(t)
	name := script2919(t, c)
	id, _ := c.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
	c.refusedChange2919(name, c.call("manage_script", map[string]any{
		"command": "patch", "name": name, "edits": []any{edit2919(`result({"v": 1})`, `result({"v": 2})`)},
	}))
	// The portal saves version 2 meanwhile.
	status, got := c.rest("PUT", "/api/v1/portal/scripts/"+id+"/source", jsonBody(t, map[string]any{
		"source": strings.Replace(source2919(1, 1), "Publishes a number.", "Publishes one number.", 1),
	}))
	if !succeeded(status) {
		t.Fatalf("the portal's save: %d %v", status, got)
	}
	res, text, err := c.callRaw("manage_script", map[string]any{"command": "patch", "name": name, "edits": []any{edit2919(`result, {"v": 1}`, `result, {"v": 2}`)}})
	if err != nil || !res.IsError || !strings.Contains(text, "was made to version 1") {
		t.Fatalf("a pending change to version 1 of a script at version 2: %v %s", err, text)
	}
	if v, src := c.saved2919(name); v != 2 || strings.Contains(src, `{"v": 2}`) {
		t.Errorf("version %v holds %s", v, src)
	}
}
