//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3222: whether a field of manage_script and run_script is left
// as sent depends on where it is in the request, not on its name, so a
// script's own arguments reach it in one reference form in a draft, in
// run_script, on a schedule and from the portal; and a parameter's pattern
// accepts a reference in its stored form and in its displayed form. What a
// script's source, its edits and its runs hold is never rewritten.
//
// The criteria named UnderTheScheme run in the refscheme environment
// (test/acceptance/environments.txt), the last one on the plain stack.
//
// Wire forms: manage_script takes command, name, source, find and cron as
// strings, args as a JSON object, params and edits as JSON arrays of objects;
// run_script takes name as a string, args as a JSON object and wait_seconds as
// a number; each reference is a JSON string sent as acme:<kind>:<id> and as
// mcp:<kind>:<id>, a pattern as acme:..., mcp:... and acme:(a|b):.... The
// portal's run takes params as a JSON object in the request body.

// fields3222 are the names manage_script and run_script give fields that hold
// code or report a run, and that a script may give a parameter too.
var fields3222 = []string{
	"source", "edits", "find", "pattern", "replace", "text", "before", "after", "diff", "lines",
	"log", "result", "state", "checkpoint", "state_discarded", "error", "failure", "tests",
	// target is a name neither tool uses.
	"target",
}

// source3222 hands back the values it was given, and the names of those in the
// stored form: a surface that writes its answer under the scheme shows the
// names all the same.
const source3222 = `def main():
    """Hands back the references it was given."""
    stored = sorted([k for k in run.params if "mcp:asset:" in run.params[k] and "acme:" not in run.params[k]])
    platform.result({"stored": stored, "values": dict(run.params)})
`

// params3222 declares one string parameter per name.
func params3222() []any {
	out := make([]any, 0, len(fields3222))
	for _, name := range fields3222 {
		out = append(out, map[string]any{"name": name, "type": "string", "required": true, "description": "A reference."})
	}
	return out
}

// args3222 gives every parameter value.
func args3222(value string) map[string]any {
	out := make(map[string]any, len(fields3222))
	for _, name := range fields3222 {
		out[name] = value
	}
	return out
}

// ranStored3222 fails unless the run succeeded and read every value in the
// stored form.
func ranStored3222(t *testing.T, where string, run map[string]any) {
	t.Helper()
	if run["status"] != "succeeded" {
		t.Fatalf("%s: %v", where, run)
	}
	got := map[string]bool{}
	names, _ := asMap(run["result"])["stored"].([]any)
	for _, n := range names {
		got[asString(n)] = true
	}
	for _, name := range fields3222 {
		if !got[name] {
			t.Errorf("%s: the parameter %s did not arrive in the stored form: %v", where, name, asMap(run["result"])["values"])
		}
	}
}

// saved3222 saves the script and answers its name and id.
func saved3222(t *testing.T, c *client, value string) (name, id string) {
	t.Helper()
	name = "acc-3222-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3222: hands back its references.",
		"source": source3222, "params": params3222(),
	}, args3222(value))
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return name, scriptIDOf1579(t, c, name)
}

// TestIssue3222_UnderTheSchemeEveryParameterArrivesInOneForm: a parameter named
// after each code and output field reads mcp:asset:<id> in a draft, in
// run_script, from the portal and on a schedule, sent as acme:asset:<id>; a
// reference on a line of its own is read the same everywhere.
func TestIssue3222_UnderTheSchemeEveryParameterArrivesInOneForm(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	ref := scheme2776 + ":asset:issue-3222"
	name, id := saved3222(t, c, ref)

	for what, value := range map[string]string{"one reference": ref, "a reference on its own line": "see\n" + ref} {
		args := args3222(value)
		ranStored3222(t, "run_draft, "+what, c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "args": args}))
		ranStored3222(t, "run_script, "+what, c.call("run_script", map[string]any{"name": name, "args": args, "wait_seconds": 120}))
		status, run := c.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/runs?wait=120", jsonBody(t, map[string]any{"params": args}))
		if status != http.StatusOK {
			t.Fatalf("running from the portal: %d %v", status, run)
		}
		ranStored3222(t, "the portal, "+what, run)
	}

	c.scheduleSet(name, "0 3 1 1 *", "UTC", args3222(ref))
	t.Cleanup(func() { c.schedulesOff(name) })
	fireNow1986(t, id)
	fired := awaitRun1986(t, c, name, "a finished scheduled run", func(r map[string]any) bool {
		return r["trigger"] == "schedule" && (r["status"] == "succeeded" || r["status"] == "failed")
	})
	ranStored3222(t, "the schedule", c.call("manage_script", map[string]any{"command": "get_run", "run_id": fired["run_id"]}))
}

