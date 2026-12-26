// Package enrichwire assembles the enrichment rules of MCP server connections
// from the platform's parts: the rule store, the sources a rule looks things
// up in, and the engine the gateway toolkit asks after each call.
package enrichwire

import (
	"context"
	"log/slog"

	trinoclient "github.com/txn2/mcp-trino/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sources"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// Engine builds the gateway enrichment engine when a rule
// store is available, registers the built-in source adapters (Trino, the
// platform catalog) bound to the platform, and attaches the
// engine to the live gateway toolkit so forwarded calls pick it up.
func Engine(p *platform.Platform) *enrichment.Engine {
	store := p.EnrichmentStore()
	if store == nil {
		return nil
	}
	sourceReg := enrichment.NewSourceRegistry()
	registerEnrichmentSources(p, sourceReg)

	engine := enrichment.NewEngine(store, sourceReg)
	engine.SetCaller(sources.Caller)
	if err := enrichment.TurnOffRefused(context.Background(), store, sourceReg); err != nil {
		slog.Warn("the enrichment rules could not be checked; each is checked again when it runs", "error", logsan.SanitizeForLog(err.Error()))
	}
	for _, tk := range p.ToolkitRegistry().All() {
		gw, ok := tk.(*gatewaykit.Toolkit)
		if !ok {
			continue
		}
		gw.SetEnrichmentEngine(engine)
	}
	return engine
}

// registerEnrichmentSources binds source adapters to the platform's
// active toolkits. A toolkit that isn't running results in no
// registration for that source — rules referencing it will surface a
// "source not registered" warning at evaluation time.
func registerEnrichmentSources(p *platform.Platform, reg *enrichment.SourceRegistry) {
	if exec := buildTrinoQueryFunc(p); exec != nil {
		reg.Register(sources.NewTrinoSource(exec))
	}
	if store := catalogstore.StoreFor(p.DB()); store != nil {
		reg.Register(sources.NewCatalogSource(store))
	}
}

// buildTrinoQueryFunc returns a TrinoQueryFunc bound to the live trino
// toolkit's manager, or nil if no trino toolkit is registered.
func buildTrinoQueryFunc(p *platform.Platform) sources.TrinoQueryFunc {
	for _, tk := range p.ToolkitRegistry().All() {
		trinoTk, ok := tk.(*trinokit.Toolkit)
		if !ok || trinoTk.Manager() == nil {
			continue
		}
		return func(ctx context.Context, connection, sql string) ([]map[string]any, error) {
			res, err := trinoTk.Query(ctx, connection, sql, trinoclient.DefaultQueryOptions())
			if err != nil {
				return nil, err
			}
			return res.Rows, nil
		}
	}
	return nil
}
