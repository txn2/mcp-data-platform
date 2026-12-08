package scriptlint

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
)

// clean is a script that passes every rule, the base each case below breaks.
const clean = `"""A daily report."""

CONNECTION = "primary"

def fetch(day):
    """Reads one day's orders."""
    return platform.query(
        "SELECT region, total FROM orders WHERE day = DATE :day",
        connection = CONNECTION,
        params = {"day": day},
    )["rows"]

def main():
    """Exports yesterday's orders."""
    since = run.state.get("since", "2026-01-01")
    rows = fetch(since)
    platform.export(name = "orders", rows = rows, format = "csv")
    platform.save_state({"since": since})
`

func rules(res Result) []string {
	out := make([]string, 0, len(res.Findings))
	for _, f := range res.Findings {
		out = append(out, f.Rule)
	}
	return out
}

func TestCheck_CleanScriptPasses(t *testing.T) {
	res := Check(clean)
	assert.Empty(t, res.Findings)
	assert.Empty(t, res.Refused)
	assert.Equal(t, clean, res.Source, "already formatted source is stored byte for byte")
}

// TestCheck_SaveStateBeforeFailWarnsAndSaves is #2002's rule: a fail()
// reached after platform.save_state is a warning, reported and never refused,
// and a fail() before any save_state, or in another function, is nothing.
func TestCheck_SaveStateBeforeFailWarnsAndSaves(t *testing.T) {
	src := strings.Replace(clean, `    platform.save_state({"since": since})
`, `    platform.save_state({"since": since})
    if not rows:
        fail("nothing exported")
`, 1)
	res := Check(src)
	assert.Empty(t, res.Refused, "a warning never refuses a save")
	require.Len(t, res.Warnings, 1)
	assert.Equal(t, RuleStateDiscardedOnFail, res.Warnings[0].Rule)
	assert.Equal(t, scriptrun.SeverityWarning, res.Warnings[0].Severity)
	assert.Contains(t, res.Warnings[0].Hint, "platform.checkpoint")
	assert.Equal(t, res.Warnings, res.Findings)

	before := strings.Replace(clean, `    rows = fetch(since)
`, `    rows = fetch(since)
    if not rows:
        fail("nothing to export")
`, 1)
	assert.Empty(t, Check(before).Findings, "fail() before the save loses nothing")
}

// TestCheck_AnAutomationThatReleasesIsWarned is #2939's rule: a script that
// releases a site or an application is told to keep the page's data apart from
// its release, and is saved.
func TestCheck_AnAutomationThatReleasesIsWarned(t *testing.T) {
	with := func(call string) Result {
		return Check(strings.Replace(clean, "    platform.save_state(", "    "+call+"\n    platform.save_state(", 1))
	}
	for _, call := range []string{
		`platform.call("manage_site", {"command": "publish", "site": "docs"})`,
		`platform.call("manage_site", {"command": "promote", "site": "docs"})`,
		`platform.call("manage_application", args = {"command": "release", "application": "shop"})`,
	} {
		res := with(call)
		assert.Empty(t, res.Refused, call)
		require.Len(t, res.Warnings, 1, call)
		assert.Equal(t, RuleAutomationReleases, res.Warnings[0].Rule)
		assert.Contains(t, res.Warnings[0].Hint, "replace_content")
	}
	for _, call := range []string{
		`platform.call("manage_site", {"command": "status", "site": "docs"})`,
		`platform.call("manage_resource", {"command": "publish"})`,
		`platform.call("manage_site", {"site": "docs"})`,
	} {
		assert.Empty(t, with(call).Warnings, call)
	}
}

