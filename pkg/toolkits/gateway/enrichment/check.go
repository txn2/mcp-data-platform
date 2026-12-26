package enrichment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// ActionChecker is a Source that can tell, before a rule runs, that it would
// refuse the rule's operation each time.
type ActionChecker interface {
	Check(operation string, params map[string]any) error
}

// noOperationError says which operation a source lacks, in words for the person
// who wrote the rule.
type noOperationError struct{ source, operation string }

func (e *noOperationError) Error() string {
	return fmt.Sprintf("%s has no operation %q", e.source, e.operation)
}

// refusedLookupError is a source's refusal of a lookup. An administrator reads
// its text as the reason a rule is off or was not saved, so nothing is added.
type refusedLookupError struct{ error }

func (e *refusedLookupError) Unwrap() error { return e.error }

// Check reports why the lookup of a rule would be refused each time it runs.
// A source this deployment does not have cannot be asked.
func (r *SourceRegistry) Check(a Action) error {
	source, ok := r.Get(a.Source)
	if !ok {
		return nil
	}
	if !slices.Contains(source.Operations(), a.Operation) {
		return &noOperationError{source: a.Source, operation: a.Operation}
	}
	checker, ok := source.(ActionChecker)
	if !ok {
		return nil
	}
	if err := checker.Check(a.Operation, a.Parameters); err != nil {
		return &refusedLookupError{err}
	}
	return nil
}

// stopper is a store that can turn a rule off for the platform.
type stopper interface {
	TurnOff(ctx context.Context, r Rule, reason string) error
}

// TurnOffRefused turns off each stored rule whose lookup the sources refuse,
// and keeps the reason with it, so that an administrator sees which and why
// (#3466). Every start runs it, over all stored rules.
func TurnOffRefused(ctx context.Context, store Store, sources *SourceRegistry) error {
	off, ok := store.(stopper)
	if !ok {
		return nil
	}
	rules, err := store.List(ctx, "", "", true)
	if err != nil {
		return fmt.Errorf("reading the enrichment rules: %w", err)
	}
	var failed []error
	for _, rule := range rules {
		refused := sources.Check(rule.EnrichAction)
		if refused == nil {
			continue
		}
		slog.WarnContext(ctx, "an enrichment rule was turned off, because its lookup cannot run",
			"connection", logsan.SanitizeForLog(rule.ConnectionName), "rule", logsan.SanitizeForLog(rule.Label()),
			"reason", logsan.SanitizeForLog(refused.Error()))
		failed = append(failed, off.TurnOff(ctx, rule, refused.Error()))
	}
	if err := errors.Join(failed...); err != nil {
		return fmt.Errorf("turning off enrichment rules: %w", err)
	}
	return nil
}

// lookup is what went into a rule's lookup and what came out of it.
type lookup struct {
	parameters map[string]any
	value      any
	done       bool
}

// Trial is what a rule does with a sample answer.
type Trial struct {
	// Response is the whole answer as the assistant would get it.
	Response any `json:"response"`
	// Applies is false when the sample lacks a field the rule asks for;
	// Missing names those fields.
	Applies bool     `json:"applies"`
	Missing []string `json:"missing,omitempty" example:"$.store_id"`
	// Added is what the lookup found, under Name in the answer. HasAdded is
	// false when nothing was added.
	Name     string `json:"name" example:"store"`
	Added    any    `json:"added,omitempty"`
	HasAdded bool   `json:"has_added"`
	// Rows is how many rows a query found, up to 1,000.
	Rows *int `json:"rows,omitempty" example:"1"`
	// Replaces is true when the sample already has a field called Name.
	Replaces bool `json:"replaces"`
	// Values are what went into the lookup.
	Values map[string]any `json:"values"`
	// Error is why the lookup failed. The assistant then gets the answer
	// unchanged, with Warnings.
	Error      string   `json:"error,omitempty"`
	Warnings   []string `json:"warnings"`
	DurationMs int64    `json:"duration_ms" example:"120"`
}

// Try runs one rule, stored or not, over a sample answer.
func (r *SourceRegistry) Try(ctx context.Context, rule Rule, call CallContext, response any) Trial {
	trial := Trial{Name: rule.MergeStrategy.name(), Values: map[string]any{}, Warnings: []string{}, Missing: missing(rule.WhenPredicate, response)}
	if sample, ok := response.(map[string]any); ok {
		_, trial.Replaces = sample[trial.Name]
		response = maps.Clone(sample)
	}
	out := Result{Response: response}
	trace, looked := (&Engine{sources: r}).applyRule(ctx, rule, call, &out)
	trial.Response, trial.Applies, trial.Error, trial.DurationMs = out.Response, !trace.Skipped, trace.Error, trace.DurationMs
	trial.Warnings = append(trial.Warnings, out.Warnings...)
	trial.Added, trial.HasAdded = looked.value, looked.done
	for k, v := range looked.parameters {
		if _, isParameter := rule.EnrichAction.Parameters[k]; isParameter && k != "connection" && k != "sql_template" {
			trial.Values[k] = v
		}
	}
	if rows, ok := looked.value.([]map[string]any); ok {
		n := len(rows)
		trial.Rows = &n
	}
	return trial
}

// missing names the fields that a rule asks for and an answer lacks.
func missing(p Predicate, response any) []string {
	if p.Kind != PredicateResponseContains {
		return nil
	}
	var out []string
	for _, path := range p.Paths {
		if _, err := resolveJSONPath(path, response); err != nil {
			out = append(out, path)
		}
	}
	return out
}
