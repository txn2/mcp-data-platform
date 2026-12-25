// Package apicatalogwire assembles the administrators' pages of API catalogs
// (#3457, #3458) from the platform.
package apicatalogwire

import (
	"context"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/apicatalogapi"
	"github.com/txn2/mcp-data-platform/internal/admin/catalogapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/connserved/connread"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalogindex"
)

// configModeFile is the config store mode in which the admin API is read only,
// as pkg/admin reads it.
const configModeFile = "file"

// Mount mounts the pages behind auth, the admin API's authentication; author
// resolves who asks, and steps keeps how to take a replacement back.
func Mount(mux *http.ServeMux, p *platform.Platform, auth func(*platform.Platform) func(http.Handler) http.Handler,
	author func(*http.Request) string, steps *undo.Steps,
) {
	if p == nil || !p.Config().Admin.IsEnabled() || p.DB() == nil || p.APIGatewayCatalogStore() == nil {
		return
	}
	jobs := p.APIGatewayEmbedJobsStore()
	writer := catalogapi.Config{
		Catalogs: p.APIGatewayCatalogStore(), Toolkits: p.ToolkitRegistry(), Reload: p, EmbedJobs: jobs,
	}
	apicatalogapi.Register(mux, auth(p), apicatalogapi.Config{
		Service: &apicatalogs.Service{
			DB: p.DB(), ByMeaning: jobs != nil, Steps: steps, Fetch: apicatalog.FetchFromURL,
			Connections: func(ctx context.Context) (map[string][]apicatalog.UsingConnection, error) { return users(ctx, p) },
			Prepare:     catalogapi.PrepareSpec, Write: writer.WriteSpec,
			Saved: func(ctx context.Context, catalog string, specs ...string) {
				for _, spec := range specs {
					catalogindex.EnqueueBestEffort(ctx, jobs, catalog, spec)
				}
				writer.ReloadCatalog(catalog)
			},
		},
		Author: author, Trail: adminchange.Trail{Audit: p.Audit().Logger(), Steps: steps, DB: p.DB()},
		Mutable: p.ConfigStore() != nil && p.ConfigStore().Mode() != configModeFile,
	})
}

// users is which connections use each catalog, with what each runs on: the
// file's settings for one the configuration file declares.
func users(ctx context.Context, p *platform.Platform) (map[string][]apicatalog.UsingConnection, error) {
	var stored []platform.ConnectionInstance
	if store := p.ConnectionStore(); store != nil {
		var err error
		if stored, err = connread.NewStore(store, p.Config().ServedConfig).List(ctx); err != nil {
			return nil, fmt.Errorf("reading the connections: %w", err)
		}
	}
	toolkits := p.ToolkitRegistry().All()
	conns := connserved.Merge(connserved.Serving(toolkits, p.Config().Toolkits), stored)
	return connserved.ByCatalog(ctx, conns, toolkits, p.Config().DeclaresConnection), nil
}
