package apigateway

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const ordersSpec = `openapi: 3.0.0
info: {title: Orders, version: "1"}
servers: [{url: /v2}]
paths:
  /orders:
    get: {operationId: listOrders, summary: List orders, description: "The newest first.", tags: [orders], responses: {"200": {description: ok}}}
    post: {operationId: createOrder, deprecated: true, responses: {"201": {description: ok}}}
  /health:
    get: {responses: {"200": {description: ok}}}
`

func ordersKit(t *testing.T) *Toolkit {
	t.Helper()
	store := catalog.NewMemoryStore()
	require.NoError(t, store.CreateCatalog(t.Context(), catalog.Catalog{ID: "shop", Name: "shop"}))
	require.NoError(t, store.UpsertSpec(t.Context(), "shop", catalog.SpecEntry{SpecName: "orders", SourceKind: catalog.SourceInline, Content: ordersSpec}))
	tk := New("api")
	tk.SetCatalogStore(store)
	require.NoError(t, tk.AddConnection("shop", map[string]any{"base_url": "https://shop.example.com", "auth_mode": "none", "catalog_id": "shop"}))
	return tk
}

func TestBrowse_SaysWhatTheDocumentsSay(t *testing.T) {
	tk := ordersKit(t)
	all, err := tk.Browse(context.Background(), "shop")
	require.NoError(t, err)
	assert.False(t, all.More)
	assert.Equal(t, 3, all.OperationCount)
	by := map[string]BrowsedOperation{}
	for _, op := range all.Operations {
		by[op.Method+" "+op.Path] = op
	}
	assert.Equal(t, "The newest first.", by["GET /v2/orders"].Description)
	assert.False(t, by["GET /v2/orders"].Deprecated)
	assert.True(t, by["POST /v2/orders"].Deprecated)
	assert.Contains(t, by, "GET /v2/health")

	tk.SetRoutePolicy(denyPolicy{method: "POST", path: "/v2/orders"})
	some, err := tk.Browse(context.Background(), "shop")
	require.NoError(t, err)
	assert.Len(t, some.Operations, 2)
	assert.True(t, some.More, "it says that there are others, never how many")
	_, err = tk.Browse(context.Background(), "gone")
	assert.ErrorIs(t, err, ErrConnectionNotFound)
}

func TestBrowseSource_IsRefusedByTheSameRules(t *testing.T) {
	tk := ordersKit(t)
	got, err := tk.BrowseSource(context.Background(), "shop", "listOrders", "")
	require.NoError(t, err)
	assert.Equal(t, []string{"GET", "/v2/orders", "List orders", "orders"}, []string{got.Method, got.Path, got.Summary, got.Spec})
	require.NotNil(t, got.Document)
	assert.Equal(t, "listOrders", got.Document.OperationID)

	tk.SetRoutePolicy(denyPolicy{method: "GET", path: "/v2/orders"})
	_, err = tk.BrowseSource(context.Background(), "shop", "listOrders", "")
	require.ErrorIs(t, err, ErrOperationNotFound, "one the persona does not allow is not there")
	_, err = tk.BrowseSource(context.Background(), "gone", "listOrders", "")
	assert.ErrorIs(t, err, ErrConnectionNotFound)
}

func TestSpecSources(t *testing.T) {
	got, err := SpecSources(ordersSpec, "orders", "")
	require.NoError(t, err)
	paths := map[string]string{}
	for _, op := range got {
		paths[op.Method+" "+op.Path] = op.OperationID
		assert.NotNil(t, op.Document)
	}
	assert.Equal(t, "createOrder", paths["POST /v2/orders"])
	assert.NotEmpty(t, paths["GET /v2/health"], "an operation without an id has the one that a call names it by")
	got, err = SpecSources(ordersSpec, "orders", "/store")
	require.NoError(t, err)
	for _, op := range got {
		assert.Contains(t, op.Path, "/store/", "an administrator's prefix goes before the document's")
	}
	_, err = SpecSources("not a description", "orders", "")
	assert.Error(t, err)
}
