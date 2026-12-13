//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3010: a draft lists the functions that spent the most
// steps, slow before fast; a draft stopped at its step limit names slow in
// its failure; command=test reports each test's steps and the functions
// every test spent the most in, and a test bounds its own steps with
// assert.lt(testing.steps(), bound), which fails when the bound is passed.
// The portal's dry run answers the same list.
//
// Wire forms: manage_script run_draft and test take command, name and source
// as JSON strings; the portal's dry run takes a JSON object body, sent empty.
// No parameter admits a second form.

const source3010 = `N = 60

def slow(n):
    """Every pair of n."""
    total = 0
    for i in range(n):
        for j in range(n):
            total += i * j
    return total

def fast(n):
    """One more than n."""
    return n + 1

def main():
    """Both, slow over N."""
    platform.result({"slow": slow(N), "fast": fast(1)})
`

const tests3010 = `
def test_both():
    """Both run, inside the bound."""
    main()
    assert.eq(testing.outputs().result["fast"], 2)
    assert.lt(testing.steps(), 200000)

def test_too_tight():
    """A bound slow passes."""
    main()
    assert.lt(testing.steps(), 100)
`

// functions3010 reads the names in a steps_by_function list, in order.
func functions3010(t *testing.T, list any) []string {
	t.Helper()
	items, _ := list.([]any)
	names := make([]string, 0, len(items))
	for _, it := range items {
		f, _ := it.(map[string]any)
		name, _ := f["function"].(string)
		names = append(names, name)
	}
	return names
}

// slowBeforeFast fails unless slow is first and fast is listed after it.
func slowBeforeFast(t *testing.T, what string, list any) {
	t.Helper()
	names := functions3010(t, list)
	if len(names) < 2 || names[0] != "slow" || !strings.Contains(strings.Join(names, ","), "fast") {
		t.Fatalf("%s: steps_by_function = %v; want slow first, then fast", what, asJSON(list))
	}
	items, _ := list.([]any)
	first, _ := items[0].(map[string]any)
	if calls, _ := first["calls"].(float64); calls < 1 {
		t.Fatalf("%s: slow's calls = %v", what, first["calls"])
	}
}

func TestIssue3010_ADraftListsSlowBeforeFast(t *testing.T) {
	c := connect(t)
	name := "acc3010-" + unique1579()
	got := c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3010})
	slowBeforeFast(t, "run_draft", got["steps_by_function"])
}

func TestIssue3010_ADraftAtItsStepLimitNamesSlow(t *testing.T) {
	c := connect(t)
	res, text, err := c.callRaw("manage_script", map[string]any{
		"command": "run_draft", "name": "acc3010-" + unique1579(), "source": strings.Replace(source3010, "N = 60", "N = 5000", 1),
	})
	if err != nil {
		t.Fatalf("run_draft: %v", err)
	}
	if !strings.Contains(text, "execution-step limit") || !strings.Contains(text, "the functions that spent the most steps: slow (") {
		t.Fatalf("the step-limit failure does not name slow (error %v): %s", res.IsError, text)
	}
}

func TestIssue3010_TestsReportTheirStepsAndABoundFails(t *testing.T) {
	c := connect(t)
	got, text, err := c.callRaw("manage_script", map[string]any{"command": "test", "name": "acc3010-" + unique1579(), "source": source3010 + tests3010})
	if err != nil || got.IsError {
		t.Fatalf("test: %v %s", err, text)
	}
	out := map[string]any{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("command=test answered no JSON object: %v %s", err, text)
	}
	slowBeforeFast(t, "command=test", out["steps_by_function"])
	tests, _ := out["tests"].([]any)
	byName := map[string]map[string]any{}
	for _, it := range tests {
		r, _ := it.(map[string]any)
		n, _ := r["name"].(string)
		byName[n] = r
	}
	if steps, _ := byName["test_both"]["steps"].(float64); steps <= 0 || byName["test_both"]["passed"] != true {
		t.Fatalf("test_both: %v", byName["test_both"])
	}
	tight := byName["test_too_tight"]
	failure, _ := tight["failure"].(string)
	if tight["passed"] != false || !strings.Contains(failure, "assert.lt") || !strings.Contains(failure, "is not less than 100") {
		t.Fatalf("a bound passed does not fail the test: %v", tight)
	}
}

func TestIssue3010_ThePortalsDryRunListsTheFunctions(t *testing.T) {
	c := connect(t)
	name := "acc3010-" + unique1579()
	c.saveScript(map[string]any{"command": "create", "name": name, "source": source3010}, nil)
	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	id, _ := got["id"].(string)
	status, body := c.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/dry-run", jsonBody(t, map[string]any{}))
	if status != http.StatusOK {
		t.Fatalf("dry run: %d %v", status, body)
	}
	slowBeforeFast(t, "the portal's dry run", body["steps_by_function"])
}
