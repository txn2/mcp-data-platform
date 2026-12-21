package scriptplan

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// mode is what a planned run is doing with its writes. The zero value is a run
// no policy has asked to plan yet: each write is decided and made as in any
// run.
type mode int

const (
	// holding records each write and makes none.
	holding mode = iota + 1
	// sending makes the recorded writes, one at a time.
	sending
	// limited makes each write as the script asks, up to its limits.
	limited
)

// Refusal codes a planned run's write answers with.
const (
	codeHeld       = "plan_held"
	codeNeedsLive  = "plan_needs_answers"
	codePlanFile   = "plan_file"
	codeOverLimit  = "plan_limit"
	codePlanFailed = "plan_failed"
)

// maxKept is how much of a run's writes one plan holds.
const maxKept = 32 << 20

// Pass is one execution of a run whose writes a policy may plan. Its zero
// pointer is a run that is not planned: every method answers as if the
// feature were not there.
type Pass struct {
	m   *Manager
	run *script.Run
	sc  *script.Script
	v   *script.Version

	// engine executes the script, and session and writer are what the run
	// calls through, unwrapped.
	engine  Engine
	session scriptrun.Caller
	writer  scriptrun.Exporter

	mu   sync.Mutex
	mode mode
	// whole is a script that needs its writes' answers: it is held from its
	// start, and runs again for real rather than having its writes sent.
	whole bool
	// rest is what a limited run is holding once it was stopped: it is sent
	// as it is recorded, whatever the script needs.
	rest    bool
	effects []planbody.Effect
	kept    int
	// notKept is why the effects may not be stored, and dropped that they
	// were too much to hold at all.
	notKept string
	dropped bool
	// made counts the writes the run made before it was held.
	made int
	// margin is the smallest a policy that planned the run allows.
	margin  int
	planned bool
	// held is whether anything waits for a person, asks what each policy
	// last said, and approvers who may answer.
	held      bool
	asks      []approval.HandlerAsk
	approvers []string
	persona   string

	// writing is a file being written, whose delivery to a bucket is a call of
	// its own, and delivery that call when the plan held it.
	writing  bool
	delivery *delivery

	// measured is what a run that needs its writes' answers was counted to
	// make, and done what it has made since, run for real.
	measured, done planbody.Tally
	// pending is the write a limited run is making.
	pending *planbody.Effect

	approved *planstore.Approved
	sent     sendState
	txs      map[string]transaction
	reads    map[string]bool
	// waiting is that the run ends waiting on a request, and remainder that
	// the request is for what is left of a run that wrote some of it.
	waiting   bool
	remainder bool
}

// delivery is the call that would have put a file in a bucket: what the
// policies said of it, and how to drop what they counted. The file is held in
// its place.
type delivery struct {
	said   callrun.Verdict
	forget func()
	kept   bool
}

// measuring reports whether the run is only being counted, to be run again: what
// it holds is never sent from the record.
func (p *Pass) measuring() bool { return p.whole && !p.rest }

// admits reports whether an approved run may do one more e. A run nobody has
// approved is held to its policies alone, which count for themselves.
func (p *Pass) admits(e *planbody.Effect) bool {
	return p.approved == nil || p.approved.Row.Limits.Groups.Admits(p.done, e)
}

// Write answers one write of the run, in whichever session it was made
// (callrun.Planner).
func (p *Pass) Write(ctx context.Context, w *callrun.Write) callrun.Ruling {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !w.Known && p.reads[w.Call.Tool] {
		return callrun.Ruling{}
	}
	switch p.mode {
	case holding:
		return p.hold(ctx, w)
	case sending:
		return p.send(ctx, w)
	case limited:
		return p.under(ctx, w)
	default:
		if !w.Plans {
			if !p.writing {
				p.made++
			}
			return callrun.Ruling{}
		}
	}
	if msg := p.openWrites(); msg != "" {
		return callrun.Ruling{Answer: callrun.PlanError(codeNeedsLive, msg, planbody.HintAnswers)}
	}
	p.mode = holding
	return p.hold(ctx, w)
}

