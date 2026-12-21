package scriptplan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Engine executes the script opts describe once (scriptrun.Run).
type Engine func(ctx context.Context, opts scriptrun.Options) (*scriptrun.Result, error)

// Run executes the run opts describe, planned when a policy asks for it: the
// script by engine, as often as planning it takes. A nil p runs it as it is.
func (p *Pass) Run(ctx context.Context, opts scriptrun.Options, engine Engine) (*scriptrun.Result, error) {
	if p == nil {
		return engine(ctx, opts)
	}
	p.engine, p.session, p.writer = engine, opts.Caller, opts.Exporter
	sends, err := p.sendsPlan(ctx)
	if err != nil {
		return nil, err
	}
	if sends {
		return p.runApproved(ctx, opts)
	}
	began := time.Now()
	res, err := p.engine(ctx, p.first(opts))
	if err != nil {
		p.release(0)
		return p.unsaved(res), p.explained(err)
	}
	if p.mode != holding || len(p.effects) == 0 || p.whole && !p.planned {
		return p.unplanned(ctx, opts, res, began)
	}
	return p.sendOrWait(ctx, opts, res, began)
}

// sendsPlan reports whether the run was started to send what another planned,
// which one started by any other approval was not.
func (p *Pass) sendsPlan(ctx context.Context) (bool, error) {
	if p.run.Trigger != runwait.TriggerApproval {
		return false, nil
	}
	return p.m.plans.WaitedOnPlan(ctx, p.run)
}

// first is opts for the script's first execution. Nothing a run measured as a
// whole prints or is answered is the run's: only the one that writes is
// recorded.
func (p *Pass) first(opts scriptrun.Options) scriptrun.Options {
	out := p.wrapped(opts)
	if p.whole {
		p.mode = holding
		out.Live, out.OnCall = scriptlive.New(opts.MaxLogBytes, opts.MaxResultBytes), nil
	}
	return out
}

// sendOrWait is what comes of a planned run: it waits for an approval, sends
// what it holds, or runs again within what no policy stopped.
func (p *Pass) sendOrWait(ctx context.Context, opts scriptrun.Options, res *scriptrun.Result, began time.Time) (*scriptrun.Result, error) {
	again := p.whole || p.dropped
	if kept, why := p.keeps(); (again || p.held && !kept) && !p.whole && p.made > 0 {
		p.release(0)
		return p.unsaved(res), fmt.Errorf("the run had made %s before its writes were planned, and %s, so it can be neither sent as planned nor run again. %s",
			approval.Count(p.made, "write"), why, planbody.HintAnswers)
	}
	opts.Timeout = max(opts.Timeout-time.Since(began), minSend)
	switch {
	case p.held:
		return p.waits(&opts, res), nil
	case again:
		return p.runLimited(ctx, opts)
	}
	return p.sendNow(ctx, opts, res)
}

// minSend is the least time a run that used its own measuring itself has left
// to send in.
const minSend = 30 * time.Second

// waits leaves the run waiting on a request for everything it holds, with no
// record of a file that is not written yet.
func (p *Pass) waits(opts *scriptrun.Options, res *scriptrun.Result) *scriptrun.Result {
	p.release(0)
	p.waiting = true
	calls, items := (&planbody.Payload{Effects: p.effects}).Tally().Calls()
	p.logf(opts, "Waiting for approval to send %s with %s.", approval.Count(calls, "call"), approval.Count(items, "item"))
	out := *res
	if opts.Live != nil {
		out.Log, out.LogTruncated = opts.Live.Log()
	}
	out.Exports = p.written(res.Exports)
	return &out
}