// echo3222 hands back its one parameter.
const echo3222 = `def main():
    """Hands back the library it was given."""
    platform.result(run.params["library"])
`

// library3222 is the parameter library with a pattern.
func library3222(pattern string) []any {
	return []any{map[string]any{"name": "library", "type": "string", "required": true, "pattern": pattern, "description": "The library."}}
}

// matches3222 fails unless the values a collection has are taken in both forms
// and an asset's is refused in both, by call.
func matches3222(t *testing.T, what string, call func(value string) (bool, string)) {
	t.Helper()
	for _, scheme := range []string{scheme2776, "mcp"} {
		if ok, said := call(scheme + ":collection:c3222"); !ok {
			t.Errorf("%s refused %s:collection:c3222: %s", what, scheme, said)
		}
		if ok, said := call(scheme + ":asset:a3222"); ok || !strings.Contains(said, "does not match the pattern") {
			t.Errorf("%s took %s:asset:a3222, or refused it for another reason: %s", what, scheme, said)
		}
	}
}

// TestIssue3222_UnderTheSchemeAPatternTakesBothForms: a pattern written in
// either form accepts a value written in either, and refuses another kind's.
func TestIssue3222_UnderTheSchemeAPatternTakesBothForms(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	name := "acc-3222-pattern-" + unique1579()
	for _, pattern := range []string{scheme2776 + ":collection:.+", "mcp:collection:.+", scheme2776 + ":(collection|site):.+"} {
		matches3222(t, "the pattern "+pattern, func(value string) (bool, string) {
			res, text, err := c.callRaw("manage_script", map[string]any{
				"command": "run_draft", "name": name, "source": echo3222, "params": library3222(pattern), "args": map[string]any{"library": value},
			})
			if err != nil {
				t.Fatal(err)
			}
			return !res.IsError && c.parse(text)["result"] == "mcp:collection:c3222", text
		})
	}
}

// TestIssue3222_UnderTheSchemeAPatternSavedBeforeTakesTheValue: a script whose
// stored pattern is under the scheme, as one saved before this fix is, takes
// the value with no new save, and the stored pattern stays as it was.
func TestIssue3222_UnderTheSchemeAPatternSavedBeforeTakesTheValue(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	name := "acc-3222-before-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3222: a pattern saved under the scheme.",
		"source": echo3222, "params": library3222("mcp:collection:.+"),
	}, map[string]any{"library": "mcp:collection:c3222"})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	id := scriptIDOf1579(t, c, name)
	pattern := scheme2776 + ":collection:.+"
	db := devDB(t)
	for _, q := range []string{
		`UPDATE scripts SET params = jsonb_set(params, '{0,pattern}', to_jsonb($2::text)) WHERE id = $1`,
		`UPDATE script_versions SET params = jsonb_set(params, '{0,pattern}', to_jsonb($2::text)) WHERE script_id = $1`,
	} {
		if _, err := db.ExecContext(t.Context(), q, id, pattern); err != nil {
			t.Fatalf("storing the pattern as it was saved before: %v", err)
		}
	}
	matches3222(t, "the pattern saved before", func(value string) (bool, string) {
		res, text, err := c.callRaw("run_script", map[string]any{"name": name, "args": map[string]any{"library": value}, "wait_seconds": 120})
		if err != nil {
			t.Fatal(err)
		}
		return !res.IsError && c.parse(text)["result"] == "mcp:collection:c3222", text
	})
	var stored string
	if err := db.QueryRowContext(t.Context(), `SELECT params->0->>'pattern' FROM scripts WHERE id = $1`, id).Scan(&stored); err != nil || stored != pattern {
		t.Errorf("the saved pattern was rewritten to %q: %v", stored, err)
	}
}

