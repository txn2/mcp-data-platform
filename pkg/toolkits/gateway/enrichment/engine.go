package enrichment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// userKeyEmail is the field name of the email value injected into rule
// evaluation contexts as user.email.
const userKeyEmail = "email"

// Source is a read-only adapter that an enrichment rule can dispatch to.
// Implementations must enforce their own operation allowlist by returning
// an error for unrecognized operations.
type Source interface {
	Name() string
	Operations() []string
	Execute(ctx context.Context, operation string, params map[string]any) (any, error)
}

// SourceRegistry holds the dispatchable sources by name.
type SourceRegistry struct {
	sources map[string]Source
}

// NewSourceRegistry builds an empty registry.
func NewSourceRegistry() *SourceRegistry {
	return &SourceRegistry{sources: map[string]Source{}}
}

// Register adds a source, replacing any prior registration with the same name.
func (r *SourceRegistry) Register(s Source) {
	r.sources[s.Name()] = s
}

// Get returns the source registered under name, if any.
func (r *SourceRegistry) Get(name string) (Source, bool) {
	s, ok := r.sources[name]
	return s, ok
}

// Result captures the output of Engine.Apply: the (possibly augmented)
// response object plus any non-fatal warnings collected during evaluation.
type Result struct {
	Response any
	Warnings []string
	// Fired records, per rule, how the rule was handled. Used by the
	// dry-run endpoint and by audit correlation.
	Fired []FiredRule
}