// Each rule, one script that breaks it: refused with the rule, a line and a
// hint, on a script created since the gates.
func TestCheck_EachRuleRefusesANewScript(t *testing.T) {
	deep := "def main():\n    \"\"\"Nests.\"\"\"\n    for a in [1]:\n        for b in [a]:\n            if b:\n                if a:\n                    if b > 1:\n                        print(a, b)\n"
	lines := make([]string, 0, 25)
	lines = append(lines, "def main():", `    """Branches."""`, `    x = run.params["x"]`)
	for i := range 11 {
		lines = append(lines, fmt.Sprintf("    if x == %d:", i), fmt.Sprintf("        print(%d)", i))
	}
	branches := strings.Join(lines, "\n") + "\n"
	long := "def main():\n    \"\"\"Is long.\"\"\"\n" + strings.Repeat("    print(1)\n", MaxStatements+1)
	cognitiveSrc := "def main():\n    \"\"\"Nests conditions.\"\"\"\n    for a in run.params[\"a\"]:\n        if a and a > 1 or a < 0:\n            for b in range(a):\n                if b:\n                    print(1 if b else 2)\n                elif a:\n                    print(3)\n                else:\n                    print(4)\n"
	cases := map[string]struct {
		src  string
		rule string
		line int
	}{
		"library names platform":           {"\"\"\"Doc.\"\"\"\n\ndef rows():\n    \"\"\"Doc.\"\"\"\n    return platform.query(\"SELECT 1\")\n", RuleLibraryEffect, 5},
		"library names run":                {"def day():\n    \"\"\"Doc.\"\"\"\n    return run.params[\"day\"]\n", RuleLibraryEffect, 3},
		"main takes params":                {"def main(x):\n    \"\"\"Doc.\"\"\"\n    print(x)\n", RuleEntryPoint, 1},
		"handle takes no request":          {"def handle():\n    \"\"\"Doc.\"\"\"\n    return {\"status\": 200}\n", RuleEntryPoint, 1},
		"form_spec takes two":              {"def form_spec(req, x):\n    \"\"\"Doc.\"\"\"\n    return {}\n", RuleEntryPoint, 1},
		"form_submit takes one":            {"def form_submit(req):\n    \"\"\"Doc.\"\"\"\n    return None\n", RuleEntryPoint, 1},
		"work at top level":                {clean + "\nprint(\"hi\")\n", RuleTopLevelWork, 20},
		"top-level call value":             {"X = run.params[\"a\"]\n\n" + clean, RuleTopLevelWork, 1},
		"cyclomatic":                       {branches, RuleCyclomatic, 1},
		"cognitive":                        {cognitiveSrc, RuleCognitive, 1},
		"function length":                  {long, RuleFunctionLength, 1},
		"nesting":                          {deep, RuleNestingDepth, 7},
		"unused variable":                  {"def main():\n    \"\"\"Doc.\"\"\"\n    x = 1\n", RuleUnusedVariable, 3},
		"unused parameter":                 {strings.Replace(clean, "def fetch(day):", "def fetch(day, limit):", 1), RuleUnusedParameter, 5},
		"shadowed predeclared":             {"def main():\n    \"\"\"Doc.\"\"\"\n    json = 1\n    print(json)\n", RuleShadowedName, 3},
		"missing docstring":                {strings.Replace(clean, "    \"\"\"Reads one day's orders.\"\"\"\n", "", 1), RuleMissingDocstring, 5},
		"sql from values":                  {"def main():\n    \"\"\"Doc.\"\"\"\n    day = run.params[\"day\"]\n    platform.query(\"SELECT 1 WHERE d = '\" + day + \"'\")\n", RuleSQLFromValues, 4},
		"sql via a variable":               {"def main():\n    \"\"\"Doc.\"\"\"\n    sql = \"SELECT %s\" % run.params[\"c\"]\n    platform.query(sql)\n", RuleSQLFromValues, 4},
		"sql .format":                      {"def main():\n    \"\"\"Doc.\"\"\"\n    platform.query(sql = \"SELECT {}\".format(run.params[\"c\"]))\n", RuleSQLFromValues, 3},
		"sql into execute":                 {"def main():\n    \"\"\"Doc.\"\"\"\n    platform.execute(\"DELETE FROM t WHERE id = \" + run.params[\"id\"])\n", RuleSQLFromValues, 3},
		"sql into trino_query":             {"def main():\n    \"\"\"Doc.\"\"\"\n    platform.call(\"trino_query\", {\"sql\": \"SELECT \" + run.params[\"c\"]})\n", RuleSQLFromValues, 3},
		"sql into trino_execute via names": {"def main():\n    \"\"\"Doc.\"\"\"\n    sql = \"DELETE FROM t WHERE id = %s\" % run.params[\"id\"]\n    args = {\"connection\": \"acme\", \"sql\": sql}\n    platform.call(tool = \"trino_execute\", args = args)\n", RuleSQLFromValues, 5},
		"call in loop":                     {"def main():\n    \"\"\"Doc.\"\"\"\n    for r in run.params[\"ids\"]:\n        platform.call(\"x\", {\"id\": r})\n", RuleCallInLoop, 4},
		"call in comprehension":            {"def main():\n    \"\"\"Doc.\"\"\"\n    print([platform.query(\"SELECT :i\", params = {\"i\": i}) for i in run.params[\"ids\"]])\n", RuleCallInLoop, 3},
		"save without read":                {"def main():\n    \"\"\"Doc.\"\"\"\n    platform.save_state({\"a\": 1})\n", RuleStateWithoutRead, 3},
		"bad % format":                     {"def main():\n    \"\"\"Doc.\"\"\"\n    print(\"%y\" % 1)\n", RuleInvalidFormat, 3},
		"bad .format spec":                 {"def main():\n    \"\"\"Doc.\"\"\"\n    print(\"{:q}\".format(1))\n", RuleInvalidFormat, 3},
		"bad format constant":              {"FMT = \"{:{w}}\"\n\ndef main():\n    \"\"\"Doc.\"\"\"\n    print(FMT.format(1, w = 2))\n", RuleInvalidFormat, 5},
		"lookahead pattern":                {"def main():\n    \"\"\"Doc.\"\"\"\n    print(re.search(\"a(?=b)\", \"ab\"))\n", RuleInvalidPattern, 3},
		"backreference pattern":            {"PAT = \"(a)\\\\1\"\n\ndef main():\n    \"\"\"Doc.\"\"\"\n    print(re.compile(PAT))\n", RuleInvalidPattern, 5},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.True(t, scriptrun.Validate(tc.src).OK, "the case must be a runnable script: %+v", scriptrun.Validate(tc.src).Findings)
			res := Check(tc.src)
			var hit *scriptrun.Finding
			for i, f := range res.Refused {
				if f.Rule == tc.rule {
					hit = &res.Refused[i]
				}
			}
			require.NotNil(t, hit, "want %s refused, got %v", tc.rule, rules(res))
			assert.Equal(t, tc.line, hit.Line)
			assert.NotEmpty(t, hit.Hint)
			assert.Equal(t, scriptrun.SeverityError, hit.Severity)
		})
	}
}

