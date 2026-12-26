package runcontrol

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// StateReader reads what a script saved between runs.
type StateReader interface {
	GetState(ctx context.Context, scriptID string) (*script.State, error)
}

// LiveState is the state a draft of sc reads, or nil where this deployment
// keeps none, sc is not saved yet, or it cannot be read. Nil reads as {} inside
// the run, which is what a script that never saved any reads on the platform.
func LiveState(ctx context.Context, states StateReader, sc *script.Script) map[string]any {
	if states == nil || sc.ID == "" {
		return nil
	}
	st, err := states.GetState(ctx, sc.ID)
	if err != nil {
		slog.WarnContext(ctx, "failed to read script state for a draft; the draft reads {}",
			"script_id", sc.ID, "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return st.Value
}
