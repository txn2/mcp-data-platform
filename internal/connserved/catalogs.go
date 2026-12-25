package connserved

import (
	"context"

	"github.com/txn2/mcp-data-platform/pkg/registry"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// ByCatalog is which of conns use each API catalog. A connection the platform
// makes itself has its settings nowhere but in the toolkit that serves it, so
// that is asked too. declared says whether the configuration file has one.
func ByCatalog(ctx context.Context, conns []Connection, toolkits []registry.Toolkit, declared func(kind, name string) bool) map[string][]apicatalog.UsingConnection {
	out := map[string][]apicatalog.UsingConnection{}
	for _, c := range conns {
		if c.Kind != kindAPI && c.Kind != "graphql" {
			continue
		}
		file := declared(c.Kind, c.Name)
		id, _ := c.Config["catalog_id"].(string)
		if id == "" && c.Kind == kindAPI && c.CreatedBy == BySystem {
			id, file = servedCatalog(ctx, toolkits, c.Name), true
		}
		if id != "" {
			out[id] = append(out[id], apicatalog.UsingConnection{Kind: c.Kind, Name: c.Name, File: file})
		}
	}
	return out
}

func servedCatalog(ctx context.Context, toolkits []registry.Toolkit, name string) string {
	for _, tk := range toolkits {
		if c, ok := tk.(interface {
			CatalogOf(ctx context.Context, connection string) string
		}); ok {
			if id := c.CatalogOf(ctx, name); id != "" {
				return id
			}
		}
	}
	return ""
}
