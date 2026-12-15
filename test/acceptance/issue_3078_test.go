//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #3078: in a test, a read whose recorded answers are used up
// is answered with its last recorded answer, and the notes say so; a write is
// never repeated, and the replay a save runs stays strict.
//
// Wire forms: manage_script takes command, name, source and change_summary as
// strings, allow_writes as a boolean sent true and left out, and user_agreed
// as a boolean; run_script takes name as a string and wait_seconds as an
// integer. Each is the one JSON form its schema admits. testing.replay is
// Starlark inside source, not a tool parameter.

// rates3078 is the ticket's script: one table read once per currency.
const rates3078 = `def rate(code):
    """The rate for one currency."""
    rows = platform.query(connection = "acme", sql = "SELECT code, rate FROM (VALUES ('EUR', '1.08'), ('JPY', '0.0066')) AS t (code, rate)")["rows"]
    return [r["rate"] for r in rows if r["code"] == code][0]

def main():
    """Reports one rate."""
    platform.result(rate("EUR"))
`

// draft3078 drafts source under name and returns its recording.
func draft3078(t *testing.T, c *client, name, source string, writes bool) string {
	t.Helper()
	args := map[string]any{"command": "run_draft", "name": name, "source": source}
	if writes {
		args["allow_writes"] = true
	}
	ran := c.call("manage_script", args)
	id, _ := ran["recording"].(string)
	if ran["status"] != "succeeded" || id == "" {
		t.Fatalf("the draft failed or named no recording: %v", ran)
	}
	return id
}

// TestIssue3078_ATestReadsTheRecordedTableTwice: the ticket's test passes, and
// its notes name the query answered again.
func TestIssue3078_ATestReadsTheRecordedTableTwice(t *testing.T) {
	c := connect(t)
	name := "acc-3078-rates-" + unique1579()
	recording := draft3078(t, c, name, rates3078, false)
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": rates3078 + fmt.Sprintf(`
def test_rates():
    """Both currencies are read from the recorded table."""
    testing.replay(%q)
    assert.eq(rate("EUR"), "1.08")
    assert.eq(rate("JPY"), "0.0066")
`, recording)})
	first := firstTest1939(t, out)
	if first["passed"] != true {
		t.Fatalf("the test reading the table twice did not pass: %v", first)
	}
	notes := fmt.Sprint(first["notes"])
	if !strings.Contains(notes, `SELECT code, rate FROM (VALUES`) || !strings.Contains(notes, "answered again with its last recorded answer, once") {
		t.Errorf("the notes do not name the query answered again: %s", notes)
	}
}

// TestIssue3078_ARepeatedCreateFailsAsToday: a script that repeats a create
// fails with today's message.
func TestIssue3078_ARepeatedCreateFailsAsToday(t *testing.T) {
	c := connect(t)
	file := "acc-3078-" + unique1579() + ".csv"
	source := fmt.Sprintf(`def main():
    """Files one export."""
    platform.call("manage_resource", {"action": "create", "path": "acceptance-3078", "filename": %q,
        "display_name": "Acceptance 3078", "description": "Acceptance #3078: a create made once.",
        "content": "a\n1\n", "content_type": "text/csv", "if_exists": "replace"})
`, file)
	name := "acc-3078-create-" + unique1579()
	recording := draft3078(t, c, name, source, true)
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "path": "acceptance-3078", "filename": file, "force": true})
	})
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source + fmt.Sprintf(`
def test_twice():
    """The create made twice."""
    testing.replay(%q)
    main()
    main()
    assert.eq(len(testing.outputs().calls), 2)
`, recording)})
	first := firstTest1939(t, out)
	failure, _ := first["failure"].(string)
	if first["passed"] != false || !strings.Contains(failure, "the recording holds 1 answer(s) for") || !strings.Contains(failure, "and it was called again") {
		t.Fatalf("a create made twice did not fail with today's message: %v", first)
	}
}

// TestIssue3078_TwoAnswersGiveFirstSecondSecond: a read recorded twice with
// different answers gives the first, the second, then the second again.
func TestIssue3078_TwoAnswersGiveFirstSecondSecond(t *testing.T) {
	c := connect(t)
	const source = `def pick():
    """One fresh value."""
    return platform.query(connection = "acme", sql = "SELECT uuid() AS u")["rows"][0]["u"]

def main():
    """Reads two values."""
    platform.result([pick(), pick()])
`
	name := "acc-3078-two-" + unique1579()
	recording := draft3078(t, c, name, source, false)
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source + fmt.Sprintf(`
def test_order():
    """First, second, then the second again."""
    testing.replay(%q)
    first, second, third = pick(), pick(), pick()
    assert.ne(first, second)
    assert.eq(third, second)
`, recording)})
	if got := firstTest1939(t, out); got["passed"] != true {
		t.Fatalf("the third read was not the second answer again: %v", got)
	}
}

// TestIssue3078_ASaveStillReportsTheNewCall: a saved script changed to make
// its query twice is still reported as making a new call when it is saved.
func TestIssue3078_ASaveStillReportsTheNewCall(t *testing.T) {
	c := connect(t)
	name := "acc-3078-save-" + unique1579()
	c.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3078: reads one rate.", "source": rates3078}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60}); run["status"] != "succeeded" {
		t.Fatalf("the run did not succeed: %v", run)
	}
	twice := strings.Replace(rates3078, `platform.result(rate("EUR"))`, `platform.result([rate("EUR"), rate("JPY")])`, 1)
	out := c.saveEdit(map[string]any{"command": "update", "name": name, "source": twice}, nil)
	if diffs := fmt.Sprint(out["differences"]); !strings.Contains(diffs, "which the recorded run never made") || !strings.Contains(diffs, "SELECT code, rate") {
		t.Fatalf("the save did not report the query made again as a new call: %v", out)
	}
}
