package apibrowse

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

func same(h http.Handler) http.Handler { return h }

func served(api *API) http.Handler {
	mux := http.NewServeMux()
	api.Mount(mux, same, same)
	return mux
}

func names(list any) []string { return each(list, "name") }

func TestTheServicesOfACaller(t *testing.T) {
	counts := map[string]int{"shop": 17, "crm": 3, "weather": 40}
	h := served(&API{
		Reach: func(r *http.Request) (context.Context, []Connection, bool) {
			return r.Context(), []Connection{
				{Name: "shop", Description: "Orders and returns"}, {Name: "gone"}, {Name: "weather", URL: "https://api.weather.example"}, {Name: "crm"},
			}, r.Header.Get("X-Who") != ""
		},
		Fill: func(_ context.Context, c *Connection) bool {
			n, ok := counts[c.Name]
			c.Operations, c.Listed = n, ok
			return ok
		},
	})
	for query, want := range map[string][]string{
		"":                            {"crm", "shop", "weather"},
		"?sort=-operations":           {"weather", "shop", "crm"},
		"?q=returns":                  {"shop"},
		"?q=weather.example":          {"weather"},
		"?per_page=1&page=2":          {"shop"},
		"?q=gone":                     {},
		"?sort=operations&per_page=2": {"crm", "shop"},
	} {
		code, got := call(t, h, "GET", "/api/v1/apis/list"+query, "")
		require.Equal(t, http.StatusOK, code, query)
		assert.Equal(t, want, names(got["items"]), query)
	}
	_, all := call(t, h, "GET", "/api/v1/apis/list?per_page=1", "")
	assert.Equal(t, float64(3), all["total"], "one that is not served is not counted")
	code, why := call(t, h, "GET", "/api/v1/apis/list?sort=age", "")
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, why["detail"], `no order "age"`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/api-catalogs/shop/operations/list", http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code, "without catalogs there are no pages of them")
}

// broken is a service whose description cannot be read.
type broken struct{ err error }

func (b broken) Service(context.Context) (Service, error) { return Service{}, b.err }

func (b broken) Detail(context.Context, string, string) (*Detail, error) { return nil, b.err }

func (b broken) Shapes(context.Context, string, string, string) (Shapes, error) { return nil, b.err }

func TestWhatCannotBeRead(t *testing.T) {
	api := &API{
		Reach: func(r *http.Request) (context.Context, []Connection, bool) {
			return r.Context(), []Connection{{Name: "down"}, {Name: "twice"}, {Name: "closed"}}, r.Header.Get("X-Who") != ""
		},
		Fill: func(context.Context, *Connection) bool { return true },
		Open: func(_ context.Context, c Connection) (Reader, bool) {
			if c.Name == "twice" {
				return broken{fmt.Errorf("get_order is in shop and in returns: %w", apigateway.ErrAmbiguousOperation)}, true
			}
			return broken{errors.New("dial db: password=hush")}, c.Name == "down"
		},
	}
	h := served(api)
	for path, failure := range map[string]string{
		"operation-list": "The operations could not be loaded.", "topics": "The topics could not be loaded.",
		"operations/x/detail": "The operation could not be loaded.", "operations/x/shapes/y": "The shape could not be loaded.",
	} {
		code, out := call(t, h, "GET", "/api/v1/apis/down/"+path, "")
		assert.Equal(t, http.StatusInternalServerError, code, path)
		assert.Equal(t, failure+" Try again.", out["detail"], "the cause is for the log")
	}
	code, out := call(t, h, "GET", "/api/v1/apis/twice/operations/get_order/detail", "")
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, "Several parts of this API have an operation with this name. Say which part.", out["detail"])
	code, out = call(t, h, "GET", "/api/v1/apis/down/operation-list?f.color=red", "")
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, out["detail"], "color")
	code, _ = call(t, h, "GET", "/api/v1/apis/closed/operation-list", "")
	assert.Equal(t, http.StatusNotFound, code, "one that nothing serves")

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	r.Header.Set("X-Who", "sam")
	_, ok := api.Described(r, "down", "x", false)
	assert.False(t, ok, "a call in the list shows without its operation")
}

func TestNobodyReadsAService(t *testing.T) {
	h := served(&API{Reach: func(r *http.Request) (context.Context, []Connection, bool) { return r.Context(), nil, false }})
	for _, path := range []string{"list", "shop/operation-list", "shop/topics", "shop/operations/x/detail", "shop/operations/x/shapes/y"} {
		code, _ := call(t, h, "GET", "/api/v1/apis/"+path, "")
		assert.Equal(t, http.StatusUnauthorized, code, path)
	}
	code, _ := call(t, h, "POST", "/api/v1/apis/shop/operations/x/try", `{}`)
	assert.Equal(t, http.StatusUnauthorized, code)
}

