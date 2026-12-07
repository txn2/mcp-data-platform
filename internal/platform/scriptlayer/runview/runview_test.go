package runview

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/runstate"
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
