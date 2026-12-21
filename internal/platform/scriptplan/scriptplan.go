// Package scriptplan holds an automation run's writes until one approval
// covers all of them (#2438).
//
// A policy may plan a run instead of deciding its calls one at a time. The
// first write such a policy matches is recorded and answered as if it had been
// made, and so is every write after it, on whatever connection, while reads go
// on as they are. When the script ends, the run has said everything it would
// send. Under every policy's limit it is sent at once, in the same run. Over
// one, the run files a single request and waits; the approval starts a second
// run, which sends exactly what was recorded.
//
// A script whose later calls are built from what earlier ones answered cannot
// be recorded that way. It says so (NeedsAnswers), is measured with nothing
// written, and on approval runs again for real, up to what was approved.
//
// What a plan holds are the bodies of calls nobody has approved. They are kept
// sealed, bound to their request, in script_plans and nowhere else, and are
// deleted when the request ends.
package scriptplan

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Manager plans runs. A nil Manager plans none.
type Manager struct {
	plans *planstore.Keeper
	files storedfile.Finder
	// planned reports whether any policy in force plans runs.
	planned func() bool
}

// New is a manager that keeps its plans in plans and finds the files a planned
// call names with files. Nil without somewhere to keep them.
func New(plans *planstore.Keeper, files storedfile.Finder) *Manager {
	if plans == nil {
		return nil
	}
	return &Manager{plans: plans, files: files}
}

// Start begins moving on the runs that wait on a plan.
func (m *Manager) Start(ctx context.Context) {
	if m != nil {
		m.plans.Start(ctx)
	}
}

// Stop ends what Start began.
func (m *Manager) Stop() {
	if m != nil {
		m.plans.Stop()
	}
}

// PlansWhile has m plan runs while on reports that some policy asks for it.
// It is set once, before any run starts.
func (m *Manager) PlansWhile(on func() bool) {
	if m != nil {
		m.planned = on
	}
}

// Begin starts one execution of a run, nil for one that is not planned: no
// policy plans runs, or only an administrator may read what the run was given
// (a watch's, an integration's).
func (m *Manager) Begin(run *script.Run, sc *script.Script, v *script.Version) *Pass {
	if m == nil || runstate.AdminsOnly(run.Trigger) {
		return nil
	}
	if run.Trigger != runwait.TriggerApproval && (m.planned == nil || !m.planned()) {
		return nil
	}
	return &Pass{
		m: m, run: run, sc: sc, v: v, whole: planbody.NeedsItsAnswers(v.Source),
		txs: map[string]transaction{}, reads: map[string]bool{},
	}
}

// In carries p to the calls of the session the run opens.
func (p *Pass) In(ctx context.Context) context.Context {
	if p == nil {
		return ctx
	}
	return callrun.WithPlanner(ctx, p)
}
