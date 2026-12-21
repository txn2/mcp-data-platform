// Package drafted is the source a manage_script validate, test or run_draft
// acts on (#3168): where it came from, what edits made of it, and the script a
// create not saved yet would be, apart from the package that answers those
// commands for its size budget.
package drafted

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptfmt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// toolName is the tool these answers are of.
const toolName = "manage_script"

// fieldFindings is what the gate found, in every answer that ran it.
const fieldFindings = "findings"

// Where a source came from, as an answer's source_used says it.
const (
	Sent          = "sent"
	Saved         = "saved_version"
	PendingChange = "pending_change"
	PendingCreate = "pending_create"
)

// Source is the source a command acts on.
type Source struct {
	Text string
	From string
	// Script is the saved script it is of; nil for source sent and for a
	// create not saved yet.
	Script *script.Script
	// Notice says the edits were kept, "" when the call kept none.
	Notice string
}

// Into adds which source was read, and that its edits were kept, to an answer.
func (s Source) Into(out map[string]any) {
	out["source_used"] = s.From
	if s.Notice != "" {
		out["pending"] = s.Notice
	}
}

// Edited is what edits made of a source, in the format a save stores, or why
// it cannot be kept: an edit that did not resolve, or a source left empty or
// over the size a script may hold.
func Edited(res textpatch.Result, err error) (string, error) {
	if err != nil {
		return "", err
	}
	source := scriptfmt.Format(res.Body)
	switch {
	case strings.TrimSpace(source) == "":
		return "", errors.New("the edits leave the script with no source")
	case len(source) > script.MaxSourceBytes:
		return "", fmt.Errorf("the edits leave a source of %d bytes, over the %d a script may hold", len(source), script.MaxSourceBytes)
	}
	return source, nil
}

// Prospective is the owner's script a source under name would be saved as.
func Prospective(owner, name string, params []script.Param) (*script.Script, error) {
	sc := &script.Script{Name: name, OwnerEmail: owner, Params: params, Enabled: true}
	if err := errors.Join(script.ValidateName(sc.Name), script.ValidateParams(sc.Params)); err != nil {
		return nil, err //nolint:wrapcheck // the validator's sentence is the refusal
	}
	return sc, nil
}

// Tested is what a test answers: the tests' report, and whether the tests
// alone would let the source be saved. save_refusal is the sentence a save
// refuses with, and ok is false whenever there is one (#3194).
func Tested(report *scripttest.Report) map[string]any {
	refusal := report.SaveRefusal()
	out := map[string]any{
		"ok": refusal == "", "tests": report.Tests, "passed": report.Passed, "failed": report.Failed,
		"coverage": report.Coverage, "min_coverage_percent": scripttest.MinCoverage, "unread": report.Unread,
		"steps_by_function": report.StepsByFunction,
	}
	if refusal != "" {
		out["save_refusal"] = refusal
	}
	return out
}

// WouldSave adds to a dry-run patch's report what a save of after would say.
func WouldSave(report map[string]any, after *script.Script, check func() scriptsave.Result) {
	report["dry_run"] = true
	_, ok := Verdict(report, after, check)
	would := "go through"
	if !ok {
		would = "be refused, as save_refusal says"
	}
	report["message"] = "Dry run: a save of this would " + would + ". No version was created, and your pending change is as it was."
}

// Verdict adds to report what a save of after says: ok, save_refusal when it is
// refused, and what the gate found, which it answers. check runs the gate, and
// only on a source that is a valid record and parses.
func Verdict(report map[string]any, after *script.Script, check func() scriptsave.Result) (gated scriptsave.Result, ok bool) {
	maps.Copy(report, map[string]any{
		fieldFindings: []scriptrun.Finding{}, "differences": []string{}, "replayed": []string{},
	})
	var refusal string
	if err := after.Validate(); err != nil {
		refusal = err.Error()
	} else if parsed := scriptrun.Validate(after.Source); !parsed.OK {
		refusal, report[fieldFindings] = "the source does not parse, so it would not be saved", parsed.Findings
	} else {
		gated = check()
		refusal = gated.Refusal
		report[fieldFindings] = gated.Lint.Findings
		report["shared_code"], report["shared_code_count"] = gated.SharedCode, gated.SharedKept
		report["differences"], report["replayed"] = gated.Differences, gated.Replayed
		if gated.Tests != nil {
			report["tests"] = gated.Tests
		}
		if gated.ChangeNeeded {
			report["change_needed"] = true
		}
	}
	report["ok"] = refusal == ""
	if refusal != "" {
		report["save_refusal"] = refusal
	}
	return gated, refusal == ""
}

