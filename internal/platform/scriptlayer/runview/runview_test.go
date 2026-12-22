package runview

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestState: a run answers with its state's size, and the objects when asked.
func TestState(t *testing.T) {
	run := func() map[string]any {
		return map[string]any{"run_id": "r", "state_read": map[string]any{"a": 1}, "state_revision": 4}
	}
	assert.Equal(t, map[string]any{"run_id": "r", "state_read_bytes": 7, "state_revision": 4}, State(run(), ""))
	assert.Equal(t, State(run(), ""), State(run(), "summary"))
	assert.Equal(t, run(), State(run(), StateFull))
}

// TestLiveness: a run whose worker stopped reporting says so and when.
func TestLiveness(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	old, ahead, past := now.Add(-time.Hour), now.Add(time.Minute), now.Add(-time.Minute)
	run := &script.Run{Status: script.RunStatusRunning, LockedBy: "worker-a", HeartbeatAt: &now, LockedUntil: &ahead}
	assert.Empty(t, Liveness(run, now))
	run.HeartbeatAt = &old
	assert.Contains(t, Liveness(run, now), "stopped reporting at 2026-12-06T11:00:00Z")
	run.LockedUntil = &past
	assert.Contains(t, Liveness(run, now), "its lease ended at 2026-12-06T11:59:00Z")
	assert.Equal(t, "an unknown time", timeText(nil))
	assert.Contains(t, FailureMessages[runstate.CauseStateConflict], "Run it again")
}

// TestResult_Failed: a failed run says why, what that means, and who looked at
// it with what they found (#3170).
func TestResult_Failed(t *testing.T) {
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.FixedZone("x", 3600))
	sc := &script.Script{Name: "refresh", OwnerEmail: "jane@example.com"}
	out := Result(sc, &script.Run{
		ID: "r1", Status: script.RunStatusFailed, Error: "boom", StartedAt: &at, FinishedAt: &at,
		StateWritten: map[string]any{"a": 1}, StateRevisionWritten: 5, StateCheckpoint: true, Result: []byte(`1`),
		EventID: "e1", EventSource: "orders", Progress: &script.RunProgress{}, Attempts: []runstate.Attempt{{}},
		Looked: &runstate.Looked{At: at, By: "lee@example.com", Note: "Split it."},
	})
	assert.Equal(t, "refresh", out["name"])
	assert.Equal(t, runstate.CauseScript, out["cause"])
	assert.Equal(t, FailureMessages[runstate.CauseScript], out["message"])
	assert.Equal(t, map[string]any{}, out["state_read"], "never null")
	assert.Equal(t, true, out["state_checkpoint"])
	assert.Equal(t, []script.RunOutput{}, out["outputs"], "never null")
	assert.Equal(t, at.UTC(), out["finished_at"])
	assert.Equal(t, "e1", out["event_id"])
	assert.Equal(t, "lee@example.com", out["looked_by"])
	assert.Equal(t, "Split it.", out["looked_note"])
	assert.Contains(t, out, "attempts")
	assert.Contains(t, out, "progress")
	assert.NotContains(t, out, "locked_by", "nobody holds it")
}

// TestResult_OtherEndings is what the rest of the statuses say.
func TestResult_OtherEndings(t *testing.T) {
	sc := &script.Script{Name: "refresh"}
	now := time.Now()
	old, ahead := now.Add(-time.Hour), now.Add(time.Minute)
	running := Result(sc, &script.Run{
		Status: script.RunStatusRunning, LockedBy: "worker-a", HeartbeatAt: &old, LockedUntil: &ahead,
		CancelRequestedAt: &now, CancelRequestedBy: "lee@example.com",
	})
	assert.Equal(t, runstate.LivenessUnresponsive, running["liveness"])
	assert.Contains(t, running["message"], "worker-a")
	assert.Equal(t, "lee@example.com", running["cancel_requested_by"])
	assert.NotContains(t, running, "looked_at")

	canceled := Result(sc, &script.Run{Status: script.RunStatusCanceled, Error: "by lee"})
	assert.Equal(t, "by lee", canceled["error"])
	assert.Contains(t, canceled["message"], "canceled")

	skipped := Summary(sc, &script.Run{Status: script.RunStatusSkippedOverlap, Error: "run r0 is open"})
	assert.Equal(t, "run r0 is open", skipped["reason"])
}

// TestResult_ARunThatWaits says what it waits on, by the request, the file
// version it needs and the version it was started for, and the run that goes on
// names the one it continues (#2439).
func TestResult_ARunThatWaits(t *testing.T) {
	sc := &script.Script{Name: "sync-locations"}
	files := []runwait.File{{Reference: "mcp:resource:r1", Name: "locations.csv", Version: 7}}
	data := map[string]any{"reference": "mcp:resource:r1", "version": 7}
	waiting := Result(sc, &script.Run{
		Status: runwait.StatusWaiting, Trigger: runstate.TriggerData, RequestID: "apr_1", Data: data, Metrics: script.RunMetrics{Files: files},
	})
	assert.Equal(t, "apr_1", waiting["request_id"])
	assert.Equal(t, files, waiting["files"])
	assert.Equal(t, data, waiting["data"])
	assert.Equal(t, "The run needs version 7 of locations.csv approved, and is waiting for it. It wrote nothing.", waiting["message"])
	assert.NotContains(t, waiting, "error")

	on := Summary(sc, &script.Run{Status: script.RunStatusSucceeded, ContinuesRunID: "sr_1", Metrics: script.RunMetrics{Plan: &runwait.Counts{Sent: 5}}})
	assert.Equal(t, "sr_1", on["continues_run_id"])
	assert.Equal(t, &runwait.Counts{Sent: 5}, on["plan"])
	assert.NotContains(t, on, "request_id")
	assert.NotContains(t, on, "files")
	assert.NotContains(t, on, "data")
}

// An event run names the event it was for by the event's own id and the
// environment it ran in; one in the last environment names none (#3255).
func TestSummary_AnEventRunNamesItsEnvironment(t *testing.T) {
	sc := &script.Script{Name: "orders-sync"}
	dev := Summary(sc, &script.Run{Status: script.RunStatusSucceeded, Version: 9, EventSource: "orders", EventID: "evt_1", Environment: "dev"})
	assert.Equal(t, "dev", dev["environment"])
	assert.Equal(t, "evt_1", dev["event_id"])
	assert.Equal(t, 9, dev["version"])
	last := Summary(sc, &script.Run{Status: script.RunStatusSucceeded, Version: 8, EventSource: "orders", EventID: "evt_1"})
	assert.NotContains(t, last, "environment")
}