// What the rules deliberately leave alone.
func TestCheck_WhatIsNotAFinding(t *testing.T) {
	for name, src := range map[string]string{
		"a page loop over range": "def main():\n    \"\"\"Pages.\"\"\"\n    for _ in range(5):\n        page = platform.call(\"x\", {})\n        if not page:\n            break\n",
		"a library":              "\"\"\"Doc.\"\"\"\n\nX = 1\n\ndef double(n):\n    \"\"\"Doubles n.\"\"\"\n    return n * 2\n",
		"sql to another tool":    "def main():\n    \"\"\"Doc.\"\"\"\n    platform.call(\"api_invoke_endpoint\", {\"sql\": \"a\" + run.params[\"c\"]})\n",
		"computed tool name":     "def main():\n    \"\"\"Doc.\"\"\"\n    platform.call(run.params[\"t\"], {\"sql\": \"a\" + run.params[\"c\"]})\n",
		"execute from constants": "TABLE = \"sales.orders\"\n\ndef main():\n    \"\"\"Doc.\"\"\"\n    platform.execute(\"DELETE FROM \" + TABLE)\n",
		"sql from constants":     "TABLE = \"sales.orders\"\n\ndef main():\n    \"\"\"Doc.\"\"\"\n    platform.query(\"SELECT * FROM \" + TABLE)\n",
		"underscore names":       "def helper(_unused):\n    \"\"\"Doc.\"\"\"\n    return 1\n\ndef main():\n    \"\"\"Doc.\"\"\"\n    for _ in [1]:\n        print(helper(2))\n",
		"augmented assignment":   "def main():\n    \"\"\"Doc.\"\"\"\n    n = 0\n    n += 1\n",
		"closure use":            "def main():\n    \"\"\"Doc.\"\"\"\n    n = 2\n    f = lambda x: x * n\n    print(f(1))\n",
		"supported formats":      "def main():\n    \"\"\"Doc.\"\"\"\n    print(\"%%%02X %-5s\" % (10, \"a\"), \"{:>8.2f}\".format(1.5), date.format(\"2026-01-01\", \"YYYY\"))\n",
		"computed formats":       "def main():\n    \"\"\"Doc.\"\"\"\n    f = run.params[\"f\"]\n    print(f % 1, f.format(1), re.search(f, \"a\"))\n",
		"valid patterns":         "def main():\n    \"\"\"Doc.\"\"\"\n    print(re.sub(\"(?i)a(b)\", r\"\\1\", \"AB\"), re.split(\",\", \"a,b\"), re.escape(\"(\"))\n",
		"constants and load":     "\"\"\"Doc.\"\"\"\n\nA = [1, -2, {\"k\": (3, 4)}]\nB = A[0] + 2 if True else 3\nC = lambda x: x\n\ndef main():\n    \"\"\"Doc.\"\"\"\n    print(A, B, C(1))\n",
	} {
		t.Run(name, func(t *testing.T) {
			res := Check(src)
			assert.Empty(t, res.Findings, "%v", res.Findings)
		})
	}
}