// failing is a store of catalogs that fails at one of its two questions.
type failing struct {
	catalog.Store
	get, list error
}

func (f failing) GetCatalog(context.Context, string) (*catalog.Catalog, error) {
	return &catalog.Catalog{ID: "shop"}, f.get
}

func (f failing) ListSpecs(context.Context, string) ([]catalog.SpecEntry, error) { return nil, f.list }

func TestACatalogThatCannotBeRead(t *testing.T) {
	down := errors.New("connection refused by 10.0.0.7")
	for _, store := range []failing{{get: down}, {list: down}} {
		h := served(&API{Catalogs: &Catalogs{Store: store}})
		code, out := call(t, h, "GET", "/api/v1/admin/api-catalogs/shop/operations/topics", "")
		assert.Equal(t, http.StatusInternalServerError, code)
		assert.Equal(t, "The operations could not be loaded. Try again.", out["detail"])
	}
}

func TestACatalogWithTwoKindsOfDescription(t *testing.T) {
	ctx, store := t.Context(), catalog.NewMemoryStore()
	require.NoError(t, store.CreateCatalog(ctx, catalog.Catalog{ID: "all", Name: "all"}))
	require.NoError(t, store.UpsertSpec(ctx, "all", catalog.SpecEntry{SpecName: "rest", SourceKind: catalog.SourceInline, Content: fmt.Sprintf(shopSpec, deep())}))
	require.NoError(t, store.UpsertSpec(ctx, "all", catalog.SpecEntry{SpecName: "crm", SourceKind: catalog.SourceInline, SpecFormat: catalog.FormatGraphQL, Content: `
type Query { sales: SalesQueries customer(id: ID!): Customer }
type SalesQueries { orders(first: Int = 20): [Order!]! order(id: ID!): Order }
type Order { id: ID! customer: Customer } type Customer { name: String }`}))
	h := served(&API{Catalogs: &Catalogs{Store: store}})
	const at = "/api/v1/admin/api-catalogs/all/operations"
	_, list := call(t, h, "GET", at+"/list?f.group=crm%7Csales", "")
	assert.Equal(t, []string{"query:sales.order", "query:sales.orders"}, ids(list["items"]), "a namespace is the topic of what it holds")
	assert.Equal(t, "crm", in(list, "groups", 0, "spec"), "the parts are in the order of their names")
	_, topics := call(t, h, "GET", at+"/topics", "")
	assert.Contains(t, names(topics["topics"]), "sales")

	_, one := call(t, h, "GET", at+"/query:sales.order/detail?spec=crm", "")
	assert.Equal(t, "crm", one["spec"])
	assert.Contains(t, one["document"], "sales")
	_, shape := call(t, h, "GET", at+"/query:sales.order/shapes/Order", "")
	assert.Contains(t, shape["shapes"], "Customer", "with what it refers to")
	_, shape = call(t, h, "GET", at+"/get_order/shapes/Order", "")
	assert.Contains(t, shape["shapes"], "Line")
	for _, path := range []string{"/query:sales.order/shapes/Payroll", "/gone/shapes/Order", "/gone/detail", "/get_order/detail?spec=crm"} {
		code, _ := call(t, h, "GET", at+path, "")
		assert.Equal(t, http.StatusNotFound, code, path)
	}
}

func TestAConnectionThatIsGone(t *testing.T) {
	ctx := t.Context()
	for name, r := range map[string]Reader{
		"api": REST{Kit: apigateway.New("api"), Name: "gone"}, "graphql": GraphQL{Kit: graphql.NewMulti(graphql.MultiConfig{}), Name: "gone"},
	} {
		_, err := r.Service(ctx)
		require.Error(t, err, name)
		_, err = r.Detail(ctx, "x", "")
		require.ErrorIs(t, err, ErrNotThere, name)
		_, err = r.Shapes(ctx, "x", "", "y")
		require.ErrorIs(t, err, ErrNotThere, name)
	}
	h := page(t, "http://127.0.0.1:1")
	_, shape := call(t, h, "GET", "/api/v1/apis/crm/operations/query:orders/shapes/Order", "")
	assert.Contains(t, shape["shapes"], "Customer")
	code, _ := call(t, h, "GET", "/api/v1/apis/crm/operations/query:orders/shapes/Payroll", "")
	assert.Equal(t, http.StatusNotFound, code)
}