// leftover has what a stopped send had not sent wait for a request of its
// own, from the effect it stopped at.
func (p *Pass) leftover(opts *scriptrun.Options, res *scriptrun.Result) (*scriptrun.Result, error) {
	if kept, why := p.keeps(); !kept {
		return p.unsaved(res), fmt.Errorf("the run was stopped for another approval after it had sent %s, and what is left cannot wait for one: %s",
			p.sentText(), why)
	}
	p.remainder, p.effects = true, p.effects[p.sent.at-1:]
	for i := range p.effects {
		p.effects[i].Args = p.sent.names.In(p.effects[i].Args)
	}
	return p.waits(opts, res), nil
}

// written is records less those of files the plan holds.
func (p *Pass) written(records []scriptrun.ExportRecord) []scriptrun.ExportRecord {
	return slices.DeleteFunc(slices.Clone(records), func(e scriptrun.ExportRecord) bool {
		token := p.tokens()
		return strings.HasPrefix(e.AssetID, token) || strings.HasPrefix(e.ResourceID, token) || strings.HasPrefix(e.Key, token)
	})
}

// tokens is what every token of this run's held files begins with.
func (p *Pass) tokens() string { return "planned-" + p.run.ID + "-" }

// unplanned is a run no policy asked to plan, or that had nothing to hold:
// done as it is, except that one held from its start has only been measured,
// and is run.
func (p *Pass) unplanned(ctx context.Context, opts scriptrun.Options, res *scriptrun.Result, began time.Time) (*scriptrun.Result, error) {
	if !p.whole {
		return res, nil
	}
	opts.Timeout = max(opts.Timeout-time.Since(began), minSend)
	return p.runLimited(ctx, opts)
}

// wrapped is opts with the run's calls and files passing through p.
func (p *Pass) wrapped(opts scriptrun.Options) scriptrun.Options {
	opts.Caller = &caller{p: p, next: p.session}
	if p.writer != nil {
		opts.Exporter = &exporter{p: p, next: p.writer}
	}
	if opts.Tokens != nil {
		opts.Tokens = &secrets{p: p, next: opts.Tokens}
	}
	return opts
}

// rerun reports whether approving the plan runs the script again rather than
// sending what was recorded.
func (p *Pass) rerun() bool { return p.whole || p.notKept != "" || !p.m.plans.Seals() }

// explained adds to a failure that a planned write's placeholder answer may be
// behind it.
func (p *Pass) explained(err error) error {
	if p.whole || len(p.effects) == 0 {
		return err
	}
	return fmt.Errorf("%w\nThe run was being planned, and nothing it planned was sent. Each write it planned was answered with a "+
		"placeholder; if the script reads what its writes answer, set %s = True at its top", err, planbody.NeedsAnswers)
}

// sendNow sends a plan every policy allowed, in the run that made it.
func (p *Pass) sendNow(ctx context.Context, opts scriptrun.Options, res *scriptrun.Result) (*scriptrun.Result, error) {
	sent, err := p.sendFrom(ctx, opts, 1)
	out := p.joined(res, sent)
	if err != nil {
		return p.unsaved(out), err
	}
	return out, nil
}

// unsaved is a failed run's result without what it saved while its writes were
// held: a checkpoint that counts work nothing was sent for is not kept.
func (p *Pass) unsaved(res *scriptrun.Result) *scriptrun.Result {
	if res == nil || len(p.effects) == 0 {
		return res
	}
	out := *res
	out.State, out.Checkpoint, out.Return = nil, nil, nil
	return &out
}

// joined is a run's own result with what sending its plan did: the files it
// wrote under their real names, and what they are named in anything it saved.
func (p *Pass) joined(res, sent *scriptrun.Result) *scriptrun.Result {
	out := *res
	if sent != nil {
		out.Log, out.LogTruncated = sent.Log, sent.LogTruncated // the run's one log, both halves printed to it
		out.Steps += sent.Steps
		out.Duration += sent.Duration
	}
	out.Exports = append(p.written(res.Exports), p.sent.exports...)
	p.name(&out)
	return &out
}

