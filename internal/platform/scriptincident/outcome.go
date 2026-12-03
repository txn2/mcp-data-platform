package scriptincident

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// RunReader reads a run back as it was recorded.
type RunReader interface {
	GetRun(ctx context.Context, id string) (*script.Run, error)
}

// RecordedResult is the result the run was recorded with, which is what an
// incident follows. A run that saved state can be recorded as failed although
// it finished successfully, when another run moved the state first
// (runstate.CauseStateConflict); the run row says so.
func RecordedResult(ctx context.Context, runs RunReader, run *script.Run, res script.RunResult) script.RunResult {
	if res.Status != script.RunStatusSucceeded || res.State == nil {
		return res
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), WriteTimeout)
	defer cancel()
	recorded, err := runs.GetRun(readCtx, run.ID)
	if err != nil || recorded.Status == res.Status {
		return res
	}
	res.Status, res.Error, res.Cause = recorded.Status, recorded.Error, recorded.Cause
	return res
}

// Repeats is how many runs of the script have failed in a row ending on the
// same error, the one just recorded included, or zero where the run store
// cannot say. The store that keeps runs in PostgreSQL can; a store assembled
// for a test need not, and its alerts read as a first failure.
func Repeats(ctx context.Context, runs any, scriptID string) int {
	reader, ok := runs.(runstate.FailureStreakReader)
	if !ok {
		return 0
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), WriteTimeout)
	defer cancel()
	streaks, err := reader.FailureStreaks(readCtx, []string{scriptID})
	if err != nil {
		slog.WarnContext(ctx, "scripts: reading a failing script's recent runs failed; the alert reads as a first failure",
			"script_id", scriptID, "error", logsan.SanitizeForLog(err.Error()))
		return 0
	}
	return streaks[scriptID].SameError
}
