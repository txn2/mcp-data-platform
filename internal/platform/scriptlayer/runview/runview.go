// Package runview holds what a run a tool reports says about itself: why it
// failed, whether its worker is still there, and the state it read and saved.
package runview

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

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

// timeText renders a time a message names, or "an unknown time".
func timeText(t *time.Time) string {
	if t == nil {
		return "an unknown time"
	}
	return t.UTC().Format(time.RFC3339)
}
