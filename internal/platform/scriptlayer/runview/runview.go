// Package runview holds what a run a tool reports says about itself: why it
// failed, whether its worker is still there, the state it read and saved, and who
// looked at it.
package runview

import (
	"cmp"
	"encoding/json"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// fieldMessage is what a run's answer says of it in a sentence.
const fieldMessage = "message"

// StateFull is the include_state that returns the state objects.
const StateFull = "full"

// State is out with each state object in it replaced by its size in bytes,
// unless include asks for the objects (#2918): together they can be 128 KB.
func State(out map[string]any, include string) map[string]any {
	for _, key := range []string{"state_read", "state_written"} {
		if value, ok := out[key]; ok && include != StateFull {
			raw, _ := json.Marshal(value) // decoded from JSON
			out[key+"_bytes"] = len(raw)
			delete(out, key)
		}
	}
	return out
}

// FailureMessages says, for each cause a run fails with, what it means for
// whoever reads the run: whether there is something in the script to fix, and
// whether running it again is expected to succeed (#1859, #1860, #1861).
var FailureMessages = map[string]string{
	runstate.CauseScript: "The script raised this failure. If it reacted to something outside the script, such as " +
		"data that changed, running it again may succeed; if the same failure repeats, fix the script with " +
		"run_draft and save the fix.",
	runstate.CauseUpstream: "The run failed because a service it called was unavailable or answered with an error: it " +
		"timed out, dropped the connection, kept refusing after the platform waited and retried, or answered the " +
		"script's last call with a server error just before the script stopped. This is usually temporary and " +
		"there is nothing in the script to fix; run it again later, and a schedule tries again at its next fire.",
	runstate.CauseTransient: "The script reported this failure as temporary (fail with retryable=True). There is " +
		"nothing in it to fix yet; run it again later, and a schedule tries again at its next fire.",
	runstate.CauseMemory: "The run held more memory than it is allowed (scripts.worker.max_run_memory), or more than " +
		"its replica had, and fails the same way until it holds less. Page the work, export each page with " +
		"platform.export(..., append=True), and keep only what the next page needs; metrics.peak_memory_bytes is " +
		"what it reached.",
	runstate.CauseWorkerLost: "The worker executing this run stopped without reporting a result each time it was " +
		"tried, most often because the run used more memory than its replica has, so it is not run again. Page the " +
		"work and export each page with platform.export(..., append=True).",
	runstate.CausePlatform: "The platform could not execute the run: its session or its script could not be read, or the run met the platform " +
		"while it was still starting. " +
		"There is nothing in the script to fix; run it again.",
	runstate.CauseStateConflict: "Another run of this script saved its state first, so this run's platform.save_state " +
		"was refused; the outputs it wrote stand. Run it again and it reads the state the other run saved.",
}

// Liveness says what is happening to a running run whose worker is not
// reporting, so it never reads as a run being executed (#1860). Empty for a
// run whose worker is.
func Liveness(run *script.Run, now time.Time) string {
	switch run.Liveness(now) {
	case runstate.LivenessUnresponsive:
		return fmt.Sprintf("The worker executing this run (%s) stopped reporting at %s and is most likely gone, "+
			"a replica that was killed or restarted. The run is taken over when its lease ends at %s, or failed if "+
			"its reclaims are spent; cancel_run ends it now.",
			run.LockedBy, timeText(run.HeartbeatAt), timeText(run.LockedUntil))
	case runstate.LivenessLeaseExpired:
		return fmt.Sprintf("The worker that held this run (%s) stopped reporting and its lease ended at %s. The next "+
			"worker to claim it takes it over, or fails it if its reclaims are spent; cancel_run ends it now.",
			run.LockedBy, timeText(run.LockedUntil))
	default:
		return ""
	}
}

// Result renders a finished run.
func Result(sc *script.Script, run *script.Run) map[string]any {
	out := Summary(sc, run)
	out["log"] = run.Log
	out["log_truncated"] = run.LogTruncated
	// The state read is an input of the run exactly as params are, and what
	// it saved is part of what it did (#1537): a run explains itself from its
	// own row, including the revision it read and the one it wrote.
	out["state_revision"] = run.StateRevision
	out["state_read"] = EmptyObject(run.StateRead)
	if run.StateWritten != nil {
		out["state_written"] = run.StateWritten
		out["state_revision_written"] = run.StateRevisionWritten
		if run.StateCheckpoint {
			// The state saved is the run's last checkpoint (#2003): what it
			// got through before it failed, was halted, or finished without a
			// save_state.
			out["state_checkpoint"] = true
		}
	}
	// The value the run handed back with platform.result (#1845), which is
	// what a caller running a script for an answer came for.
	if run.Result != nil {
		out["result"] = run.Result
	}
	out["metrics"] = run.Metrics
	switch run.Status {
	case script.RunStatusFailed:
		// Why it failed decides whether running it again helps (#1859).
		cause := cmp.Or(run.Cause, runstate.CauseScript)
		out["error"] = run.Error
		out["cause"] = cause
		out["retryable"] = runstate.CauseRetryable(cause)
		out[fieldMessage] = FailureMessages[cause]
	case script.RunStatusRunning:
		if msg := Liveness(run, time.Now()); msg != "" {
			out[fieldMessage] = msg
		}
	case script.RunStatusCanceled:
		out["error"] = run.Error
		out[fieldMessage] = "The run was canceled. The outputs it wrote before it stopped are listed and stand."
	default:
		if msg := Waited(run); msg != "" {
			out[fieldMessage] = msg
		}
	}
	return out
}

// Summary is the shared shape of every run a tool reports, so the answer to
// "run it" and the answer to "what happened" describe a run the same way.
func Summary(sc *script.Script, run *script.Run) map[string]any {
	out := map[string]any{
		"name":        sc.Name,
		"owner_email": sc.OwnerEmail,
		"run_id":      run.ID,
		"status":      run.Status,
		"version":     run.Version,
		"trigger":     run.Trigger,
		"attempt":     run.Attempt,
		"queries":     run.Metrics.Queries,
		"outputs":     emptyOutputs(run.Outputs),
	}
	if run.EventID != "" { // the event an event run was enqueued for (#2332)
		out["event_source"], out["event_id"] = run.EventSource, run.EventID
	}
	if run.Environment != "" { // the environment it ran in, absent for the last (#2696, #3255)
		out["environment"] = run.Environment
	}
	if run.Data != nil { // the file version a data event run was started for (#2439)
		out["data"] = run.Data
	}
	if run.ProjectEvent != nil { // what happened in a project (#3740)
		out["project_event"] = run.ProjectEvent
	}
	approvals(out, run)
	if run.StartedAt != nil {
		out["started_at"] = run.StartedAt.UTC()
	}
	if run.FinishedAt != nil {
		out["finished_at"] = run.FinishedAt.UTC()
		out["duration_ms"] = run.Metrics.DurationMS
	}
	// The statement that ran longest against its timeout (#2073), so an owner
	// sees one approaching its limit before a run fails on it.
	if run.Metrics.SlowestStatement != nil {
		out["slowest_statement"] = run.Metrics.SlowestStatement
	}
	// The latest platform.progress report (#1847): on a running run it is
	// how far the run has got, on a finished one the last thing it said.
	if run.Progress != nil {
		out["progress"] = run.Progress
	}
	if run.CancelRequestedAt != nil && !run.Terminal() {
		out["cancel_requested_by"] = run.CancelRequestedBy
	}
	skipped(out, run)
	holder(out, run)
	runlooked.Fields(out, run.Looked)
	return out
}

// skipped adds why a fire produced nothing (#1986): the open run it waited on,
// what started that run and since when; or why an event was not run (#2332).
// The listing carries it so a reader of the history learns it without opening
// each skip.
func skipped(out map[string]any, run *script.Run) {
	if (run.Status == script.RunStatusSkippedOverlap || run.Status == runstate.StatusSkippedBacklog) && run.Error != "" {
		out["reason"] = run.Error
	}
}

// emptyOutputs normalizes a nil output slice so a response carries a list
// rather than null.
func emptyOutputs(outputs []script.RunOutput) []script.RunOutput {
	if outputs == nil {
		return []script.RunOutput{}
	}
	return outputs
}

// EmptyObject normalizes a nil object so the response carries {} rather than
// null: a script with no state has an empty object, not no object.
func EmptyObject(v map[string]any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	return v
}

// holder adds who holds a run and how each earlier attempt ended
// (#1860), so an orphaned or looping run is visible without the run table.
func holder(out map[string]any, run *script.Run) {
	out["reclaims"] = run.Reclaims
	if len(run.Attempts) > 0 {
		out["attempts"] = run.Attempts
	}
	if run.Status != script.RunStatusRunning {
		return
	}
	out["liveness"] = run.Liveness(time.Now())
	out["locked_by"] = run.LockedBy
	out["locked_until"] = run.LockedUntil
	out["heartbeat_at"] = run.HeartbeatAt
	out["claimed_at"] = run.ClaimedAt
}

// timeText renders a time a message names, or "an unknown time".
func timeText(t *time.Time) string {
	if t == nil {
		return "an unknown time"
	}
	return t.UTC().Format(time.RFC3339)
}

// approvals adds what a run needed approved: the request it waits on, or
// waited on, the run it goes on from (#2438), and the plan or the files' versions
// it is about. get_run follows either run, manage_approval reads the request.
func approvals(out map[string]any, run *script.Run) {
	if run.RequestID != "" {
		out["request_id"] = run.RequestID
	}
	if run.ContinuesRunID != "" {
		out["continues_run_id"] = run.ContinuesRunID
	}
	if len(run.Metrics.Files) > 0 {
		out["files"] = run.Metrics.Files
	}
	if run.Metrics.Plan != nil {
		out["plan"] = run.Metrics.Plan
	}
}

// Waited says what a run that waits on an approval, or waited, came to, ""
// for any other run (#2438).
func Waited(run *script.Run) string { return runwait.AnsweredText(run.Status, run.Metrics.Files) }
