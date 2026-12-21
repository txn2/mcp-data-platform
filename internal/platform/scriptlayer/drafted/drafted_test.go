package drafted

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlint"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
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

// TestGateNotes_Warnings hands the author what the lint warned about on a
// save it went through with.
func TestGateNotes_Warnings(t *testing.T) {
	out := map[string]any{}
	GateNotes(out, "src", scriptsave.Result{Lint: scriptlint.Result{
		Source:   "src",
		Warnings: []scriptrun.Finding{{Rule: scriptlint.RuleStateDiscardedOnFail, Line: 3}},
	}})
	assert.Len(t, out["warnings"], 1)

	none := map[string]any{}
	GateNotes(none, "src", scriptsave.Result{Lint: scriptlint.Result{Source: "src"}})
	assert.NotContains(t, none, "warnings")
}

// TestCarried: a pending change with nothing more, the edits it was made with
// sent again, which are the change itself, and an edit made to it.
func TestCarried(t *testing.T) {
	const saved, pending = "x = 1\ny = 2\n", "x = 3\ny = 2\n"
	replace := func(find, with string) []textpatch.Edit {
		return []textpatch.Edit{{Op: textpatch.OpReplace, Find: find, Replace: with}}
	}
	for name, c := range map[string]struct {
		edits []textpatch.Edit
		want  string
	}{
		"none":            {want: pending},
		"the same again":  {edits: replace("x = 1", "x=3"), want: pending},
		"another":         {edits: replace("x = 3", "x = 4"), want: "x = 4\ny = 2\n"},
		"one on the rest": {edits: replace("y = 2", "y = 5"), want: "x = 3\ny = 5\n"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Carried(saved, pending, c.edits, textpatch.Options{})
			require.NoError(t, err)
			assert.Equal(t, c.want, res.Body)
			assert.NotEmpty(t, res.Diff)
			assert.Len(t, res.Edits, len(c.edits))
		})
	}
	_, err := Carried(saved, pending, replace("absent", "z"), textpatch.Options{})
	assert.Error(t, err)
}

// TestUnparsedAndRefused: a refusal carries the reason, the findings, and the
// stored form only when asked for.
func TestUnparsedAndRefused(t *testing.T) {
	found := []scriptrun.Finding{{Rule: "syntax", Line: 2}}
	out := Unparsed("it does not parse", scriptrun.Report{Findings: found})
	assert.Equal(t, "it does not parse", out["message"])
	assert.Equal(t, found, out["findings"])
	assert.Contains(t, out["help"], "manage_script")

	res := scriptsave.Result{Refusal: "a test fails", ChangeNeeded: true, Lint: scriptlint.Result{Source: "x = 1\n"}}
	out = Refused(t.Context(), res, false)
	assert.Equal(t, "a test fails", out["message"])
	assert.Equal(t, true, out["change_needed"])
	assert.NotContains(t, out, "formatted_source")
	assert.Equal(t, "x = 1\n", Refused(t.Context(), res, true)["formatted_source"])
}

// TestGateNotes_WhatChangedAndWhatWasStored: a save says what the new version
// does differently, that it still needs the person's agreement, and that the
// stored source is not the one sent.
func TestGateNotes_WhatChangedAndWhatWasStored(t *testing.T) {
	out := map[string]any{}
	GateNotes(out, "x=1", scriptsave.Result{
		Lint: scriptlint.Result{Source: "x = 1\n"}, Tests: &scripttest.Report{}, Replayed: []string{"sr_1"}, ChangeNeeded: true,
	})
	assert.Equal(t, true, out["source_formatted"])
	assert.Equal(t, []string{"sr_1"}, out["replayed"])
	assert.Equal(t, true, out["change_needed"])
	assert.Contains(t, out, "tests")
}

// TestWithGateNote_OutsideASession: a refusal is returned as it was written
// when nobody is there to report to, over the size limit or under it.
func TestWithGateNote_OutsideASession(t *testing.T) {
	for _, source := range []string{"x = 1", strings.Repeat("x", script.MaxSourceBytes+1)} {
		assert.Equal(t, "refused", WithGateNote(context.Background(), source, "refused"))
	}
}
