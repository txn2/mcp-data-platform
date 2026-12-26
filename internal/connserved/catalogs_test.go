package connserved

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/registry"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

type serving struct{ registry.Toolkit }

func (serving) CatalogOf(_ context.Context, connection string) string {
	if connection == "platform-admin" {
		return apicatalog.AdminCatalogID
	}
	return ""
}

func TestByCatalog(t *testing.T) {
	conns := []Connection{
		{Kind: "api", Name: "web-store", Config: map[string]any{"catalog_id": "shop-3"}},
		{Kind: "graphql", Name: "crm", Config: map[string]any{"catalog_id": "shop-3"}},
		{Kind: "api", Name: "till", Config: map[string]any{}},
		{Kind: "trino", Name: "warehouse", Config: map[string]any{"catalog_id": "shop-3"}},
		{Kind: "api", Name: "platform-admin", CreatedBy: BySystem},
	}
	got := ByCatalog(context.Background(), conns, []registry.Toolkit{serving{}}, func(_, name string) bool { return name == "web-store" })
	assert.Equal(t, map[string][]apicatalog.UsingConnection{
		"shop-3":                  {{Kind: "api", Name: "web-store", File: true}, {Kind: "graphql", Name: "crm"}},
		apicatalog.AdminCatalogID: {{Kind: "api", Name: "platform-admin", File: true}},
	}, got)
}
