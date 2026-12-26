package integration

import (
	"context"
	"errors"
	"fmt"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// maxCandidatesLooked bounds the scripts read for the picker, and
// maxCandidates the ones it lists of each kind.
const (
	maxCandidatesLooked = 500
	maxCandidates       = 50
)

// scriptLister is the script store's listing.
type scriptLister interface {
	List(ctx context.Context, f script.ListFilter) ([]script.Script, error)
}

// Misfit is a script that cannot be chosen for an operation (#3522).
type Misfit struct {
	ID         string `json:"id"`
	Name       string `json:"name" example:"Daily sales report"`
	OwnerEmail string `json:"owner_email" example:"dana@example.com"`
	Version    int    `json:"version" example:"4"`
	// Kind is why, and Reason says it in a sentence.
	Kind   MisfitKind `json:"kind" enums:"not_written,code_error" example:"code_error"`
	Reason string     `json:"reason" example:"Its code has an error on line 3."`
}

// MisfitKind is why an automation cannot be chosen.
type MisfitKind string

// The kinds. Every other error of a source is one of its code.
const (
	MisfitNotWritten MisfitKind = "not_written"
	MisfitCodeError  MisfitKind = "code_error"
)

// notWrittenError is a source that is not written for an operation. Its text
// is for the one who writes the script.
type notWrittenError struct{ text string }

func (e *notWrittenError) Error() string { return e.text }

// Candidates is the scripts matching search: those an administrator may choose
// for an operation, and those that do not fit it with the reason.
func (s *Service) Candidates(ctx context.Context, a Actor, op, search string) ([]Candidate, []Misfit, error) {
	spec, err := adminSpec(a, op)
	if err != nil {
		return nil, nil, err
	}
	fit, not := []Candidate{}, []Misfit{}
	lister, ok := s.Scripts.(scriptLister)
	if !ok {
		return fit, not, nil
	}
	notLibrary := false
	all, err := lister.List(ctx, script.ListFilter{Search: search, Library: &notLibrary, Limit: maxCandidatesLooked})
	if err != nil {
		return nil, nil, fmt.Errorf("listing scripts: %w", err)
	}
	for i := range all {
		sc := &all[i]
		if why := spec.CheckFor(sc.Source); why != nil {
			if len(not) < maxCandidates {
				m := Misfit{ID: sc.ID, Name: sc.Name, OwnerEmail: sc.OwnerEmail, Version: sc.Version}
				m.Kind, m.Reason = spec.misfit(why)
				not = append(not, m)
			}
			continue
		}
		if fit = append(fit, s.candidate(ctx, spec, sc)); len(fit) == maxCandidates {
			break
		}
	}
	return fit, not, nil
}

// misfit is why a source does not fit, in words for a person. What the parser
// said is read in the editor of the automation.
func (s Spec) misfit(err error) (kind MisfitKind, reason string) {
	if _, ok := errors.AsType[*notWrittenError](err); ok {
		return MisfitNotWritten, "It is not written for " + s.About + "."
	}
	if at, ok := errors.AsType[syntax.Error](err); ok && at.Pos.Line > 0 {
		return MisfitCodeError, fmt.Sprintf("Its code has an error on line %d.", at.Pos.Line)
	}
	return MisfitCodeError, "Its code has an error."
}

func (s *Service) candidate(ctx context.Context, spec Spec, sc *script.Script) Candidate {
	c := Candidate{ID: sc.ID, Name: sc.Name, OwnerEmail: sc.OwnerEmail, Version: sc.Version}
	if runAs, ok := s.Approvals.HandlerRunAs(ctx, sc.ID); ok {
		c.Running, c.ApprovedBy = runAs.Version, runAs.Approver
		v, src := s.runSource(ctx, sc, false)
		c.RunningServes = v != 0 && spec.CheckFor(src) == nil
	}
	return c
}