// literals3222 holds both forms as code: in a comment, in a string and in what
// the script prints.
const literals3222 = `# Written for acme:asset:a1 and mcp:asset:a2, at acme://global/x and mcp://global/x.
OURS = "acme:resource:r1"
THEIRS = "mcp:resource:r1"

def main():
    """Prints a reference in each form."""
    print(OURS + " " + THEIRS + " acme://global/x mcp://global/x")
    platform.result([OURS, THEIRS])
`

// TestIssue3222_UnderTheSchemeCodeAndReportsPassThrough: what create, a patch's
// edits and locate's find hold reaches the script as written, get_content and a
// patch's diff return it as written, and a run's log and result are reported as
// the script made them.
func TestIssue3222_UnderTheSchemeCodeAndReportsPassThrough(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	name := "acc-3222-code-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3222: code holding both forms.", "source": literals3222,
	}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	read := func() string {
		return asString(c.call("manage_script", map[string]any{"command": "get_content", "name": name})["content"])
	}
	if got := read(); !strings.HasPrefix(got, literals3222) {
		t.Errorf("the source does not read back as it was created:\n%s", got)
	}

	const added = "# Moved from acme:site:s1 to mcp:site:s1 (acme://global/y, mcp://global/y).\n"
	patched := c.call("manage_script", map[string]any{
		"command": "patch", "name": name, "change_summary": "A comment names both forms.", "user_agreed": true,
		"edits": []any{map[string]any{"op": "insert_before", "find": `OURS = "acme:resource:r1"`, "text": added}},
	})
	if diff := asJSON(patched["diff"]); !strings.Contains(diff, "acme:site:s1 to mcp:site:s1") {
		t.Errorf("the patch's diff rewrites the edit: %v", patched)
	}
	if got := read(); !strings.Contains(got, added+`OURS = "acme:resource:r1"`) {
		t.Errorf("the edit was not saved as sent:\n%s", got)
	}
	for _, find := range []string{"acme:site:s1", "mcp:site:s1"} {
		if found := c.call("manage_script", map[string]any{"command": "locate", "name": name, "find": find}); fmt.Sprint(found["count"]) != "1" {
			t.Errorf("locate %s: %v", find, found)
		}
	}

	if around := asJSON(c.call("manage_script", map[string]any{"command": "locate", "name": name, "find": "THEIRS ="})["matches"]); !strings.Contains(around, `mcp:resource:r1`) {
		t.Errorf("the text around a match is not the script's own: %s", around)
	}

	run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 120})
	if log := asString(run["log"]); !strings.Contains(log, "acme:resource:r1 mcp:resource:r1 acme://global/x mcp://global/x") {
		t.Errorf("the log is not what the script printed: %q", log)
	}
	if got := asJSON(run["result"]); got != `["acme:resource:r1","mcp:resource:r1"]` {
		t.Errorf("the result is not what the script returned: %s", got)
	}
}

// TestIssue3222_WithNoSchemeNothingChanges: on a deployment with no scheme of
// its own, acme: is any other text, in an argument and in a pattern.
func TestIssue3222_WithNoSchemeNothingChanges(t *testing.T) {
	c := connect(t)
	draft := func(pattern, value string) (bool, string) {
		res, text, err := c.callRaw("manage_script", map[string]any{
			"command": "run_draft", "name": "acc-3222-plain-" + unique1579(), "source": echo3222, "params": library3222(pattern), "args": map[string]any{"library": value},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			return false, text
		}
		return true, asString(c.parse(text)["result"])
	}
	for _, value := range []string{"acme:collection:c1", "mcp:collection:c1"} {
		if ok, got := draft("[a-z]+:collection:.+", value); !ok || got != value {
			t.Errorf("%s reached the script as %s", value, got)
		}
	}
	if ok, said := draft("acme:collection:.+", "mcp:collection:c1"); ok || !strings.Contains(said, "does not match the pattern") {
		t.Errorf("mcp:collection:c1 matched acme:collection:.+: %s", said)
	}
}