// A source written before the gates (work at the top level, a host call in a
// loop) is held to every rule: each finding is an error and refuses the save.
func TestCheck_EveryFindingRefuses(t *testing.T) {
	src := "rows = platform.query(\"SELECT 1\")[\"rows\"]\nfor r in rows:\n    platform.call(\"x\", {\"id\": r})\n"
	res := Check(src)
	require.NotEmpty(t, res.Findings)
	assert.Equal(t, res.Findings, res.Refused)
	rules := map[string]bool{}
	for _, f := range res.Findings {
		assert.Equal(t, scriptrun.SeverityError, f.Severity)
		rules[f.Rule] = true
	}
	assert.True(t, rules[RuleTopLevelWork], "%v", res.Findings)
	assert.True(t, rules[RuleCallInLoop], "%v", res.Findings)
}

// Check stores the formatted source and lints what it stores.
func TestCheck_FormatsBeforeLinting(t *testing.T) {
	src := "def main():\n  '''Doc.'''\n  platform.export(name='x',rows=[1,2],format='csv')\n"
	res := Check(src)
	assert.Equal(t, "def main():\n    \"\"\"Doc.\"\"\"\n    platform.export(name = \"x\", rows = [1, 2], format = \"csv\")\n", res.Source)
	assert.Empty(t, res.Findings)
}

func TestCheck_UnparseableSourceHasNoLintFindings(t *testing.T) {
	assert.Empty(t, Check("def main(:\n").Findings)
	assert.Empty(t, Check("   ").Findings)
}

// A script that defines handle(req) and no main() is an endpoint's script,
// not a library: it may name platform, since a request runs it (#2172).
func TestCheck_AHandlerWithoutMainIsNotALibrary(t *testing.T) {
	src := "def handle(req):\n    \"\"\"Answers a lookup.\"\"\"\n    return {\"status\": 200, \"json\": platform.query(\"SELECT 1\")}\n"
	res := Check(src)
	assert.NotContains(t, rules(res), RuleLibraryEffect)
	assert.NotContains(t, rules(res), RuleEntryPoint)
}

