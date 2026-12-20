package drafted

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func TestSourceInto(t *testing.T) {
	out := map[string]any{}
	Source{From: Saved}.Into(out)
	assert.Equal(t, map[string]any{"source_used": "saved_version"}, out)
	Source{From: PendingChange, Notice: "kept"}.Into(out)
	assert.Equal(t, "kept", out["pending"])
}

func TestEdited(t *testing.T) {
	unresolved := errors.New("edit 0: matched nothing")
	_, err := Edited(textpatch.Result{}, unresolved)
	assert.ErrorIs(t, err, unresolved)
	_, err = Edited(textpatch.Result{Body: " \n"}, nil)
	assert.ErrorContains(t, err, "no source")
	_, err = Edited(textpatch.Result{Body: "# " + strings.Repeat("x", script.MaxSourceBytes)}, nil)
	assert.ErrorContains(t, err, "over the")
	got, err := Edited(textpatch.Result{Body: "x=1"}, nil)
	require.NoError(t, err)
	assert.Equal(t, "x = 1\n", got, "kept in the format a save stores")
}

func TestProspective(t *testing.T) {
	sc, err := Prospective("jane@example.com", "nightly", []script.Param{{Name: "day", Type: "date", Required: true}})
	require.NoError(t, err)
	assert.Equal(t, "jane@example.com", sc.OwnerEmail)
	assert.Empty(t, sc.ID)
	_, err = Prospective("jane@example.com", "Not A Name", nil)
	require.Error(t, err)
	_, err = Prospective("jane@example.com", "nightly", []script.Param{{Name: "day", Type: "nonsense"}})
	require.Error(t, err)
}

func TestWouldSave(t *testing.T) {
	record := func(source string) *script.Script {
		return &script.Script{Name: "nightly", OwnerEmail: "jane@example.com", Status: script.StatusActive, Source: source}
	}
	never := func() scriptsave.Result { t.Fatal("the gate is not asked"); return scriptsave.Result{} }
	for source, want := range map[string]string{"": "source", "def main(:\n": "does not parse"} {
		out := map[string]any{}
		WouldSave(out, record(source), never)
		assert.Equal(t, false, out["ok"])
		assert.Contains(t, out["save_refusal"], want)
		assert.Contains(t, out["message"], "would be refused")
		assert.NotNil(t, out["differences"])
	}

	out := map[string]any{}
	WouldSave(out, record("x = 1\n"), func() scriptsave.Result {
		return scriptsave.Result{Refusal: "differs", ChangeNeeded: true, Tests: &scripttest.Report{Passed: 1}, Replayed: []string{"dpx_1"}}
	})
	assert.Equal(t, "differs", out["save_refusal"])
	assert.Equal(t, true, out["change_needed"])
	assert.Equal(t, []string{"dpx_1"}, out["replayed"])
	assert.Contains(t, out, "tests")

	out = map[string]any{}
	WouldSave(out, record("x = 1\n"), func() scriptsave.Result { return scriptsave.Result{} })
	assert.Equal(t, true, out["ok"])
	assert.NotContains(t, out, "save_refusal")
	assert.NotContains(t, out, "tests")
	assert.Contains(t, out["message"], "would go through")
}

// #3194: ok is whether the tests alone would let the source be saved, and
// save_refusal the sentence a save refuses with.
func TestTested(t *testing.T) {
	report := &scripttest.Report{
		Tests: []scripttest.Result{{Name: "test_main", Passed: true}}, Passed: 1,
		Coverage: scripttest.Coverage{Statements: 2, Covered: 2, Percent: 100, MissedLines: []int{}}, Unread: []string{"platform.result"},
	}
	out := Tested(report)
	assert.Equal(t, false, out["ok"])
	assert.Equal(t, report.SaveRefusal(), out["save_refusal"])
	assert.Contains(t, out["save_refusal"], "platform.result is never asserted on")
	assert.Equal(t, 1, out["passed"])
	assert.Equal(t, 0, out["failed"])
	assert.InDelta(t, scripttest.MinCoverage, out["min_coverage_percent"], 0)

	report.Unread = []string{}
	out = Tested(report)
	assert.Equal(t, true, out["ok"])
	assert.NotContains(t, out, "save_refusal")
}