// hold records one write and answers it as if it had been made.
func (p *Pass) hold(ctx context.Context, w *callrun.Write) callrun.Ruling {
	v := w.Decide(ctx, false)
	return p.holdDecided(ctx, w, v)
}

// holdDecided is hold for a write the policies have been asked about.
func (p *Pass) holdDecided(ctx context.Context, w *callrun.Write, v callrun.Verdict) callrun.Ruling {
	if v.Outcome == callrun.VerdictDenied {
		w.Forget(ctx)
		return callrun.Ruling{Answer: callrun.DeniedResult(w, v), Runs: v.Runs}
	}
	p.ask(w, v)
	forget := func() { w.Forget(context.WithoutCancel(ctx)) }
	if p.writing {
		// The file is held whole, by the export that is making this call.
		p.delivery = &delivery{said: v, forget: forget, kept: w.Kept}
		return callrun.Ruling{Answer: callrun.PlanError(codeHeld, "the file waits with the rest of the run's plan", ""), Runs: v.Runs}
	}
	e := planbody.Of(w)
	files, err := p.pin(ctx, w)
	if err != nil {
		w.Forget(ctx)
		return callrun.Ruling{Answer: callrun.PlanError(codePlanFile, err.Error(), "The file is read when the plan is made, so what is approved is what is sent."), Runs: v.Runs}
	}
	e.Files, e.Runs = files, v.Runs
	e.Forget = forget
	p.keep(e, w.Kept)
	return callrun.Ruling{Answer: plannedAnswer(w.Call.Tool), Recorded: true, Runs: v.Runs}
}

// ask keeps what the policies said of one write: the last thing each said, so
// a policy that counts names the whole run's count.
func (p *Pass) ask(w *callrun.Write, v callrun.Verdict) {
	if w.Plans && (!p.planned || w.Margin < p.margin) {
		p.planned, p.margin = true, w.Margin
	}
	if p.persona == "" {
		p.persona = w.Call.Persona
	}
	if v.Outcome != callrun.VerdictHeld {
		return
	}
	p.held = true
	p.approvers = callrun.MergeApprovers(p.approvers, v.Approvers)
	for _, a := range v.Asks {
		if i := slices.IndexFunc(p.asks, func(have approval.HandlerAsk) bool { return have.ID == a.ID }); i >= 0 {
			p.asks[i] = a
			continue
		}
		p.asks = append(p.asks, a)
	}
}

// keep records e, or only counts it when the plan has grown past what one may
// hold.
func (p *Pass) keep(e planbody.Effect, kept bool) {
	if !kept && p.notKept == "" {
		p.notKept = e.Connection + " does not keep what callers send"
	}
	p.kept += e.Size()
	if p.kept > maxKept && !p.dropped {
		p.dropped = true
		p.notKept = fmt.Sprintf("the run's writes are over %d MB together, more than a plan keeps", maxKept>>20)
		for i := range p.effects {
			p.effects[i].Args, p.effects[i].Output = nil, nil
		}
	}
	if p.dropped {
		e.Args, e.Output = nil, nil
	}
	p.effects = append(p.effects, e)
}

// send answers a write made while the recorded effects are sent.
func (p *Pass) send(ctx context.Context, w *callrun.Write) callrun.Ruling {
	if p.approved == nil {
		// Decided when it was recorded, moments ago, in this same run.
		return callrun.Ruling{Go: true, Runs: p.effects[p.sent.at-1].Runs}
	}
	v := w.Decide(ctx, true)
	switch {
	case v.Outcome == callrun.VerdictDenied:
		w.Forget(ctx)
		return callrun.Ruling{Answer: callrun.DeniedResult(w, v), Runs: v.Runs}
	case v.Outcome == callrun.VerdictRuns || p.approved.Covers(v.Asks):
		return callrun.Ruling{Go: true, Runs: v.Runs}
	}
	w.Forget(ctx)
	p.ask(w, v)
	p.sent.stopped = true
	return callrun.Ruling{Answer: callrun.PlanError(codeHeld, p.uncovered(v), ""), Runs: v.Runs}
}