func TestTheExamplesOfAnOperation(t *testing.T) {
	ctx, store, examples := t.Context(), catalog.NewMemoryStore(), catalog.NewMemoryExampleStore()
	require.NoError(t, store.CreateCatalog(ctx, catalog.Catalog{ID: "shop", Name: "shop"}))
	require.NoError(t, store.UpsertSpec(ctx, "shop", catalog.SpecEntry{SpecName: "shop", SourceKind: catalog.SourceInline, Content: fmt.Sprintf(shopSpec, deep())}))
	kit := apigateway.New("api")
	kit.SetCatalogStore(store)
	kit.SetExampleStore(examples)
	require.NoError(t, kit.AddConnection("shop", map[string]any{"base_url": "https://api.shop.example", "auth_mode": "none", "catalog_id": "shop"}))
	for name, sent := range map[string]string{
		"With values":     `{"call":"c1","template":"/orders/{order_id}","values":{"path_params":{"order_id":"10482"}}}`,
		"Of another call": `{"call":"c2","template":"/orders/{order_id}","values":{"path_params":{"order_id":"999"}}}`,
	} {
		_, err := examples.SaveExample(ctx, catalog.Example{
			Connection: "shop", OperationID: "get_order", Method: "GET", Name: name, CallRecordID: "c1", CreatedBy: "jordan@example.com", Sent: []byte(sent),
		})
		require.NoError(t, err)
	}
	one, err := REST{Kit: kit, Name: "shop"}.Detail(ctx, "get_order", "")
	require.NoError(t, err)
	require.Len(t, one.Saved, 2)
	for _, s := range one.Saved {
		assert.Equal(t, "jordan@example.com", s.CreatedBy)
		if s.Name == "With values" {
			require.NotNil(t, s.Values)
			assert.Equal(t, map[string]string{"order_id": "10482"}, s.Values.Path)
			continue
		}
		assert.Nil(t, s.Values, "values of a call that was replaced are not this example's")
	}
}

// answers is a server whose API tool answers each call the same way.
func answers(res *mcp.CallToolResult) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	open := map[string]any{"type": "object"}
	server.AddTool(&mcp.Tool{Name: "api_invoke_endpoint", InputSchema: open}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return res, nil })
	server.AddTool(&mcp.Tool{Name: "manage_approval", InputSchema: open}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"id":"apr-7"}`}}}, nil
	})
	return server
}

func TestACallThatDoesNotGoOut(t *testing.T) {
	refused := func(category, message string) *mcp.CallToolResult {
		return &mcp.CallToolResult{IsError: true, StructuredContent: map[string]any{"error": map[string]any{"category": category, "message": message, "hint": "Ask."}}}
	}
	for name, c := range map[string]struct {
		server *mcp.Server
		want   TryAnswer
	}{
		"held":     {answers(refused("approval_required", "Held.")), TryAnswer{Outcome: outcomeHeld, Message: "Held.", Hint: "Ask.", Approval: "apr-7"}},
		"refused":  {answers(refused("authorization_denied", "Not yours.")), TryAnswer{Outcome: outcomeRefused, Message: "Not yours.", Hint: "Ask."}},
		"silent":   {answers(&mcp.CallToolResult{IsError: true}), TryAnswer{Outcome: outcomeFailed, Message: "The service did not respond."}},
		"no tools": {mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil), TryAnswer{Outcome: outcomeFailed, Message: "The call was not made. Try again."}},
	} {
		api := pagesOf(t, "http://127.0.0.1:1")
		api.Runner = Runner{Server: c.server}
		code, out := call(t, served(api), "POST", "/api/v1/apis/shop/operations/get_order/try", `{"query_params":{"expand":"lines"}}`)
		require.Equal(t, http.StatusOK, code, name)
		text := func(key string) string { s, _ := out[key].(string); return s }
		assert.Equal(t, c.want, TryAnswer{Outcome: text("outcome"), Message: text("message"), Hint: text("hint"), Approval: text("approval_id")}, name)
	}
}

func TestWhatATrialSends(t *testing.T) {
	d := &Detail{ID: "find", Spec: "shop", Kind: kindREST}
	tool, args := d.call("shop", TryRequest{Query: map[string]any{"q": "x"}, Headers: map[string]any{"X-Trace": "1"}, Body: map[string]any{"a": 1}})
	assert.Equal(t, "api_invoke_endpoint", tool)
	assert.Equal(t, map[string]any{
		"connection": "shop", "operation_id": "find", "spec": "shop",
		"query_params": map[string]any{"q": "x"}, "headers": map[string]any{"X-Trace": "1"}, "body": map[string]any{"a": 1},
	}, args)
	d = &Detail{Kind: kindGraphQL, Document: "{ orders { id } }"}
	tool, args = d.call("crm", TryRequest{})
	assert.Equal(t, "graphql_query", tool)
	assert.Equal(t, map[string]any{}, args["variables"], "none is an empty object, not null")
}