// name puts the real names of the files written into what the run saves.
func (p *Pass) name(res *scriptrun.Result) {
	if s, err := planbody.InValue(p.sent.names, res.State); err == nil {
		res.State = s
	}
	if c, err := planbody.InValue(p.sent.names, res.Checkpoint); err == nil {
		res.Checkpoint = c
	}
	if len(res.Return) > 0 {
		res.Return = p.sent.names.In(res.Return)
	}
}

// runLimited runs the script for real, asking its policies about each write
// and holding an approved one to its plan's counts. Where either stops it, the
// rest is held and waits for a request of its own.
func (p *Pass) runLimited(ctx context.Context, opts scriptrun.Options) (*scriptrun.Result, error) {
	p.release(0)
	p.measured = (&planbody.Payload{Effects: p.effects}).Tally()
	p.mu.Lock()
	p.mode, p.effects, p.kept, p.held, p.asks = limited, nil, 0, false, nil
	p.dropped, p.notKept, p.approvers = false, "", nil
	p.mu.Unlock()
	res, err := p.engine(ctx, p.wrapped(opts))
	if err != nil {
		p.release(0)
		if len(p.effects) > 0 {
			return p.unsaved(res), fmt.Errorf("the run was stopped for another approval after it had sent %s, and planning what is left failed, so none of that was sent: %w",
				approval.Count(p.sent.calls, "call"), err)
		}
		return res, err
	}
	if len(p.effects) == 0 {
		return res, nil
	}
	if kept, why := p.keeps(); !kept {
		p.release(0)
		return p.unsaved(res), fmt.Errorf("the run was stopped for another approval after it had sent %s, and what is left cannot wait for one: %s",
			approval.Count(p.sent.calls, "call"), why)
	}
	p.remainder = true
	return p.waits(&opts, res), nil
}

// runApproved sends the plan the run was started for.
func (p *Pass) runApproved(ctx context.Context, opts scriptrun.Options) (*scriptrun.Result, error) {
	a, err := p.m.plans.Open(ctx, p.run)
	if err != nil {
		return nil, err
	}
	p.approved, p.planned = a, true
	if msg := a.Interrupted(); msg != "" {
		return nil, errors.New(msg)
	}
	if a.Row.Mode == approval.PlanRerun {
		return p.runLimited(ctx, opts)
	}
	if err := p.unchanged(ctx, a); err != nil {
		return nil, err
	}
	p.effects = a.Payload.Effects
	// What an earlier attempt of the run finished.
	for i := range p.effects[:min(a.Row.Sent, len(p.effects))] {
		p.sent.count(&p.effects[i])
	}
	res, err := p.sendFrom(ctx, opts, a.Row.Sent+1)
	if res == nil {
		return nil, err
	}
	out := *res
	out.Exports, out.State, out.Checkpoint, out.Return = p.sent.exports, a.Payload.State, a.Payload.Checkpoint, a.Payload.Result
	p.name(&out)
	if err != nil {
		out.State, out.Checkpoint, out.Return = nil, nil, nil
		return &out, err
	}
	if p.sent.stopped {
		return p.leftover(&opts, &out)
	}
	return &out, nil
}

// unchanged refuses to send a plan whose saved state the script has moved on
// from: the run could not commit it.
func (p *Pass) unchanged(ctx context.Context, a *planstore.Approved) error {
	if a.Payload.State == nil && a.Payload.Checkpoint == nil {
		return nil
	}
	now, err := p.m.plans.StateRevision(ctx, p.run.ScriptID)
	if err != nil {
		return err
	}
	if now != p.run.StateRevision {
		return errors.New("the script's saved state changed while the plan waited, so nothing was sent; run the script again")
	}
	return nil
}

// Unrecorded reports whether the run's calls are kept in no recording: one
// that waits, whose calls are the plan's to keep and delete, and one that sent
// a plan, whose script made none.
func (p *Pass) Unrecorded() bool {
	if p == nil {
		return false
	}
	return p.waiting || p.approved != nil && p.approved.Row.Mode == approval.PlanExact
}

