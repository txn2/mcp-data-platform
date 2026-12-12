package apigateway

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// TestAddConnection_RootBasePath proves an inline spec saved with
// base_path "/" lists and resolves its operations at their own paths, not
// "//orders", and that "/" still wins over the spec's servers[] prefix.
func TestAddConnection_RootBasePath(t *testing.T) {
	t.Parallel()
	spec := `
openapi: 3.0.3
info: {title: x, version: "1.0"}
servers:
  - url: https://api.example.com/declared
paths:
  /orders:
    get:
      operationId: listOrders
      responses:
        "200": {description: ok}
`
	ctx := context.Background()
	tk := New("test")
	store := catalog.NewMemoryStore()
	tk.SetCatalogStore(store)
	if err := store.CreateCatalog(ctx, catalog.Catalog{ID: "c1", Name: "c1", DisplayName: "C1"}); err != nil {
		t.Fatalf("CreateCatalog: %v", err)
	}
	if err := store.UpsertSpec(ctx, "c1", catalog.SpecEntry{
		SpecName: "default", Content: spec, SourceKind: catalog.SourceInline, BasePath: "/",
	}); err != nil {
		t.Fatalf("UpsertSpec: %v", err)
	}
	if err := tk.AddConnection("c", map[string]any{"base_url": "https://api.example.com", "catalog_id": "c1"}); err != nil {
		t.Fatalf("AddConnection: %v", err)
	}
	tk.mu.RLock()
	c := tk.connections["c"]
	tk.mu.RUnlock()
	if c == nil || len(c.operations) != 1 {
		t.Fatalf("expected 1 op, got %v", c)
	}
	if got := c.operations[0].Path; got != "/orders" {
		t.Errorf("op path = %q, want /orders", got)
	}
}
