package scripthttp

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
)

// nameLastEnvironment names the application's last environment on the runs
// that executed in it, which a run keeps as no environment (#3255), so one
// event's runs read as one in each environment. A script no application
// holds, and environments that cannot be read, leave the runs as they are.
func (h *Handler) nameLastEnvironment(ctx context.Context, scriptID string, runs []portalRun) {
	if h.deps.Environments == nil || !slices.ContainsFunc(runs, func(p portalRun) bool { return p.Environment == "" }) {
		return
	}
	envs, err := h.deps.Environments.EnvironmentsOf(ctx, scriptID)
	if err != nil {
		return
	}
	i := slices.IndexFunc(envs, func(e appenv.Script) bool { return e.Last })
	if i < 0 {
		return
	}
	for j := range runs {
		if runs[j].Environment == "" {
			runs[j].Environment = envs[i].Environment
		}
	}
}
