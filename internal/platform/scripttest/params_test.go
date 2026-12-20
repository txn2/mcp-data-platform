package scripttest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// everyParam is one optional parameter of each type, with and without a
// default, beside a required one and one taken from the caller.
func everyParam() []script.Param {
	return []script.Param{
		{Name: "store", Type: script.ParamTypeString, Required: true},
		{Name: "s", Type: script.ParamTypeString},
		{Name: "s_d", Type: script.ParamTypeString, Default: "west"},
		{Name: "i", Type: script.ParamTypeInt},
		{Name: "i_d", Type: script.ParamTypeInt, Default: 100},
		{Name: "f", Type: script.ParamTypeFloat},
		{Name: "f_d", Type: script.ParamTypeFloat, Default: 1.5},
		{Name: "b", Type: script.ParamTypeBool},
		{Name: "b_d", Type: script.ParamTypeBool, Default: true},
		{Name: "d", Type: script.ParamTypeDate},
		{Name: "d_d", Type: script.ParamTypeDate, Default: "2026-01-02"},
		{Name: "e", Type: script.ParamTypeEnum, Values: []string{"daily", "weekly"}},
		{Name: "e_d", Type: script.ParamTypeEnum, Values: []string{"daily", "weekly"}, Default: "daily"},
		{Name: "c", Type: script.ParamTypeConnection},
		{Name: "l", Type: script.ParamTypeList, Items: script.ParamTypeString},
		{Name: "l_d", Type: script.ParamTypeList, Items: script.ParamTypeInt, Default: []any{1, 2}},
		{Name: "r", Type: script.ParamTypeDateRange},
	}
}

// A test that sets one parameter reads every other optional one as a run given
// the same argument does (#3067).
func TestSetRunBindsParametersAsARunDoes(t *testing.T) {
	bound, err := script.BindParams(everyParam(), map[string]any{"store": "north"})
	require.NoError(t, err)
	// A run reads its parameters back from its row, as JSON.
	row, err := json.Marshal(bound)
	require.NoError(t, err)
	quoted, err := json.Marshal(string(row))
	require.NoError(t, err)

	report := runDeclaring(t, `def main():
    """Returns what it reads."""
    platform.result({"params": json.encode(run.params)})

def test_binds():
    testing.set_run(params = {"store": "north"})
    main()
    assert.eq(json.decode(testing.outputs().result["params"]), json.decode(`+string(quoted)+`))
    assert.eq(run.params["i"], 0)
    assert.eq(run.params["l"], [])
    assert.eq(run.params["i_d"], 100)
`, everyParam())
	assert.True(t, allPassed(report), report.Tests[0].Failure)
}

// What the test sets is checked and coerced as a run's value is, and what it
// may leave out stays out.
func TestSetRunChecksWhatATestSets(t *testing.T) {
	params := append(everyParam(), script.Param{Name: "tenant", Type: script.ParamTypeString, Bind: "caller.tenant"})
	for body, want := range map[string]string{
		`testing.set_run(params = {"stor": "north"})`:  `this script has no parameter "stor" (unknown parameter); it declares parameters "store", "s", "s_d"`,
		`testing.set_run(params = {"i": "many"})`:      `parameter "i"`,
		`testing.set_run(params = {"e": "yearly"})`:    `parameter "e"`,
		`testing.set_run(params = {"store": None})`:    `parameter "store" is required`,
		"testing.set_run(params = {})\n    store()":    `"store"`,
		"testing.set_run(params = {})\n    tenant()":   `"tenant"`,
		`testing.set_run(params = {"i": "7"})`:         "",
		`testing.set_run(params = {"tenant": "acme"})`: "",
		`testing.set_run(params = {})`:                 "",
	} {
		report := runDeclaring(t, `def store():
    """Reads the required parameter."""
    return run.params["store"]

def tenant():
    """Reads the caller's parameter."""
    return run.params["tenant"]

def test_it():
    `+body+`
    assert.eq(run.params["s_d"], "west")
`, params)
		require.Len(t, report.Tests, 1)
		if want == "" {
			assert.True(t, report.Tests[0].Passed, "%s: %s", body, report.Tests[0].Failure)
			continue
		}
		assert.False(t, report.Tests[0].Passed, body)
		assert.Contains(t, report.Tests[0].Failure, want, body)
	}
}

// A published name is checked against what the script writes, so a misspelled
// one does not pass without a word (#3065).
func TestAPublishedNameNothingLookedForIsNoted(t *testing.T) {
	for name, noted := range map[string]bool{
		"weekly": false, "tables": false, "gone": true, "archive": true,
		"0b5f2a52-7a64-4f0e-9d46-0b1c1f5c8e11":                    false,
		"https://platform.example.com/portal/assets/abc":          false,
		"0B5F2A52-7A64-4F0E-9D46-0B1C1F5C8E11 and something else": true,
	} {
		report := runDeclared(t, `def main():
    """Files the week and tells the buyers."""
    platform.export("weekly", "<h1>Week</h1>", format = "html")
    platform.export("archive", "<h1>Week</h1>", format = "html", destination = "resources", key = "drops/week.html")
    platform.call("trino_export", {"name": "tables", "sql": "SELECT 1"})
    platform.publish(people = ["dana@example.com"], name = `+quote(name)+`)

def test_publishes():
    testing.answer("trino_export", {}, {"asset_id": "a1"})
    testing.answer("notify", {}, {"ok": True})
    main()
    assert.eq(testing.outputs().exports[0].body, "<h1>Week</h1>")
`)
		require.True(t, allPassed(report), "%s: %s", name, report.Tests[0].Failure)
		notes := strings.Join(report.Tests[0].Notes, "\n")
		if noted {
			assert.Contains(t, notes, quote(name)+" was not checked", name)
		} else {
			assert.NotContains(t, notes, "was not checked: this test", name)
		}
	}
}

func quote(s string) string {
	out, _ := json.Marshal(s)
	return string(out)
}
