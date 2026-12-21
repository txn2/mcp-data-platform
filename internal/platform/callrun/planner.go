package callrun

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Planner holds back the writes of one automation run, so one approval covers
// all of them (#2438). It rides the context the run's session is opened with,
// and the handlers' layer asks it about each write of that run, whatever tool
// or connection it is on, after the call has been authorized.
type Planner interface {
	Write(ctx context.Context, w *Write) Ruling
}

// Write is one tool call of a planned run that would write.
type Write struct {
	Call *callhandler.Call
	// Label is the call in the platform's words, for one its operation does
	// not name: the tool, and the command that decides what it writes.
	Label string
	// Raw are the arguments as the script sent them, its stored secrets still
	// placeholders, and Meta what it sent beside them: where in the script
	// the call was made.
	Raw  json.RawMessage
	Meta mcp.Meta
	// ID is what the policies count the call under.
	ID string
	// Items is how many items the call carries, by the policy that says where
	// to count them.
	Items int
	// Plans is whether a policy that applies plans runs, and Margin the
	// smallest it allows one that runs again to go over by, in percent.
	Plans  bool
	Margin int
	// Kept is whether the connection keeps what callers send.
	Kept bool
	// Known is whether the platform knows the call writes, rather than
	// counting it as a write because it cannot tell.
	Known bool
	// Decide asks every policy that applies and counts the call under ID. It
	// spends no allowance, and leaves a refused call counted: Forget is the
	// planner's to call. quiet drops the messages the policies queue, for a
	// run that repeats one they already spoke about.
	Decide func(ctx context.Context, quiet bool) Verdict
	Forget func(ctx context.Context)
}

// Ruling is what a planner does with a write. The zero value decides it as
// any other call is decided.
type Ruling struct {
	// Answer is what the script gets in place of the call.
	Answer *mcp.CallToolResult
	// Recorded is whether Answer stands for a call the plan recorded.
	Recorded bool
	// Go makes the call without asking the policies again; Runs is what they
	// said when they were asked.
	Go   bool
	Runs []audit.HandlerRun
}

type plannerKey struct{}

// WithPlanner carries p to the calls of the session ctx opens.
func WithPlanner(ctx context.Context, p Planner) context.Context {
	return context.WithValue(ctx, plannerKey{}, p)
}

func plannerOf(ctx context.Context) Planner {
	p, _ := ctx.Value(plannerKey{}).(Planner)
	return p
}

// planned puts one call of a planned run to its planner. done is false for a
// read, and for a write the planner leaves to the policies.
func (e *Evaluator) planned(ctx context.Context, p Planner, in incoming) (res mcp.Result, done bool, err error) {
	c := e.BuildCall(ctx, in.pc, in.req.Params.Name, argsOf(in.req))
	var policies []callhandler.Handler
	if in.pc.Connection != "" {
		policies = e.Index.Match(c, callhandler.KindPolicy)
	}
	d := e.classify(c, policies)
	if !d.Writes {
		return nil, false, nil
	}
	w := &Write{
		Call: c, Label: d.Call, Raw: in.req.Params.Arguments, Meta: in.req.Params.Meta,
		ID: countedAs(in.pc), Items: 1, Kept: callargs.From(ctx) == nil, Known: d.Declared,
	}
	w.by(policies)
	w.Decide = func(ctx context.Context, quiet bool) Verdict { return e.decidePlanned(ctx, w, policies, quiet) }
	w.Forget = func(ctx context.Context) { e.forget(ctx, w.ID) }
	r := p.Write(ctx, w)
	in.pc.Handlers = append(in.pc.Handlers, r.Runs...)
	switch {
	case r.Answer != nil:
		if r.Recorded {
			in.pc.Planned = c.Operation
		}
		return r.Answer, true, nil
	case r.Go:
		res, err = e.carry(ctx, in, c)
		return res, true, err
	}
	return nil, false, nil
}

// by reads from the policies that apply how many items the call carries, and
// whether the run is planned and with what margin.
func (w *Write) by(policies []callhandler.Handler) {
	for i := range policies {
		h := &policies[i]
		if h.ItemsPath != "" && w.Items == 1 {
			w.Items = callhandler.ItemCount(w.Call.Body, h.ItemsPath)
		}
		if h.Plan && (!w.Plans || h.PlanMargin < w.Margin) {
			w.Plans, w.Margin = true, h.PlanMargin
		}
	}
}

// classify tells whether c writes: what a policy that applies says of its
// operation, and otherwise what the platform's classifier says of the call
// (the one a draft refuses writes by).
func (e *Evaluator) classify(c *callhandler.Call, policies []callhandler.Handler) toolwrite.Decision {
	d := toolwrite.Decision{Writes: true, Call: c.Tool}
	if e.Classifier != nil {
		d = e.Classifier.Classify(c.Tool, c.Arguments)
	}
	said := false
	for i := range policies {
		if w, ok := policies[i].Writes[c.Operation]; ok {
			d.Writes, d.Declared = said && d.Writes || w, true
			said = true
		}
	}
	return d
}

// decidePlanned is Decide for a write a planner holds: every policy that
// applies is asked and counts it, no allowance is spent, and what a policy
// that failed was given is not stored, since a plan's bodies are kept in the
// plan alone.
func (e *Evaluator) decidePlanned(ctx context.Context, w *Write, policies []callhandler.Handler, quiet bool) Verdict {
	if len(policies) == 0 {
		return Verdict{Outcome: VerdictRuns}
	}
	if callargs.From(ctx) == nil {
		ctx = callargs.With(ctx, callargs.Unreadable())
	}
	ctx, queued := withNotices(ctx)
	if !quiet {
		defer e.flush(ctx, queued)
	}
	return e.combine(ctx, policies, w.Call, w.ID, false)
}

// PlanError is the refusal that ends a planned run at a write.
func PlanError(code, message, hint string) *mcp.CallToolResult {
	return middleware.BuildErrorResult(middleware.NewToolError(code, CategoryApproval, message, hint))
}

// Answered is the answer a planned call gets in place of being made, holding
// fields.
func Answered(fields map[string]any) *mcp.CallToolResult {
	raw, err := wirejson.Marshal(fields)
	if err != nil {
		raw = []byte("{}")
	}
	return &mcp.CallToolResult{StructuredContent: fields, Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}
}

// DeniedResult is the refusal a denying policy's call answers with.
func DeniedResult(w *Write, v Verdict) *mcp.CallToolResult { return denied(w.Call, v) }

// MergeApprovers adds add to have, each once whatever its case.
func MergeApprovers(have, add []string) []string {
	if len(add) == 0 {
		return have
	}
	return addApprovers(have, add)
}
