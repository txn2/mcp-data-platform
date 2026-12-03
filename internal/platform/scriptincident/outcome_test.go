package scriptincident

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type recordedRuns struct {
	run     *script.Run
	err     error
	streaks map[string]runstate.FailureStreak
}

func (r recordedRuns) GetRun(context.Context, string) (*script.Run, error) { return r.run, r.err }

func (r recordedRuns) FailureStreaks(context.Context, []string) (map[string]runstate.FailureStreak, error) {
	return r.streaks, r.err
}

func TestRecordedResult(t *testing.T) {
	run := &script.Run{ID: "r1"}
	ok := script.RunResult{Status: script.RunStatusSucceeded, State: &script.StateWrite{}}
	conflict := &script.Run{Status: script.RunStatusFailed, Error: "moved", Cause: runstate.CauseStateConflict}

	got := RecordedResult(context.Background(), recordedRuns{run: conflict}, run, ok)
	assert.Equal(t, script.RunStatusFailed, got.Status, "the run row says it failed")
	assert.Equal(t, runstate.CauseStateConflict, got.Cause)

	assert.Equal(t, ok, RecordedResult(context.Background(), recordedRuns{err: errors.New("down")}, run, ok))
	noState := script.RunResult{Status: script.RunStatusSucceeded}
	assert.Equal(t, noState, RecordedResult(context.Background(), recordedRuns{run: conflict}, run, noState), "no state saved, nothing to read")
}

func TestRepeats(t *testing.T) {
	assert.Equal(t, 3, Repeats(context.Background(), recordedRuns{streaks: map[string]runstate.FailureStreak{"s1": {SameError: 3}}}, "s1"))
	assert.Equal(t, 0, Repeats(context.Background(), recordedRuns{err: errors.New("down")}, "s1"))
	assert.Equal(t, 0, Repeats(context.Background(), struct{}{}, "s1"), "a store that cannot say")
}