// FiredRule is a per-rule outcome record exposed to the dry-run endpoint
// and audit middleware. DurationMs is the elapsed wall time in
// milliseconds; chosen over time.Duration so JSON consumers (including
// swag-generated OpenAPI schemas) get a portable integer.
type FiredRule struct {
	RuleID     string `json:"rule_id"`
	Name       string `json:"name,omitempty"`
	Source     string `json:"source"`
	Op         string `json:"op"`
	Skipped    bool   `json:"skipped,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// Engine pulls rules from a Store and dispatches their actions to the
// SourceRegistry, merging results into the proxied response.
type Engine struct {
	store   Store
	sources *SourceRegistry
	caller  func(ctx context.Context) UserSnapshot
}

// NewEngine wires an engine with the given store and source registry.
func NewEngine(store Store, sources *SourceRegistry) *Engine {
	return &Engine{store: store, sources: sources}
}

// SetCaller tells the engine who makes a call, for a rule that looks something
// up about that person (#3466). It is called while the engine is wired.
func (e *Engine) SetCaller(caller func(ctx context.Context) UserSnapshot) { e.caller = caller }

// Sources returns the engine's source registry. Used by the dry-run admin
// endpoint to share the engine's source bindings without re-registering.
func (e *Engine) Sources() *SourceRegistry {
	if e == nil {
		return nil
	}
	return e.sources
}

// Apply runs every enabled rule for the given (connection, tool) over the
// upstream response. Failed rules attach warnings to the Result; they
// never replace the response with an error. The original response is
// returned unmodified when no rule fires.
func (e *Engine) Apply(ctx context.Context, call CallContext, response any) Result {
	if e == nil || e.store == nil {
		return Result{Response: response}
	}
	rules, err := e.store.List(ctx, call.Connection, call.ToolName, true)
	if err != nil {
		slog.Warn("enrichment: failed to list rules",
			"connection", logsan.SanitizeForLog(call.Connection),
			"tool", logsan.SanitizeForLog(call.ToolName), "error", err)
		return Result{Response: response, Warnings: []string{"enrichment: list rules: " + err.Error()}}
	}

	if call.User == (UserSnapshot{}) && e.caller != nil {
		call.User = e.caller(ctx)
	}
	out := Result{Response: response}
	for _, rule := range rules {
		fired, _ := e.applyRule(ctx, rule, call, &out)
		out.Fired = append(out.Fired, fired)
	}
	return out
}

// applyRule evaluates a single rule and merges its result into out.
// Returns a FiredRule trace for the dry-run endpoint and audit correlation.
// The second result is what went into the lookup and what came out of it.
func (e *Engine) applyRule(ctx context.Context, rule Rule, call CallContext, out *Result) (FiredRule, lookup) {
	start := time.Now()
	var looked lookup
	trace := FiredRule{RuleID: rule.ID, Name: rule.Name, Source: rule.EnrichAction.Source, Op: rule.EnrichAction.Operation}

	if !predicateMatches(rule.WhenPredicate, out.Response) {
		trace.Skipped = true
		trace.DurationMs = time.Since(start).Milliseconds()
		return trace, looked
	}

	source, ok := e.sources.Get(rule.EnrichAction.Source)
	if !ok {
		out.Warnings = append(out.Warnings, fmt.Sprintf("enrichment: source %q not registered (rule %s)", rule.EnrichAction.Source, rule.Label()))
		trace.Error = "source not registered"
		trace.DurationMs = time.Since(start).Milliseconds()
		return trace, looked
	}
	if !slices.Contains(source.Operations(), rule.EnrichAction.Operation) {
		out.Warnings = append(out.Warnings, fmt.Sprintf("enrichment: source %q rejected operation %q (rule %s)", rule.EnrichAction.Source, rule.EnrichAction.Operation, rule.Label()))
		trace.Error = "operation not allowed"
		trace.DurationMs = time.Since(start).Milliseconds()
		return trace, looked
	}

	resolved, rerr := resolveParameters(rule.EnrichAction.Parameters, call, out.Response)
	if rerr != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("enrichment: resolve parameters (rule %s): %v", rule.Label(), rerr))
		trace.Error = rerr.Error()
		trace.DurationMs = time.Since(start).Milliseconds()
		return trace, looked
	}

	looked.parameters = resolved
	value, ferr := source.Execute(ctx, rule.EnrichAction.Operation, resolved)
	trace.DurationMs = time.Since(start).Milliseconds()
	if ferr != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("enrichment: execute (rule %s): %v", rule.Label(), ferr))
		trace.Error = ferr.Error()
		return trace, looked
	}

	looked.value, looked.done = value, true
	out.Response = mergeInto(out.Response, value, rule.MergeStrategy)
	return trace, looked
}

// predicateMatches returns true when the rule's predicate is satisfied.
func predicateMatches(p Predicate, response any) bool {
	switch p.Kind {
	case "", PredicateAlways:
		return true
	case PredicateResponseContains:
		for _, path := range p.Paths {
			if _, err := resolveJSONPath(path, response); err != nil {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// resolveParameters walks an action's parameters map. String values that
// start with "$." or "$[" are interpreted as JSONPath expressions over the
// evaluation context (args, response, user); all other values pass through.
func resolveParameters(params map[string]any, call CallContext, response any) (map[string]any, error) {
	if len(params) == 0 {
		return map[string]any{}, nil
	}
	evalCtx := map[string]any{
		"args":     call.Args,
		"response": response,
		"user": map[string]any{
			"id":         call.User.ID,
			userKeyEmail: call.User.Email,
		},
	}
	out := make(map[string]any, len(params))
	for k, v := range params {
		s, isString := v.(string)
		if !isString || !looksLikeJSONPath(s) {
			out[k] = v
			continue
		}
		resolved, err := resolveJSONPath(s, evalCtx)
		if err != nil {
			return nil, fmt.Errorf("binding %s: %w", k, err)
		}
		out[k] = resolved
	}
	return out, nil
}

// looksLikeJSONPath returns true for strings that begin with a path-marker.
func looksLikeJSONPath(s string) bool {
	return strings.HasPrefix(s, "$.") || strings.HasPrefix(s, "$[")
}

// name is where the result stands in the answer.
func (m Merge) name() string {
	if m.Path == "" {
		return "enrichment"
	}
	return m.Path
}

// mergeInto attaches an enrichment value into the response per the merge
// strategy. The default strategy attaches under "enrichment".
func mergeInto(response, value any, m Merge) any {
	path := m.name()
	asMap, ok := response.(map[string]any)
	if !ok {
		return map[string]any{
			"upstream": response,
			path:       value,
		}
	}
	asMap[path] = value
	return asMap
}

// ErrSourceMissing is returned by Probe-style helpers when an action's
// configured source isn't registered with the engine.
var ErrSourceMissing = errors.New("enrichment: source not registered")
