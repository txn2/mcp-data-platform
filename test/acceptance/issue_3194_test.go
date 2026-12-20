//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3194: manage_script test answers ok exactly when a save
// would accept the tests. Tests that pass and leave an output unread, or reach
// too little of the script, answer ok false with the sentence a create refuses
// with, and passed and failed still count the tests.
//
// Wire forms: manage_script test and create take command, name, source and
// description as JSON strings; no parameter they send admits a second form.

// tests3194 runs a source's tests, and then saves it.
func tests3194(t *testing.T, source string) (tested map[string]any, saved string) {
	t.Helper()
	c := connect(t)
	name := endpointName("acc-3194")
	tested = c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source})
	_, saved, err := c.callRaw("manage_script", map[string]any{
		"command": "create", "name": name, "source": source, "description": "Acceptance #3194: a source whose tests are judged.",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return tested, saved
}

// refused3194 fails unless the test answered ok false, its tests passing, with
// a sentence holding every word, and the create refused with that sentence.
func refused3194(t *testing.T, tested map[string]any, saved string, words ...string) {
	t.Helper()
	refusal, _ := tested["save_refusal"].(string)
	if tested["ok"] != false || tested["passed"] != float64(1) || tested["failed"] != float64(0) || refusal == "" {
		t.Fatalf("the test answered %v", tested)
	}
	for _, w := range words {
		if !strings.Contains(refusal, w) {
			t.Errorf("save_refusal does not hold %q: %s", w, refusal)
		}
	}
	quoted := strings.Trim(asJSON(refusal), `"`)
	if strings.Contains(saved, `"created"`) || !strings.Contains(saved, quoted) && !strings.Contains(saved, refusal) {
		t.Errorf("the save answered %s; want it refused with %q", firstRunes(saved, 600), refusal)
	}
}

// Criterion 1: the tests pass and read nothing the script produced.
func TestIssue3194_AnUnreadOutputIsNotOK(t *testing.T) {
	tested, saved := tests3194(t, `def main():
    """Publishes the day's orders."""
    platform.result({"orders": 12})


def test_main():
    """Runs it and checks nothing it made."""
    main()
    assert.eq(1, 1)
`)
	refused3194(t, tested, saved, "platform.result", "never asserted on")
}

// Criterion 2: the tests pass and reach half the statements. The source is in
// the format a save stores, so both name the same lines.
func TestIssue3194_TooLittleReachedIsNotOK(t *testing.T) {
	tested, saved := tests3194(t, `def size(n):
    """Names an order's size."""
    if n > 100:
        label = "large"
        label = label + " order"
        label = label + "!"
        return label
    return "small"

def main():
    """Publishes one order's size."""
    platform.result({"size": size(3)})

def test_size():
    """Checks a small one."""
    assert.eq(size(3), "small")
`)
	refused3194(t, tested, saved, "statements", "add tests that reach lines 4")
}

// Criterion 3: tests that satisfy both are ok, name no refusal, and are no
// reason to refuse the save.
func TestIssue3194_TestsASaveAcceptsAreOK(t *testing.T) {
	tested, saved := tests3194(t, `def main():
    """Publishes the day's orders."""
    platform.result({"orders": 12})


def test_main():
    """Runs it and reads what it published."""
    main()
    assert.eq(testing.outputs().result, {"orders": 12})
`)
	if _, refused := tested["save_refusal"]; tested["ok"] != true || refused || tested["passed"] != float64(1) {
		t.Errorf("the test answered %v", tested)
	}
	if !strings.Contains(saved, `"created"`) {
		t.Errorf("the save answered %s", firstRunes(saved, 600))
	}
}