// Finish settles what the run came to: a plan that waits is filed, and one
// that was sent is ended. It is called once the run's outcome is known, before
// it is recorded.
func (p *Pass) Finish(ctx context.Context, res *script.RunResult) {
	if p == nil {
		return
	}
	res.Metrics.Plan = p.counts()
	stopping := ctx.Err() != nil
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	next := ""
	if p.waiting && res.Status == script.RunStatusSucceeded {
		next = p.waitOn(ctx, res)
	}
	if p.approved == nil || stopping && res.Status != script.RunStatusSucceeded && next == "" {
		// A run its worker gives back is taken up where it stopped.
		return
	}
	result := approval.PlanResult{RunID: p.run.ID, Sent: p.sent.calls, Error: cmp.Or(p.sent.reason, res.Error), NextRequestID: next}
	if plan := p.approved.Request.Plan; plan != nil {
		// A script run again may send more than was planned, within its limits.
		result.Of = max(plan.Calls, p.sent.calls)
	}
	p.m.plans.Conclude(ctx, p.approved.Request.ID, result)
}

// counts is what the run says of its plan, nil when no policy planned it.
func (p *Pass) counts() *runwait.Counts {
	if !p.planned {
		return nil
	}
	c := &runwait.Counts{Sent: p.sent.calls, SentItems: p.sent.items}
	switch {
	case p.waiting || p.approved == nil && p.measured == nil:
		c.Calls, c.Items = (&planbody.Payload{Effects: p.effects}).Tally().Calls()
	case p.approved == nil:
		c.Calls, c.Items = p.measured.Calls()
	}
	if p.approved != nil && p.approved.Request.Plan != nil {
		c.Approved = p.approved.Request.Plan.Calls
	}
	return c
}

// waitOn stores the plan and files its request, and leaves the run waiting on
// it. The run is failed when it cannot.
func (p *Pass) waitOn(ctx context.Context, res *script.RunResult) string {
	id, err := p.submit(ctx, res)
	if err != nil {
		res.Status, res.Cause = script.RunStatusFailed, runstate.CausePlatform
		res.Error = "the run's plan could not be filed for approval, and nothing it planned was sent: " + err.Error()
		return ""
	}
	res.Status, res.RequestID = runwait.StatusWaiting, id
	res.State, res.Checkpoint, res.Result = nil, nil, nil
	return id
}

// submit is waitOn's work.
func (p *Pass) submit(ctx context.Context, res *script.RunResult) (string, error) {
	body := &planbody.Payload{Effects: p.effects, State: res.State, Checkpoint: res.Checkpoint, Result: res.Result}
	counts := body.Tally()
	allowed := planbody.Limits{Groups: counts}
	plan := approval.Plan{Mode: approval.PlanExact, Groups: counts}
	plan.Calls, plan.Items = counts.Calls()
	if !p.remainder && p.rerun() {
		allowed.Groups = counts.Raised(p.margin)
		plan.Mode = approval.PlanRerun
		plan.MaxCalls, plan.MaxItems = allowed.Groups.Calls()
	}
	plan.Kept, plan.NotKept = p.keeps()
	return p.m.plans.Submit(ctx, allowed, body, approval.SubmitPlan{
		ScriptID: p.sc.ID, Script: p.sc.Name, Version: p.run.Version, RunID: p.run.ID,
		Connection: counts.Connections(), Plan: plan, Handlers: p.asks, Approvers: p.approvers,
		RequesterEmail: p.sc.OwnerEmail, RequesterPersona: p.persona,
	})
}

// keeps reports whether what the run would send may be stored, and why not.
func (p *Pass) keeps() (kept bool, why string) {
	switch {
	case p.notKept != "":
		return false, p.notKept
	case !p.m.plans.Seals():
		return false, planstore.NoKey
	}
	return true, ""
}
