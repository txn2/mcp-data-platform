package applicationwire

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/appwire"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// ReadAhead reads the scripts of every application as its diagram opens, so that
// its first request does not have to (#3633). An application that cannot be
// drawn is left to its own request.
func ReadAhead(ctx context.Context, p *platform.Platform) error {
	svc := appwire.Service(appwire.Deps{DB: p.DB(), Toolkits: p.ToolkitRegistry()})
	all, err := svc.Store.List(ctx)
	if err != nil {
		return fmt.Errorf("the diagrams of applications: %w", err)
	}
	for i := range all {
		if ctx.Err() != nil {
			return fmt.Errorf("the diagrams of applications: %w", ctx.Err())
		}
		_, _ = svc.Diagram(ctx, application.Actor{}, appsvc.DiagramRequest{App: all[i].ID})
	}
	return nil
}
