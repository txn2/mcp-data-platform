// Package drafted is the source a manage_script validate, test or run_draft
// acts on (#3168): where it came from, what edits made of it, and the script a
// create not saved yet would be, apart from the package that answers those
// commands for its size budget.
package drafted

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptfmt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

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

// WouldSave adds to a dry-run patch's report what a save of after would say:
// ok, save_refusal when it would be refused, and what the gate found. check
// runs the gate, and only on a source that is a valid record and parses.
func WouldSave(report map[string]any, after *script.Script, check func() scriptsave.Result) {
	maps.Copy(report, map[string]any{
		"dry_run": true, "findings": []scriptrun.Finding{}, "differences": []string{}, "replayed": []string{},
	})
	var refusal string
	if err := after.Validate(); err != nil {
		refusal = err.Error()
	} else if parsed := scriptrun.Validate(after.Source); !parsed.OK {
		refusal, report["findings"] = "the source does not parse, so it would not be saved", parsed.Findings
	} else {
		gated := check()
		refusal = gated.Refusal
		report["findings"] = gated.Lint.Findings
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
	would := "go through"
	if refusal != "" {
		report["save_refusal"], would = refusal, "be refused, as save_refusal says"
	}
	report["message"] = "Dry run: a save of this would " + would + ". No version was created, and your pending change is as it was."
}
