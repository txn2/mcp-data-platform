//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #3115: a script test starts a declared answer from
// testing.sample(tool, action), an answer the tool's contract already holds.
// Used unchanged it passes the check; with a field overridden it still passes
// and the script reads the override; an unknown tool or action is refused
// naming the ones that declare an answer; and an answer missing three
// required fields is refused once, naming all three, testing.sample and the
// error= form. These run through manage_script test on the running platform,
// over a recording of a draft that read a real asset.
//
// Wire forms: manage_script's command, name and source are strings, each
// admitting one form and sent as a literal tools/call parameter.
// testing.sample's and testing.answer's arguments are Starlark inside source.

// source3115 reads the asset and reports its name.
const source3115 = `ASSET = %q

def main():
    """Reports an asset's name."""
    a = platform.call("manage_asset", {"action": "get", "asset_id": ASSET})
    platform.result({"name": a["name"]})
`

// test3115 is one test over recording with body after the replay.
func test3115(recording, body string) string {
	return fmt.Sprintf(`
def test_reads_the_name():
    """The asset's name is reported."""
    testing.replay(%q)
%s
`, recording, body)
}

// setup3115 saves an asset and drafts the script that reads it, answering
// the source and the draft's recording.
func setup3115(t *testing.T, c *client) (name, source, recording string) {
	t.Helper()
	asset := saveAsset2502(t, c, "acc-3115-"+unique1579(), "text/markdown", "# Acceptance 3115\n", nil)
	name = "acc-3115-" + unique1579()
	source = fmt.Sprintf(source3115, asset)
	return name, source, draft1939(t, c, name, source)
}

// tested3115 runs the script's test and answers the first test's report.
func tested3115(t *testing.T, c *client, name, source string) (bool, string) {
	t.Helper()
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source})
	first := firstTest1939(t, out)
	failure, _ := first["failure"].(string)
	return out["ok"] == true && first["passed"] == true, failure
}

func TestIssue3115_ASampleUsedUnchangedPassesTheContract(t *testing.T) {
	c := connect(t)
	name, source, recording := setup3115(t, c)
	ok, failure := tested3115(t, c, name, source+test3115(recording, `    testing.answer("manage_asset", {"action": "get"}, testing.sample("manage_asset", "get"))
    main()
    assert.eq(testing.outputs().result, {"name": ""})`))
	if !ok {
		t.Fatalf("the sample used unchanged did not pass: %s", failure)
	}
}

func TestIssue3115_ASampleWithAnOverrideIsReadByTheScript(t *testing.T) {
	c := connect(t)
	name, source, recording := setup3115(t, c)
	ok, failure := tested3115(t, c, name, source+test3115(recording, `    a = testing.sample("manage_asset", "get")
    a["name"] = "Q3 revenue"
    testing.answer("manage_asset", {"action": "get"}, a)
    main()
    assert.eq(testing.outputs().result, {"name": "Q3 revenue"})`))
	if !ok {
		t.Fatalf("the overridden sample did not pass or was not read: %s", failure)
	}
}

func TestIssue3115_AnUnknownToolOrActionIsRefusedNamingTheKnownOnes(t *testing.T) {
	c := connect(t)
	name, source, recording := setup3115(t, c)
	ok, failure := tested3115(t, c, name, source+test3115(recording, `    testing.sample("manage_asset", "rename")
    main()`))
	if ok || !strings.Contains(failure, "manage_asset declares an answer for action get, share, export, not rename") {
		t.Errorf("an unknown action was not refused naming the known ones: %q", failure)
	}
	ok, failure = tested3115(t, c, name, source+test3115(recording, `    testing.sample("no_such_tool", "get")
    main()`))
	if ok || !strings.Contains(failure, "no_such_tool declares no answer to start from; the tools that do are") ||
		!strings.Contains(failure, "manage_asset") || !strings.Contains(failure, "manage_resource") {
		t.Errorf("an unknown tool was not refused naming the known ones: %q", failure)
	}
}

func TestIssue3115_AnAnswerMissingThreeFieldsIsRefusedOnceNamingAll(t *testing.T) {
	c := connect(t)
	name, source, recording := setup3115(t, c)
	ok, failure := tested3115(t, c, name, source+test3115(recording, `    a = testing.sample("manage_asset", "get")
    a.pop("id")
    a.pop("owner_id")
    a.pop("name")
    testing.answer("manage_asset", {"action": "get"}, a)
    main()`))
	if ok {
		t.Fatalf("an answer missing three required fields passed")
	}
	if !strings.Contains(failure, `lacks "id", "owner_id", "name"`) || strings.Count(failure, "lacks") != 1 {
		t.Errorf("the refusal does not name all three in one message: %q", failure)
	}
	if !strings.Contains(failure, `testing.sample("manage_asset", "get")`) || !strings.Contains(failure, "error=") {
		t.Errorf("the refusal does not name testing.sample and error=: %q", failure)
	}
}
