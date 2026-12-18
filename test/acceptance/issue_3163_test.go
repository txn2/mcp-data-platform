//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3163: whether a helper only tests use is also used by a run
// is read from the references the source makes, not from its names. A local
// named like the helper does not reach it; a call from a function a run
// enters, or the helper passed as a value, does, and the refusal names that
// function.
//
// Wire forms: manage_script takes command, name, description and source as
// JSON strings, one form each, sent as literal tools/call params.

// shadowed3163 is the ticket's script: handle binds a local named total, and
// only the tests call the helper of that name.
const shadowed3163 = `def total(want):
    """Runs one request and asserts the total it answers."""
    main()
    assert.eq(testing.outputs().result["json"]["total"], want)

def handle(req):
    """Answers the sum of the amounts sent."""
    total = 0
    for amount in req["params"]["amounts"]:
        total += amount
    return {"json": {"total": total}}

def main():
    """Drafts one request."""
    platform.result(handle({"method": "GET", "params": {"amounts": [3, 4]}}))

def test_total():
    """Three and four are seven."""
    total(7)
`

// reached3163 is a script whose summed reaches the helper through use.
func reached3163(use string) string {
	return `def total(row):
    """Asserts the row is there, and is its amount."""
    assert.true(row != None)
    return 1

def applied(f, rows):
    """What f makes of each row."""
    return [f(row) for row in rows]

def summed(rows):
    """The rows' amounts."""
    return ` + use + `

def main():
    """Publishes a number."""
    platform.result({"v": len(summed([1]) + applied(str, [1]))})

def test_publishes():
    """The number is published."""
    main()
    assert.eq(testing.outputs().result, {"v": 2})
`
}

func TestIssue3163_ALocalNamedLikeATestHelperSaves(t *testing.T) {
	c := connect(t)
	name := "acc-3163-" + unique1579()
	out := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #3163.", "source": shadowed3163})
	if out["status"] != "created" {
		t.Fatalf("the script was refused: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
}

func TestIssue3163_AHelperARunReachesIsRefusedNamingTheFunction(t *testing.T) {
	c := connect(t)
	for what, use := range map[string]string{
		"called":            `[total(row) for row in rows]`,
		"passed as a value": `applied(total, rows)`,
	} {
		t.Run(what, func(t *testing.T) {
			name := "acc-3163-" + unique1579()
			out := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #3163.", "source": reached3163(use)})
			if out["status"] == "created" {
				_, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
				t.Fatal("a helper a run reaches was allowed to use assert")
			}
			text := asJSON(out)
			if !strings.Contains(text, "test-module-outside-test") || !strings.Contains(text, "through summed") {
				t.Errorf("the refusal does not name the function that reaches the helper: %s", text)
			}
		})
	}
}
