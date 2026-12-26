package personaaccesswire

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

func deployment(t *testing.T) *platform.Platform {
	t.Helper()
	specs := catalog.NewMemoryStore()
	require.NoError(t, specs.CreateCatalog(t.Context(), catalog.Catalog{ID: "shop", Name: "shop"}))
	require.NoError(t, specs.UpsertSpec(t.Context(), "shop", catalog.SpecEntry{SpecName: "shop", SourceKind: catalog.SourceInline, Content: `openapi: 3.0.0
info: {title: Shop, version: "1"}
paths:
  /orders: {post: {operationId: create_order, responses: {"201": {description: ok}}}}
`}))
	api := apigatewaykit.New("api")
	api.SetCatalogStore(specs)
	require.NoError(t, api.AddConnection("shop", map[string]any{"base_url": "https://shop.example.com", "auth_mode": "none", "catalog_id": "shop"}))
	graph := graphqlkit.NewMulti(graphqlkit.MultiConfig{})
	require.NoError(t, graph.AddConnection("crm", map[string]any{"endpoint_url": "http://127.0.0.1:1/graphql", "auth_mode": "none"}))
	require.NoError(t, graph.SetSchema(t.Context(), "crm", []byte("type Query { orders: [Order] } type Order { id: ID }")))
	reg, personas := registry.NewRegistry(), persona.NewRegistry()
	for _, tk := range []registry.Toolkit{api, graph, scratchToolkit{}} {
		require.NoError(t, reg.Register(tk))
	}
	require.NoError(t, personas.Register(&persona.Persona{
		Name: "analyst", Roles: []string{"dp_analyst"}, Tools: persona.ToolRules{Allow: []string{"trino_query"}}, Connections: persona.ConnectionRules{Allow: []string{"shop"}},
	}))
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	}), platform.WithToolkitRegistry(reg), platform.WithPersonaRegistry(personas))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func TestWhatADeploymentServes(t *testing.T) {
	p := deployment(t)
	served := Served(p)(t.Context())
	assert.Contains(t, served.Tools, personaaccess.Tool{Name: "trino_query", Kind: kindTrino})
	names := map[string]string{}
	for _, c := range served.Connections {
		names[c.Name] = c.Kind
	}
	assert.Equal(t, "api", names["shop"])
	assert.Equal(t, "graphql", names["crm"])
	assert.Empty(t, served.Operations, "an answer about many people does not read them")

	callable := Callable(p)(t.Context())
	assert.Equal(t, served.Connections, callable.Connections)
	assert.Contains(t, callable.Operations, personaaccess.Operation{Connection: "shop", Method: "POST", Path: "/orders"})
	var graph []personaaccess.Operation
	for _, op := range callable.Operations {
		if op.Connection == "crm" {
			graph = append(graph, op)
		}
	}
	require.Len(t, graph, 1)
	assert.Equal(t, []string{"graphql", "QUERY"}, []string{graph[0].Kind, graph[0].Method})
}

func TestTheAccessOfAPersonaIsForAdministrators(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, deployment(t), func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-API-Key") != "k" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	ask := func(body, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/admin/personas/effective-access", strings.NewReader(body))
		r.Header.Set("X-API-Key", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const draft = `{"name":"analyst","display_name":"Analyst","roles":["dp_analyst"],"allow_tools":["trino_query"],"allow_connections":["shop"]}`
	assert.Equal(t, http.StatusForbidden, ask(draft, "").Code)
	w := ask(draft, "k")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "trino_query")
	assert.Equal(t, http.StatusBadRequest, ask(`{"name":`, "k").Code)
}
