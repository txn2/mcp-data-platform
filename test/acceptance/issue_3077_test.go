//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #3077: testing.set_run(variables=, environment=) sets what
// platform.env() and platform.environment() read for the rest of a test.
//
// Wire forms: manage_script takes command, name, source and application as
// strings, each the one JSON form it admits; manage_application set_variable
// takes variable, value and environment as strings. testing.set_run's
// variables (a dict of strings) and environment (a string) are Starlark inside
// source, not tool parameters, so they have no second wire form.

const source3077 = `def main():
    """Sends the daily summary, or only logs it while muted."""
    if platform.env("MUTED", "no") == "yes":
        print("muted")
        return
    platform.notify("ops", "Daily summary")
`

// answer3077 declares what the notify tool answers a test, so nothing is sent.
const answer3077 = `    testing.answer("notify", {"action": "send", "channel": "ops"}, {
        "channel": "ops", "kind": "chat", "queued": 1, "delivered": False, "detail": "accepted for delivery"})
`

// test3077 runs source's tests through manage_script command=test.
func test3077(c *client, source string) map[string]any {
	c.t.Helper()
	return c.call("manage_script", map[string]any{"command": "test", "name": "acc-3077-" + unique1579(), "source": source})
}

// byName3077 is each test the answer reports, by its name.
func byName3077(t *testing.T, out map[string]any) map[string]map[string]any {
	t.Helper()
	tests, _ := out["tests"].([]any)
	got := map[string]map[string]any{}
	for _, raw := range tests {
		test, _ := raw.(map[string]any)
		name, _ := test["name"].(string)
		got[name] = test
	}
	if len(got) == 0 {
		t.Fatalf("the answer reports no test: %v", out)
	}
	return got
}

// TestIssue3077_MutedYesSendsNothingAndNoSendsOne: the script passes with
// MUTED set to yes, and a second test with no sees one notification.
func TestIssue3077_MutedYesSendsNothingAndNoSendsOne(t *testing.T) {
	c := connect(t)
	out := test3077(c, source3077+`
def test_muted():
    """Nothing is sent while muted."""
    testing.set_run(variables = {"MUTED": "yes"})
    main()
    assert.eq(len(testing.outputs().notifies), 0)
    assert.eq(testing.outputs().log, "muted\n")

def test_not_muted():
    """One notification when not muted."""
    testing.set_run(variables = {"MUTED": "no"})
`+answer3077+`    main()
    assert.eq(len(testing.outputs().notifies), 1)
`)
	if !testsPassed(out) {
		t.Fatalf("the muted and unmuted tests did not both pass: %v", out)
	}
}

// TestIssue3077_EnvironmentOverridesADevRecording: a test that replays a draft
// recorded in dev and sets environment = "prod" reads prod, and its variables
// are the ones the test set.
func TestIssue3077_EnvironmentOverridesADevRecording(t *testing.T) {
	a := app3068(t)
	name := "acc-3077-env-" + unique1579()
	draft := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3068, "application": a.name})
	if draft["environment"] != "dev" {
		t.Fatalf("the draft did not run in dev: %v", draft)
	}
	recording, _ := draft["recording"].(string)
	out := a.admin.call("manage_script", map[string]any{"command": "test", "name": name, "source": source3068 + fmt.Sprintf(`
def test_dev():
    """The recording's own environment and variables."""
    testing.replay(%[1]q)
    main()
    assert.eq(testing.outputs().result["environment"], "dev")
    assert.eq(testing.outputs().result["page_size"], "50")

def test_prod():
    """prod, as the test sets it."""
    testing.replay(%[1]q)
    testing.set_run(environment = "prod", variables = {"PAGE_SIZE": "9000"})
    main()
    assert.eq(testing.outputs().result, {"environment": "prod", "page_size": "9000", "greeting": "none", "only_prod": "not here"})
`, recording)})
	if !testsPassed(out) {
		t.Fatalf("a test setting prod over a dev recording: %v", out)
	}
}

// TestIssue3077_ANumberFailsNamingTheVariable: a variable set to a number fails
// the test, naming it.
func TestIssue3077_ANumberFailsNamingTheVariable(t *testing.T) {
	c := connect(t)
	got := byName3077(t, test3077(c, source3077+`
def test_number():
    """A variable is text."""
    testing.set_run(variables = {"MUTED": 1})
    main()
    assert.eq(len(testing.outputs().notifies), 0)
`))["test_number"]
	failure, _ := got["failure"].(string)
	if got["passed"] != false || !strings.Contains(failure, "MUTED is int, not a string") {
		t.Fatalf("a number did not fail the test naming the variable: %v", got)
	}
}

// TestIssue3077_OneTestsValuesAreNotReadByTheNext: what one test sets is not
// read by the next.
func TestIssue3077_OneTestsValuesAreNotReadByTheNext(t *testing.T) {
	c := connect(t)
	out := test3077(c, source3077+`
def test_a_sets():
    """Sets a variable and the environment."""
    testing.set_run(variables = {"MUTED": "yes"}, environment = "prod")
    assert.eq(platform.env("MUTED"), "yes")
    assert.eq(platform.environment(), "prod")

def test_b_reads_its_own():
    """Reads neither."""
    assert.eq(platform.env("MUTED", "unset"), "unset")
    assert.eq(platform.environment(), None)
`)
	if !testsPassed(out) {
		t.Fatalf("a later test read what an earlier one set: %v", out)
	}
}

// TestIssue3077_ARunAndADraftReadTheirOwnVariables: a draft and a run of the
// application's endpoint read the application's variables as they do today.
func TestIssue3077_ARunAndADraftReadTheirOwnVariables(t *testing.T) {
	a := app3068(t)
	name := "acc-3077-run-" + unique1579()
	draft := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3068, "application": a.name})
	if asJSON(draft["result"]) != first3068 {
		t.Fatalf("a draft read %v, want %s", draft["result"], first3068)
	}
	alone := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3068})
	if got := asJSON(alone["result"]); got != `{"environment":null,"greeting":"none","only_prod":"not here","page_size":"500"}` {
		t.Errorf("a draft in no application read %s", got)
	}
	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "to dev"})
	a.wants2696(t, "dev", `"greeting":"hello"`)
	a.wants2696(t, "dev", `"env":"dev"`)
}
