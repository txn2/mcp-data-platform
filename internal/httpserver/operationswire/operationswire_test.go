package operationswire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/apinumbers"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

const shopSpec = `openapi: 3.0.0
info: {title: Shop, version: "3"}
paths:
  /orders:
    get: {operationId: list_orders, responses: {"200": {description: ok}}}
  /orders/{id}:
    parameters: [{name: id, in: path, required: true, schema: {type: string}}]
    delete: {operationId: delete_order, responses: {"204": {description: gone}}}
`

// aPlatform is one without a database, with an API and a GraphQL connection.
func aPlatform(t *testing.T, change func(*platform.Config)) *platform.Platform {
	t.Helper()
	cfg := &platform.Config{
		Server:   platform.ServerConfig{Name: "acme-data", Description: "The data of ACME.", AgentInstructions: "Search first."},
		Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	}
	if change != nil {
		change(cfg)
	}
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", DisplayName: "Data Analyst", Tools: persona.ToolRules{Allow: []string{"api_*"}}, Connections: persona.ConnectionRules{Allow: []string{"*"}}}))
	p, err := platform.New(platform.WithConfig(cfg), platform.WithPersonaRegistry(reg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })

	ctx, store := context.Background(), catalog.NewMemoryStore()
	require.NoError(t, store.CreateCatalog(ctx, catalog.Catalog{ID: "shop", Name: "shop", Version: "3"}))
	require.NoError(t, store.UpsertSpec(ctx, "shop", catalog.SpecEntry{SpecName: "shop", SourceKind: catalog.SourceInline, Content: shopSpec}))
	rest := apigateway.New("api")
	rest.SetCatalogStore(store)
	require.NoError(t, rest.AddConnection("shop", map[string]any{"base_url": "https://shop.example.com", "auth_mode": "none", "catalog_id": "shop", "description": "The orders"}))
	graph := graphql.NewMulti(graphql.MultiConfig{})
	require.NoError(t, graph.AddConnection("crm", map[string]any{"endpoint_url": "https://crm.example.com/graphql", "auth_mode": "none"}))
	require.NoError(t, graph.SetSchema(ctx, "crm", []byte(`type Query { customers: [String] } type Mutation { addNote(text: String): String }`)))
	require.NoError(t, p.ToolkitRegistry().Register(rest))
	require.NoError(t, p.ToolkitRegistry().Register(graph))
	rest.RegisterTools(p.MCPServer())
	graph.RegisterTools(p.MCPServer())
	return p
}

