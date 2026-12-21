package scriptexec

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptincident"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// notifyOutcome tells the owner and the operator's channels what a finished
// run means for its automation's failure incident (#2041): a failed scheduled
// run opens one, or is counted on the one already open; a succeeded run closes
// it. A canceled run does neither.
//
// Only a scheduled failure is told. A run somebody asked for through
// run_script reports its own failure in the tool response they are already
// reading, and mailing that as well would be telling a person something they
// just read. A schedule is the case with nobody present, which is the whole
// reason this exists.
func (w *worker) notifyOutcome(ctx context.Context, run *script.Run, sc *script.Script, res script.RunResult) {
	if sc == nil || (w.cfg.notifier == nil && w.cfg.channels == nil) {
		return
	}
	alerts := scriptincident.Alerter{Store: w.cfg.incidents, PortalURL: w.cfg.portalURL}
	if w.cfg.notifier != nil {
		alerts.Notifier = w.cfg.notifier
	}
	if w.cfg.channels != nil {
		alerts.Channels = w.cfg.channels
	}
	res = scriptincident.RecordedResult(ctx, w.cfg.runs, run, res)
	switch {
	// An event run (#2332) has nobody present either: the sender was
	// answered when the event was stored. Nor has a run an approval started
	// (#2438): who asked may have left days ago.
	case res.Status == script.RunStatusFailed && unattended(run):
		alerts.Failed(ctx, run, sc, res, func() int { return scriptincident.Repeats(ctx, w.cfg.runs, sc.ID) })
	case res.Status == script.RunStatusSucceeded:
		alerts.Succeeded(ctx, run, sc)
	}
}

// unattended reports whether nobody waits on a run: one that continues
// another was started by an approval.
func unattended(run *script.Run) bool {
	return run.Trigger == script.TriggerSchedule || run.Trigger == runstate.TriggerEvent || run.Trigger == runstate.TriggerData || run.ContinuesRunID != ""
}
