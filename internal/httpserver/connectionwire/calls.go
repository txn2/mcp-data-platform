package connectionwire

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/conncallsapi"
	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/httpserver/savegatewire"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

// mountCalls adds what the calls of the last days say (#3462 to #3464).
func mountCalls(mux *http.ServeMux, p *platform.Platform, auth func(http.Handler) http.Handler) {
	if p.DB() == nil {
		return
	}
	cfg := conncallsapi.Config{
		DB: p.DB(), Marks: &apireadop.Store{DB: p.DB()},
		Template: Template(p),
		Described: func(ctx context.Context, connection string) bool {
			kit := servingAPI(ctx, p, connection)
			return kit != nil && kit.CatalogOf(ctx, connection) != ""
		},
	}
	if handlers := savegatewire.Handlers(p); handlers != nil {
		cfg.CallName = handlers.CallName
	}
	if shapes, ok := savegatewire.CallTester(p).(conncallsapi.Shapes); ok {
		cfg.Shapes = shapes
	}
	conncallsapi.Register(mux, auth, cfg)
}

// Template reads which path of an API's description a request fits, "" for none.
func Template(p *platform.Platform) func(ctx context.Context, connection, method, path string) string {
	return func(ctx context.Context, connection, method, path string) string {
		if kit := servingAPI(ctx, p, connection); kit != nil {
			return kit.OperationTemplate(ctx, connection, method, path)
		}
		return ""
	}
}

// servingAPI is the toolkit that serves an API connection, nil for none.
func servingAPI(ctx context.Context, p *platform.Platform, connection string) *apigateway.Toolkit {
	for _, tk := range p.ToolkitRegistry().GetByKind(apigateway.Kind) {
		if kit, ok := tk.(*apigateway.Toolkit); ok && kit.ServesConnection(ctx, connection) {
			return kit
		}
	}
	return nil
}
