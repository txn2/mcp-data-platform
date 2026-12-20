//go:build integration

package acceptance

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3067: testing.set_run binds a test's parameters as a run
// binds its arguments.
//
// Wire forms: run_script's args and a draft's are a JSON object, its values
// sent as each parameter type's own JSON form: a string, a number, a boolean,
// a list and an object. manage_script's params is a JSON array of objects.
// testing.set_run takes a Starlark dict, which is no wire form.

// params3067 is a required parameter and an optional one of each type, with
// and without a default.
func params3067() []any {
	params := []any{map[string]any{"name": "store", "type": "string", "required": true}}
	for _, p := range []struct {
		name, typ string
		def       any
		more      map[string]any
	}{
		{"s", "string", "west", nil},
		{"i", "int", 100, nil},
		{"f", "float", 1.5, nil},
		{"b", "bool", true, nil},
		{"d", "date", "2026-01-02", nil},
		{"e", "enum", "weekly", map[string]any{"values": []string{"daily", "weekly"}}},
		{"c", "connection", handlerConnection, nil},
		{"l", "list", []any{"a", "b"}, map[string]any{"items": "string"}},
		{"r", "date_range", map[string]any{"from": "2026-01-01", "to": "2026-01-31"}, nil},
	} {
		bare := map[string]any{"name": p.name, "type": p.typ}
		for k, v := range p.more {
			bare[k] = v
		}
		full := map[string]any{"name": p.name + "_default", "type": p.typ, "default": p.def}
		for k, v := range p.more {
			full[k] = v
		}
		if slices.Contains([]string{"date", "enum", "connection", "date_range"}, p.typ) {
			bare["default"] = p.def // an optional one of these must declare a default
		}
		params = append(params, bare, full)
	}
	return params
}

const source3067 = `def main():
    """Returns every parameter it reads, and what type each is."""
    platform.result({"params": json.encode(run.params), "types": json.encode({k: type(v) for k, v in run.params.items()})})
`

// TestIssue3067_ATestReadsWhatARunReads: a run and a test given the same
// arguments read equal run.params, of equal types, for a parameter of each
// type, omitted and set, with a default and without.
func TestIssue3067_ATestReadsWhatARunReads(t *testing.T) {
	c := connect(t)
	name := "acc-3067-" + unique1579()
	c.saveScript(map[string]any{"command": "create", "name": name, "source": source3067, "params": params3067()}, map[string]any{"store": "north"})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })

	for label, args := range map[string]struct {
		wire     map[string]any
		starlark string
	}{
		"one set": {map[string]any{"store": "north"}, `{"store": "north"}`},
		"every type set": {
			map[string]any{"store": "north", "s": "x", "i": 7, "f": 2, "b": true, "d": "2026-03-04", "e": "daily", "c": handlerConnection, "l": []any{"z"}, "r": map[string]any{"from": "2026-02-01", "to": "2026-02-02"}},
			`{"store": "north", "s": "x", "i": 7, "f": 2, "b": True, "d": "2026-03-04", "e": "daily", "c": "` + handlerConnection + `", "l": ["z"], "r": {"from": "2026-02-01", "to": "2026-02-02"}}`,
		},
		"a value coerced": {map[string]any{"store": "north", "i": "7"}, `{"store": "north", "i": "7"}`},
	} {
		run := c.call("run_script", map[string]any{"name": name, "args": args.wire, "wait_seconds": 60})
		result := asMap(run["result"])
		read, _ := result["params"].(string)
		types, _ := result["types"].(string)
		if run["status"] != "succeeded" || read == "" || types == "" {
			t.Fatalf("%s: the run: %v", label, run)
		}
		if label == "one set" {
			for _, want := range []string{`"i":0`, `"b":false`, `"l":[]`, `"s":""`, `"i_default":100`, `"s_default":"west"`, `"b_default":true`} {
				if !strings.Contains(read, want) {
					t.Errorf("a run given one argument read %s, want %s in it", read, want)
				}
			}
		}
		out := test3067(c, fmt.Sprintf(`
def test_reads():
    """The run's own parameters."""
    testing.set_run(params = %s)
    main()
    out = testing.outputs().result
    assert.eq(json.decode(out["params"]), json.decode(%q))
    assert.eq(json.decode(out["types"]), json.decode(%q))
`, args.starlark, read, types))
		if !testsPassed(out) {
			t.Errorf("%s: a test and a run read different parameters: %v", label, out)
		}
	}
}

// test3067 runs a test of source3067 without saving it.
func test3067(c *client, test string) map[string]any {
	c.t.Helper()
	return c.call("manage_script", map[string]any{
		"command": "test", "name": "acc-3067-test-" + unique1579(), "source": source3067 + test, "params": params3067(),
	})
}

// TestIssue3067_ANameTheScriptDoesNotDeclareFailsTheTest, as it fails a run.
func TestIssue3067_ANameTheScriptDoesNotDeclareFailsTheTest(t *testing.T) {
	c := connect(t)
	out := test3067(c, `
def test_misspells():
    """Sets a parameter there is none of."""
    testing.set_run(params = {"stor": "north"})
    main()
`)
	failure := fmt.Sprint(firstTest1939(t, out)["failure"])
	if out["ok"] == true || !strings.Contains(failure, `"stor"`) {
		t.Fatalf("a test that set an undeclared name: %v", out)
	}
	for _, p := range params3067() {
		if name := fmt.Sprint(asMap(p)["name"]); !strings.Contains(failure, `"`+name+`"`) {
			t.Errorf("the failure does not list the declared %q: %s", name, failure)
		}
	}
}

// TestIssue3067_ARequiredParameterIsNeededOnlyWhereItIsRead: a test leaves out
// what its branch does not read, and one that reads it fails naming it.
func TestIssue3067_ARequiredParameterIsNeededOnlyWhereItIsRead(t *testing.T) {
	c := connect(t)
	for body, want := range map[string]string{
		`assert.eq(run.params["i_default"], 100)`: "",
		`assert.eq(run.params["store"], "north")`: `"store"`,
	} {
		out := test3067(c, `
def test_branch():
    """Sets nothing it does not need."""
    testing.set_run(params = {})
    `+body+"\n")
		first := firstTest1939(t, out)
		if want == "" && first["passed"] != true {
			t.Errorf("a required parameter nothing reads failed the test: %v", first)
		}
		if want != "" && (first["passed"] == true || !strings.Contains(fmt.Sprint(first["failure"]), want)) {
			t.Errorf("reading the required parameter it left out: %v", first)
		}
	}
}

// TestIssue3067_HelpSaysWhatAnOmittedParameterReadsAs.
func TestIssue3067_HelpSaysWhatAnOmittedParameterReadsAs(t *testing.T) {
	_, text, err := connect(t).callRaw("manage_script", map[string]any{"command": "help"})
	if err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(strings.NewReplacer(`\n`, " ", `\"`, `"`).Replace(text)), " ")
	for _, want := range []string{"an omitted optional parameter is its default", "0 (int)", "0.0 (float)", "False (bool)", "[] (list)"} {
		if !strings.Contains(help, want) {
			t.Errorf("help does not say %q", want)
		}
	}
}