// mounted answers one request through the routes of p; a request without the
// administrator's header is refused at the door.
func mounted(p *platform.Platform) func(t *testing.T, method, path string, who string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	Mount(mux, p, Deps{Auth: func() func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Who") != "admin" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}, Admin: func(*http.Request) string { return "ada@example.com" }})
	return func(t *testing.T, method, path, who string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/"+path, http.NoBody)
		r.Header.Set("X-Who", who)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
}

func TestThePagesOfAnAdministratorWithoutADatabase(t *testing.T) {
	ask := mounted(aPlatform(t, nil))
	for path, want := range map[string]int{
		"dashboard/attention":               http.StatusOK,
		"dashboard/health":                  http.StatusOK,
		"tools/list":                        http.StatusOK,
		"texts/description":                 http.StatusOK,
		"platform-feedback/posts/list":      http.StatusOK,
		"index-jobs/overview":               http.StatusNotFound, // nothing is indexed
		"platform-feedback/pfb_1/page":      http.StatusNotFound,
		"audit/events/list":                 http.StatusNotFound, // nothing is recorded
		"notifications/list":                http.StatusNotFound, // nothing is sent
		"tools/no_such_tool/page":           http.StatusNotFound,
		"dashboard/health/copies/no-such-1": http.StatusNotFound,
	} {
		assert.Equal(t, want, ask(t, http.MethodGet, path, "admin").Code, path)
	}
	for _, path := range []string{
		"dashboard/attention", "dashboard/mcp", "dashboard/api", "dashboard/health", "tools/list", "texts/description",
		"config/changes/list", "platform-feedback/posts/list",
	} {
		assert.Equal(t, http.StatusForbidden, ask(t, http.MethodGet, path, "member").Code, path)
	}
	assert.Equal(t, http.StatusForbidden, ask(t, http.MethodPost, "tools/bulk", "member").Code)
}

func TestTheTextsAreThoseOfTheConfiguration(t *testing.T) {
	ask := mounted(aPlatform(t, nil))
	assert.Contains(t, ask(t, http.MethodGet, "texts/description", "admin").Body.String(), "The data of ACME.")
	assert.Contains(t, ask(t, http.MethodGet, "texts/instructions", "admin").Body.String(), "Search first.")
}

func TestNothingIsServedWithTheAdministrationOff(t *testing.T) {
	off := false
	ask := mounted(aPlatform(t, func(c *platform.Config) { c.Admin.Enabled = &off }))
	assert.Equal(t, http.StatusNotFound, ask(t, http.MethodGet, "tools/list", "admin").Code)
	assert.Equal(t, http.StatusNotFound, mounted(nil)(t, http.MethodGet, "tools/list", "admin").Code)
}

func TestTheAPIsAndWhatTheyOffer(t *testing.T) {
	of := parts{p: aPlatform(t, nil)}
	names := map[string]apinumbers.Connection{}
	for _, c := range of.apis()(context.Background()) {
		names[c.Name] = c
	}
	assert.Len(t, names, 2)
	assert.Equal(t, apinumbers.Connection{Name: "shop", Kind: apigateway.Kind, Description: "The orders"}, names["shop"])
	assert.Equal(t, graphql.Kind, names["crm"].Kind)

	assert.ElementsMatch(t, []apinumbers.Operation{
		{ID: "list_orders", Method: http.MethodGet, Path: "/orders"}, {ID: "delete_order", Method: http.MethodDelete, Path: "/orders/{id}"},
	}, of.operations("shop"))
	assert.ElementsMatch(t, []apinumbers.Operation{
		{ID: "customers", Method: "QUERY", Path: "customers"}, {ID: "addNote", Method: "MUTATION", Path: "addNote"},
	}, of.operations("crm"))
	assert.Empty(t, of.operations("no-such"))

	gone, err := of.deleted(context.Background(), []string{"shop"})
	require.NoError(t, err)
	assert.Empty(t, gone)
	assert.Equal(t, "Data Analyst", personaTitle(of.p, "analyst"))
	assert.Empty(t, personaTitle(of.p, "deleted-since"))
}

func TestToolsAreListedWithTheirKind(t *testing.T) {
	p := aPlatform(t, nil)
	p.MCPServer().AddTool(&mcp.Tool{Name: "own_tool", Title: "Of the platform", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	ask := mounted(p)
	w := ask(t, http.MethodGet, "tools/list?limit=100", "admin")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Items []struct {
			Name, Title, Kind string
			Personas          int
		} `json:"items"`
		Counted  bool `json:"counted"`
		ReadOnly bool `json:"read_only"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	kinds := map[string]string{}
	for _, it := range body.Items {
		kinds[it.Name] = it.Kind
		assert.Equal(t, map[bool]int{true: 1}[it.Kind == apigateway.Kind], it.Personas, "%s: the analyst has the tools of the APIs", it.Name)
	}
	assert.Equal(t, map[string]string{
		"api_discover": "api", "api_invoke_endpoint": "api", "graphql_discover": "graphql", "graphql_query": "graphql", "own_tool": platformKind,
	}, kinds, "a tool no toolkit has is one of the platform")
	assert.False(t, body.Counted, "no calls are recorded")
	assert.True(t, body.ReadOnly, "nothing can be saved without a database")

	w = ask(t, http.MethodGet, "tools/api_discover/page", "admin")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"shop"`, "the connections it can be tried with")
	of := parts{names: &toollist.Names{Server: p.MCPServer()}}
	assert.Equal(t, "Of the platform", of.titles(t.Context()).Of("own_tool"))
}
