package apiwire_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apiwire"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

const smallSpec = `openapi: 3.0.0
info: {title: Shop, version: "1"}
paths:
  /orders:
    get: {operationId: list_orders, responses: {"200": {description: ok}}}
    delete: {operationId: drop_orders, responses: {"204": {description: gone}}}
`

// deny lets nobody through to the paths that delete.
type deny struct{}

func (deny) Allow(_ context.Context, _, method, _, _ string) (allowed bool, reason string) {
	return method != http.MethodDelete, ""
}

// The administrators' pages read all of what a connection describes, also what
// no persona may use (#3463, #3465).
func TestAdministratorsReadEveryOperation(t *testing.T) {
	store := apicatalog.NewMemoryStore()
	require.NoError(t, store.CreateCatalog(t.Context(), apicatalog.Catalog{ID: "shop", Name: "shop"}))
	require.NoError(t, store.UpsertSpec(t.Context(), "shop", apicatalog.SpecEntry{SpecName: "shop", SourceKind: apicatalog.SourceInline, Content: smallSpec}))
	deps := fixture(t)
	for _, tk := range deps.Toolkits.All() {
		if api, ok := tk.(*apigatewaykit.Toolkit); ok {
			api.SetCatalogStore(store)
			require.NoError(t, api.AddConnection("shop", map[string]any{"base_url": "https://shop.example.com", "auth_mode": "none", "catalog_id": "shop"}))
			api.SetRoutePolicy(deny{})
		}
	}
	graph := graphqlkit.NewMulti(graphqlkit.MultiConfig{})
	for _, name := range []string{"crm", "silent"} {
		require.NoError(t, graph.AddConnection(name, map[string]any{"endpoint_url": "http://127.0.0.1:1/graphql", "auth_mode": "none"}))
	}
	require.NoError(t, graph.SetSchema(t.Context(), "crm", []byte("type Query { orders: [Order] } type Order { id: ID }")))
	require.NoError(t, deps.Toolkits.Register(graph))
	deps.Pages = &apibrowse.API{Catalogs: &apibrowse.Catalogs{Store: store}}
	deps.AdminWrap = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Admin") == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	mux := mountAs(t, deps, &portal.User{UserID: "u1", Email: "admin@example.com", Roles: []string{adminRole}})
	get := func(path, admin string) (int, apibrowse.OperationList) {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
		r.Header.Set("X-Admin", admin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out apibrowse.OperationList
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	const at = "/api/v1/admin/connections/"
	code, _ := get(at+"api/shop/operations/list", "")
	assert.Equal(t, http.StatusForbidden, code)
	_, whole := get(at+"api/shop/operations/list", "yes")
	assert.Equal(t, 2, whole.Total)
	require.NotNil(t, whole.Connection)
	assert.Equal(t, "https://shop.example.com", whole.Connection.URL)
	_, mine := get("/api/v1/apis/shop/operation-list", "")
	assert.Equal(t, 1, mine.Total, "the pages for everybody follow the rules")
	assert.True(t, mine.More)

	_, graphOps := get(at+"graphql/crm/operations/list", "yes")
	require.Len(t, graphOps.Items, 1)
	assert.Equal(t, "query:orders", graphOps.Items[0].ID)
	code, none := get(at+"graphql/silent/operations/list", "yes")
	assert.Equal(t, http.StatusOK, code, "a service whose schema is not known has no operations")
	assert.Zero(t, none.Total)
	_, mine = get("/api/v1/apis/crm/operation-list", "")
	assert.Equal(t, 1, mine.Total)
	code, bare := get(at+"api/billing/operations/list", "yes")
	assert.Equal(t, http.StatusOK, code)
	assert.Zero(t, bare.Total, "an API that nobody described")
	for _, path := range []string{"api/gone", "graphql/shop", "trino/warehouse"} {
		code, _ = get(at+path+"/operations/list", "yes")
		assert.Equal(t, http.StatusNotFound, code, path)
	}
}

func TestPagesOfAServerWithoutADatabase(t *testing.T) {
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	pages := apiwire.Pages(p)
	assert.Same(t, p.MCPServer(), pages.Runner.Server, "a call from the portal goes through the platform's own server")
	assert.Nil(t, pages.Catalogs, "a catalog is kept in the database")
}