// uncovered says which policies hold a write the approval did not answer.
func (*Pass) uncovered(v callrun.Verdict) string {
	who := make([]string, 0, len(v.Asks))
	for _, a := range v.Asks {
		who = append(who, a.Script)
	}
	return "a policy the approval did not cover holds it: " + strings.Join(who, ", ")
}

// under makes a write of a limited run, or stops making them: past its
// limits, and at a policy the approval did not answer, the rest of the run is
// held for a request of its own.
func (p *Pass) under(ctx context.Context, w *callrun.Write) callrun.Ruling {
	if !p.planned && !w.Plans {
		// No policy plans this run: what applies to the call decides it.
		return callrun.Ruling{}
	}
	e := planbody.Of(w)
	over := !p.writing && !p.admits(&e)
	// Quiet: the policies spoke when the run was measured.
	v := w.Decide(ctx, true)
	switch {
	case v.Outcome == callrun.VerdictDenied:
		w.Forget(ctx)
		return callrun.Ruling{Answer: callrun.DeniedResult(w, v), Runs: v.Runs}
	case !over && (v.Outcome == callrun.VerdictRuns || p.approved.Covers(v.Asks)):
		return p.goes(ctx, w, v, &e)
	}
	if msg := p.stop(w.Kept); msg != "" {
		w.Forget(ctx)
		return callrun.Ruling{Answer: callrun.PlanError(codeOverLimit, msg, ""), Runs: v.Runs}
	}
	return p.holdDecided(ctx, w, v)
}

// goes lets a limited run make a write, recorded as begun. One made to deliver
// a file is part of writing that file, which was.
func (p *Pass) goes(ctx context.Context, w *callrun.Write, v callrun.Verdict, e *planbody.Effect) callrun.Ruling {
	if !p.writing {
		if err := p.begin(ctx, e); err != nil {
			w.Forget(ctx)
			return callrun.Ruling{Answer: callrun.PlanError(codePlanFailed, err.Error(), ""), Runs: v.Runs}
		}
	}
	return callrun.Ruling{Go: true, Runs: v.Runs}
}

// begin counts a write a limited run is about to make, and records that it is
// being made: a run its worker lost here is never run again.
func (p *Pass) begin(ctx context.Context, e *planbody.Effect) error {
	p.done = p.done.Add(e)
	p.pending = e
	p.sent.at++
	return p.mark(ctx, p.sent.at, p.sent.at-1)
}

// stop turns a limited run to holding what is left of it, or says why it
// cannot.
func (p *Pass) stop(kept bool) string {
	why := ""
	switch {
	case !kept:
		why = "the connection does not keep what callers send"
	case !p.m.plans.Seals():
		why = planstore.NoKey
	case p.openWrites() != "":
		why = "a database transaction is open"
	}
	calls, _ := p.done.Calls()
	if why != "" {
		return fmt.Sprintf("the run was stopped for another approval after it had made %s, and what is left cannot wait for one: %s. The rest was not sent",
			approval.Count(calls, "call"), why)
	}
	p.mode, p.rest, p.held, p.effects, p.kept = holding, true, true, nil, 0
	if p.approved != nil {
		p.approvers = callrun.MergeApprovers(p.approvers, p.approved.Request.Approvers)
	}
	return ""
}

// release drops what the policies counted for effects from the i-th on: they
// were not made, or are counted again when they are.
func (p *Pass) release(from int) {
	for i := from; i < len(p.effects); i++ {
		if p.effects[i].Forget != nil {
			p.effects[i].Forget()
			p.effects[i].Forget = nil
		}
	}
}

// pin is the version of each stored file a call names, found as the caller.
func (p *Pass) pin(ctx context.Context, w *callrun.Write) (map[string]int, error) {
	out := map[string]int{}
	if p.m.files == nil {
		return out, nil
	}
	for _, name := range planbody.FilesNamed(w.Call.Arguments) {
		f, err := p.m.files.Find(ctx, name, storedfile.Want{})
		if err != nil {
			return nil, fmt.Errorf("the call names %s: %w", name, err)
		}
		out[name] = f.Version
	}
	return out, nil
}

var _ callrun.Planner = (*Pass)(nil)
