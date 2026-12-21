// Package scriptgate is platform.require_approved (#2439): a script names a
// stored file, and goes on only once somebody has approved the version of it
// the script is about to read.
//
// With the version approved the call answers its number, and from there the
// run is held to that version: every read of the file serves it, whichever
// tool or host call makes it, however many newer ones are uploaded meanwhile.
// Without an approval the script stops there. The run files one request for
// that version, shared by every run that needs it from the same approvers, and
// waits; the approval starts a run in its place, which runs the script again
// from the start and is answered.
//
// The script runs again, so it asks before it writes: a run that has written
// anything is refused the question, approved or not.
//
// It wraps scriptplan: a run approved to read a version may still have its
// writes planned, and wait a second time for those.
package scriptgate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Approvals is the queue versions are asked about in.
type Approvals interface {
	SubmitFile(ctx context.Context, in approval.SubmitFile) (*approval.Request, error)
	FileDecision(ctx context.Context, in approval.SubmitFile) (*approval.Request, error)
}

// Config is what the gate is built over.
type Config struct {
	Plans     *scriptplan.Manager
	Approvals Approvals
	Files     storedfile.Finder
	Store     Store
	// Caller is who a session's calls are made as, which decides what files
	// the gate finds: those the session could open itself.
	Caller func(ctx context.Context) *middleware.PlatformContext
	// Classifier tells the calls that write from those that read.
	Classifier *toolwrite.Classifier
}

// Manager gates runs. A nil Manager gates none.
type Manager struct{ cfg Config }

// New is a manager over cfg, nil without a queue to ask in or a place to keep
// what a run is held to.
func New(cfg Config) *Manager {
	if cfg.Approvals == nil || cfg.Store == nil || cfg.Files == nil || cfg.Caller == nil || cfg.Classifier == nil {
		return nil
	}
	return &Manager{cfg: cfg}
}

// Start begins moving on the runs that wait on a request.
func (m *Manager) Start(ctx context.Context) {
	if m != nil {
		m.cfg.Plans.Start(ctx)
	}
}

// Stop ends what Start began.
func (m *Manager) Stop() {
	if m != nil {
		m.cfg.Plans.Stop()
	}
}

// PlansWhile has runs planned while on reports that some policy asks for it.
func (m *Manager) PlansWhile(on func() bool) {
	if m != nil {
		m.cfg.Plans.PlansWhile(on)
	}
}

// Pass is one execution of a run. A nil Pass is a run nothing gates or plans.
type Pass struct {
	m    *Manager
	run  *script.Run
	sc   *script.Script
	plan *scriptplan.Pass
	// held is the run as the stores of files read it.
	held *producedby.Run
	// watched is whether the run's writes are followed: a script that cannot
	// call the gate has none of its calls looked at.
	watched bool
	// files are the versions the run asked about, in order, and asked the one
	// it stopped for.
	files []runwait.File
	asked *asked
}

// member is the name a script calls the gate by.
const member = "require_approved"

// Begin starts one execution of a run, held to the versions the run it
// continues, or an earlier attempt of it, was.
func (m *Manager) Begin(ctx context.Context, run *script.Run, sc *script.Script, v *script.Version) (*Pass, error) {
	var p *Pass
	if m == nil {
		return p, nil
	}
	p = &Pass{
		m: m, run: run, sc: sc, plan: m.cfg.Plans.Begin(run, sc, v), held: &producedby.Run{ID: run.ID},
		watched: strings.Contains(v.Source, member) || strings.Contains(v.Source, "load("),
	}
	if run.ContinuesRunID == "" && run.Attempt <= 1 {
		return p, nil
	}
	held, err := m.cfg.Store.Held(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, h := range held {
		p.held.Hold(h.Kind, h.ID, h.At)
	}
	return p, nil
}

type passKey struct{}

// In carries p to the calls of the session the run opens.
func (p *Pass) In(ctx context.Context) context.Context {
	if p == nil {
		return ctx
	}
	return p.plan.In(context.WithValue(producedby.InRun(ctx, p.held), passKey{}, p))
}

// Run executes the run opts describe.
func (p *Pass) Run(ctx context.Context, opts scriptrun.Options) (*scriptrun.Result, error) {
	if p == nil {
		return scriptrun.Run(ctx, opts)
	}
	return p.plan.Run(producedby.InRun(ctx, p.held), opts, p.execute)
}

// execute runs the script once, with its writes followed from its start.
func (p *Pass) execute(ctx context.Context, opts scriptrun.Options) (*scriptrun.Result, error) {
	w := &wrote{p: p, unknown: map[string]bool{}}
	res, err := scriptrun.Run(ctx, w.over(opts))
	if stop, ok := errors.AsType[*asked](err); ok {
		p.asked = stop
	}
	return res, err
}

// Unrecorded reports whether the run's calls are kept in no recording: one
// that waits, whose script runs again.
func (p *Pass) Unrecorded() bool { return p != nil && (p.asked != nil || p.plan.Unrecorded()) }

// fileTimeout bounds filing the request, which a stopping worker still does.
const fileTimeout = 15 * time.Second

// Finish settles what the run came to: one that stopped for a version files
// its request and waits. It is called once the run's outcome is known, before
// it is recorded.
func (p *Pass) Finish(ctx context.Context, res *script.RunResult) {
	if p == nil {
		return
	}
	p.plan.Finish(ctx, res)
	res.Metrics.Files = p.files
	if p.asked == nil || res.Status != script.RunStatusFailed {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fileTimeout)
	defer cancel()
	r, err := p.m.cfg.Approvals.SubmitFile(ctx, approval.SubmitFile{
		Script: p.sc.Name, Owner: p.sc.OwnerEmail, File: p.asked.file, Approvers: p.asked.approvers,
	})
	if err != nil {
		res.Cause = runstate.CausePlatform
		res.Error = fmt.Sprintf("the run needs version %d of %s approved, and the request could not be filed: %s", p.asked.file.Version, p.asked.file.Name, err)
		return
	}
	res.Status, res.RequestID, res.Error, res.Cause = runwait.StatusWaiting, r.ID, "", ""
	res.State, res.Checkpoint, res.Result = nil, nil, nil
}
