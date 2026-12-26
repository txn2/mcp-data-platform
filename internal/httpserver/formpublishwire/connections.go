package formpublishwire

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// connections names the connections the deployment has: the stored ones, and
// those this process serves that nobody deleted on another. It is nil when the
// stored ones cannot be read, so that none is taken for deleted then.
func connections(toolkits func() []registry.Toolkit, stored connview.StoreLister) func(ctx context.Context) map[string]bool {
	return func(ctx context.Context) map[string]bool {
		var deps connview.Deps
		if stored != nil {
			rows, err := stored.ListStoredConnections(ctx)
			if err != nil {
				slog.WarnContext(ctx, "approvals: reading the connections failed", "error", logsan.SanitizeForLog(err.Error()))
				return nil
			}
			deps.Stored = answered{stored: stored, rows: rows}
		}
		names, all := map[string]bool{}, toolkits()
		for _, tk := range all {
			if !connserved.Kinds[tk.Kind()] { // the platform's own tools, which have no connection to delete
				names[tk.Name()], names[tk.Connection()] = true, true
			}
		}
		for _, c := range connview.Build(ctx, all, deps).Connections {
			names[c.Name], names[c.Connection] = true, true
		}
		return names
	}
}

// answered is what the store of connections answered.
type answered struct {
	stored connview.StoreLister
	rows   []connview.Stored
}

// ListStoredConnections implements connview.StoreLister.
func (a answered) ListStoredConnections(context.Context) ([]connview.Stored, error) {
	return a.rows, nil
}

// ServedWithoutRow implements connview.RowlessServer.
func (a answered) ServedWithoutRow(kind, name string) bool {
	rowless, ok := a.stored.(connview.RowlessServer)
	return !ok || rowless.ServedWithoutRow(kind, name)
}