// Carried is what edits make of a pending change to saved: the change itself
// when they are the ones it was made with, sent again, and otherwise the change
// edited further.
func Carried(saved, pending string, edits []textpatch.Edit, opts textpatch.Options) (textpatch.Result, error) {
	if len(edits) == 0 {
		return textpatch.Result{
			Body: pending, Edits: []textpatch.EditResult{}, Diff: textpatch.UnifiedDiff(saved, pending, 0),
			SizeBytes: len(pending), Lines: textpatch.CountLines(pending),
		}, nil
	}
	if again, err := textpatch.Apply(saved, edits, opts); err == nil && scriptfmt.Format(again.Body) == pending {
		again.Body = pending
		return again, nil
	}
	return textpatch.Apply(pending, edits, opts)
}

// TestNotes carries the tests' report and the behavior comparison into a
// response.
func TestNotes(out map[string]any, res scriptsave.Result) {
	if res.Tests != nil {
		out["tests"] = res.Tests
	}
	if len(res.Differences) > 0 || len(res.Replayed) > 0 {
		out["differences"] = res.Differences
		out["replayed"] = res.Replayed
	}
	if res.ChangeNeeded {
		out["change_needed"] = true
	}
}

// GateNotes tells the author of a saved version what the gates did: what it
// shares and is warned of, that the stored source is the formatted one, and
// what TestNotes carries.
func GateNotes(out map[string]any, sent string, gated scriptsave.Result) {
	res := gated.Lint
	out["shared_code"], out["shared_code_count"] = gated.SharedCode, gated.SharedKept // #2273, #3198
	if len(res.Warnings) > 0 {
		// Saved, with what the lint warns about: a warning never refuses a save.
		out["warnings"] = res.Warnings
	}
	if res.Source != sent {
		out["source_formatted"] = true
		out["formatted_note"] = "The source was stored in the canonical format; read it back with get before patching it."
	}
	TestNotes(out, gated)
}

// Unparsed renders a validation refusal: the reason, plus the findings an
// author needs to fix it, in one response so the fix takes one round trip.
func Unparsed(reason string, report scriptrun.Report) map[string]any {
	return map[string]any{
		"status":      "invalid",
		"message":     reason,
		fieldFindings: report.Findings,
		"help":        fmt.Sprintf("Call %s with command=help for the dialect contract and worked examples.", toolName),
	}
}

// Refused renders a save the gate refused: the reason, every finding on
// the formatted source (the refused ones as errors), and the tests' report and
// behavior comparison when the gate got that far. The formatted source the
// findings' lines refer to is echoed only when asked for (#2114): it is the
// whole script again, and the line numbers say where to look.
//
// A gate that refuses a save makes the author change what they build, so the
// first refusal in a session also says how to report a gate that forces a
// workaround (#2885), for a persona that may post platform feedback.
func Refused(ctx context.Context, res scriptsave.Result, verbose bool) map[string]any {
	out := map[string]any{
		"status":      "invalid",
		"message":     res.Refusal,
		fieldFindings: res.Lint.Findings,
		"help": fmt.Sprintf("Fix what the message names and save again. Line numbers refer to the source as it is stored, "+
			"in the canonical format; pass verbose=true to see it. Call %s with command=help for the rules.", toolName),
	}
	if verbose {
		out["formatted_source"] = res.Lint.Source
	}
	if note := feedbackprompt.Gate(ctx); note != "" {
		out["platform_feedback"] = note
	}
	TestNotes(out, res)
	return out
}

// WithGateNote adds to a refusal of source over the size limit how to report
// a limit that forces a workaround, the first time in a session (#2885). Any
// other refusal is returned as it is.
func WithGateNote(ctx context.Context, source, refusal string) string {
	if len(source) <= script.MaxSourceBytes {
		return refusal
	}
	if note := feedbackprompt.Gate(ctx); note != "" {
		return refusal + " " + note
	}
	return refusal
}