// A policy's or a transform's script, decide(call) or transform(call, result)
// and no main(), is run by the platform and is not a library (#2852). A helper
// of either name taking other parameters, beside a main(), is a helper and
// checked for nothing.
func TestCheck_APolicyOrTransformWithoutMainIsNotALibrary(t *testing.T) {
	for _, src := range []string{
		"def decide(call):\n    \"\"\"Allows.\"\"\"\n    return platform.allow() if call else platform.deny(\"none\")\n",
		"def transform(call, result):\n    \"\"\"Passes.\"\"\"\n    return result if call else platform.allow()\n",
	} {
		res := Check(src)
		assert.NotContains(t, rules(res), RuleLibraryEffect, src)
		assert.NotContains(t, rules(res), RuleEntryPoint, src)
	}
	helper := Check("def main():\n    \"\"\"Runs.\"\"\"\n    print(transform([1]))\n\ndef transform(rows):\n    \"\"\"Shapes.\"\"\"\n    return rows\n")
	assert.NotContains(t, rules(helper), RuleEntryPoint)
}

// declared is the line a Site routing script declares its integration with.
const declared = "INTEGRATION = \"site_routing\"\n\n"

// A Site routing script, INTEGRATION = "site_routing", route(req) and no
// main(), is run by the platform and is not a library: it may name platform
// (#2659, #2683). Its route with other parameters is refused naming its
// contract.
func TestCheck_ARouteWithoutMainIsNotALibrary(t *testing.T) {
	res := Check(declared + "def route(req):\n    \"\"\"Routes.\"\"\"\n    return {\"a\": platform.query(\"SELECT 1\")}\n")
	assert.NotContains(t, rules(res), RuleLibraryEffect)
	assert.NotContains(t, rules(res), RuleEntryPoint)
	unused := Check(declared + "def route(req):\n    \"\"\"Routes nothing.\"\"\"\n    return {}\n")
	assert.NotContains(t, rules(unused), RuleUnusedParameter, "the platform passes req whether route reads it or not")
	bad := Check(declared + "def route(req, extra):\n    \"\"\"Routes.\"\"\"\n    return {}\n")
	assert.Contains(t, rules(bad), RuleEntryPoint)
}

// A helper named route in a script declaring no integration is a helper
// (#2683): a script with main() and route(a, b) saves, and its route is not
// checked for the request's parameter.
func TestCheck_ARouteHelperIsAHelper(t *testing.T) {
	res := Check("def main():\n    \"\"\"Runs.\"\"\"\n    print(route(1, 2))\n\ndef route(a, b):\n    \"\"\"Adds.\"\"\"\n    return a + b\n")
	assert.NotContains(t, rules(res), RuleEntryPoint)
}

// A declaration names an integration the platform has, and its function.
func TestCheck_AnIntegrationDeclarationIsChecked(t *testing.T) {
	unknown := Check("INTEGRATION = \"dns\"\n\ndef main():\n    \"\"\"Runs.\"\"\"\n    print(1)\n")
	assert.Contains(t, rules(unknown), RuleEntryPoint)
	missing := Check(declared + "def main():\n    \"\"\"Runs.\"\"\"\n    print(1)\n")
	assert.Contains(t, rules(missing), RuleEntryPoint)
}

// A form script, form_spec(req) and form_submit(req, values) and no main(),
// is an endpoint's script, not a library (#2176).
func TestCheck_AFormWithoutMainIsNotALibrary(t *testing.T) {
	src := "def form_spec(req):\n    \"\"\"The form.\"\"\"\n    return {\"fields\": platform.query(\"SELECT 1\")}\n\n" +
		"def form_submit(req, values):\n    \"\"\"Accepts.\"\"\"\n    return None\n"
	res := Check(src)
	assert.NotContains(t, rules(res), RuleLibraryEffect)
	assert.NotContains(t, rules(res), RuleEntryPoint)
	assert.NotContains(t, rules(res), RuleUnusedParameter, "the platform passes req and values whether a handler reads them or not")
	other := Check("def main():\n    \"\"\"Runs.\"\"\"\n    helper(1)\n\ndef helper(x):\n    \"\"\"Ignores x.\"\"\"\n    return 1\n")
	assert.Contains(t, rules(other), RuleUnusedParameter, "any other function's unused parameter is still a finding")
}
