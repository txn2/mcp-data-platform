package apibrowse

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

const shopSpec = `openapi: 3.0.0
info: {title: Shop, version: "3"}
paths:
  /orders:
    get: {operationId: list_orders, summary: Lists orders, tags: [Orders, Search], responses: {"200": {description: It worked}}}
    post:
      operationId: create_order
      summary: Creates an order
      description: Reserves the stock.
      tags: [Orders]
      requestBody: {required: true, content: {application/json: {schema: {$ref: "#/components/schemas/Order"}}}}
      responses: {"201": {description: It was created, content: {application/json: {schema: {$ref: "#/components/schemas/Order"}}}}}
  /orders/{order_id}:
    parameters: [{name: order_id, in: path, required: true, schema: {type: string}}]
    get: {operationId: get_order, summary: Reads one order, tags: [Orders], deprecated: true, responses: {"200": {description: The order, content: {application/json: {schema: {$ref: "#/components/schemas/Order"}}}}}}
  /customers/{id}:
    delete:
      operationId: delete_customer
      summary: Deletes a customer
      tags: [Customers]
      parameters: [{name: id, in: path, required: true, schema: {type: string}}]
      responses: {"204": {description: It was deleted}}
  /ping:
    get: {operationId: ping, responses: {"200": {description: ok}}}
components:
  schemas:
    Order:
      type: object
      required: [id]
      properties:
        id: {type: string, description: The number}
        lines: {type: array, items: {$ref: "#/components/schemas/Line"}}
        replaces: {$ref: "#/components/schemas/Order"}
%s
`

const crmSchema = `
type Query { orders(first: Int = 20, filter: OrderFilter): [Order!]!  secret: String }
type Mutation { createNote(input: NoteInput!): Order }
"What an order is" type Order { id: ID! state: State customer: Customer }
type Customer { name: String orders: [Order] }
enum State { NEW PAID }
input OrderFilter { state: State }
input NoteInput { text: String! }
`

// deep is a chain of ten shapes, each in the one before.
func deep() string {
	var b strings.Builder
	_, _ = b.WriteString("    Line: {type: object, properties: {next: {$ref: \"#/components/schemas/L1\"}}}\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&b, "    L%d: {type: object, properties: {next: {$ref: \"#/components/schemas/L%d\"}}}\n", i, i+1)
	}
	_, _ = b.WriteString("    L121: {type: string}\n")
	return b.String()
}

// allowed lets everything through but the paths it names.
type allowed []string

func (a allowed) Allow(_ context.Context, _, _, path, _ string) (ok bool, why string) {
	if slices.Contains(a, path) {
		return false, "not allowed"
	}
	return true, ""
}

func page(t *testing.T, upstream string) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	same := func(h http.Handler) http.Handler { return h }
	pagesOf(t, upstream).Mount(mux, same, same)
	return mux
}

func pagesOf(t *testing.T, upstream string) *API {
	t.Helper()
	store := catalog.NewMemoryStore()
	ctx := context.Background()
	require.NoError(t, store.CreateCatalog(ctx, catalog.Catalog{ID: "shop", Name: "shop", Version: "3"}))
	require.NoError(t, store.UpsertSpec(ctx, "shop", catalog.SpecEntry{SpecName: "shop", SourceKind: catalog.SourceInline, Content: fmt.Sprintf(shopSpec, deep())}))
	require.NoError(t, store.UpsertSpec(ctx, "shop", catalog.SpecEntry{SpecName: "returns", SourceKind: catalog.SourceInline, Content: "this is not OpenAPI"}))
	rest := apigateway.New("api")
	rest.SetCatalogStore(store)
	require.NoError(t, rest.AddConnection("shop", map[string]any{"base_url": upstream, "auth_mode": "bearer", "credential": "top-secret", "catalog_id": "shop"}))
	rest.SetRoutePolicy(allowed{"/customers/{id}"})
	graph := graphql.NewMulti(graphql.MultiConfig{})
	graph.SetRoutePolicy(allowed{"/secret"})
	require.NoError(t, graph.AddConnection("crm", map[string]any{"endpoint_url": upstream + "/graphql", "auth_mode": "none"}))
	require.NoError(t, graph.SetSchema(ctx, "crm", []byte(crmSchema)))
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	rest.RegisterTools(server)
	graph.RegisterTools(server)

	api := &API{
		Reach: func(r *http.Request) (context.Context, []Connection, bool) {
			if r.Header.Get("X-Who") == "" {
				return nil, nil, false
			}
			return r.Context(), []Connection{{Name: "shop", Kind: "api"}, {Name: "crm", Kind: "graphql"}}, true
		},
		Fill: func(_ context.Context, c *Connection) bool { c.Listed = true; return true },
		Open: func(_ context.Context, c Connection) (Reader, bool) {
			if c.Kind == "graphql" {
				return GraphQL{Kit: graph, Name: c.Name}, true
			}
			return REST{Kit: rest, Name: c.Name}, true
		},
		Runner: Runner{Server: server}, Catalogs: &Catalogs{Store: store},
	}
	api.Whole = func(ctx context.Context, c *Connection) (context.Context, Reader, bool) {
		switch c.Name {
		case "crm":
			held, err := graph.Held(ctx, "crm")
			require.NoError(t, err)
			return ctx, OfSchema(held), true
		case "empty":
			return ctx, None{}, true
		case "shop":
			r, err := api.Catalogs.Open(ctx, "shop")
			require.NoError(t, err)
			return ctx, r, true
		}
		return nil, nil, false
	}
	return api
}

type obj = map[string]any

func call(t *testing.T, h http.Handler, method, path, body string) (status int, answer obj) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	r.Header.Set("X-Who", "sam")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	out := obj{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

// in is what an answer has at a path of keys and places, nil for nothing.
func in(v any, path ...any) any {
	for _, at := range path {
		switch at := at.(type) {
		case string:
			fields, _ := v.(obj)
			v = fields[at]
		case int:
			items, _ := v.([]any)
			if at >= len(items) {
				return nil
			}
			v = items[at]
		}
	}
	return v
}

// each is the text every item of a list has under key, nil for no list.
func each(list any, key string) []string {
	items, ok := list.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, v := range items {
		text, _ := in(v, key).(string)
		out = append(out, text)
	}
	return out
}

func ids(list any) []string { return each(list, "operation_id") }

func TestTheOperationsOfAService(t *testing.T) {
	h := page(t, "http://127.0.0.1:1")
	code, all := call(t, h, "GET", "/api/v1/apis/shop/operation-list", "")
	require.Equal(t, http.StatusOK, code, all)
	assert.Equal(t, []string{"list_orders", "create_order", "get_order", "ping"}, ids(all["items"]), "without a topic comes last")
	assert.Equal(t, true, all["more_not_allowed"])
	assert.NotContains(t, fmt.Sprint(all), "customer", "an operation that is not allowed is not named, and not counted")
	assert.Equal(t, []any{obj{"name": "returns"}}, all["unread"])
	assert.Equal(t, float64(3), all["reads"])
	assert.Equal(t, float64(1), all["changes"])
	assert.Equal(t, []any{
		obj{"value": "shop|Orders", "spec": "shop", "topic": "Orders", "count": float64(3)},
		obj{"value": "shop|", "spec": "shop", "topic": "", "count": float64(1)},
	}, all["groups"])

	for query, want := range map[string][]string{
		"q=reserves+stock":   {"create_order"},
		"q=search":           {"list_orders"},
		"f.do=change":        {"create_order"},
		"f.group=shop%7C":    {"ping"},
		"q=orders&f.do=read": {"list_orders", "get_order"},
		"q=customers":        {},
		"f.topic=Search":     {"list_orders"},
		"f.group=shop%7COrders&per_page=1&page=2": {"create_order"},
	} {
		_, got := call(t, h, "GET", "/api/v1/apis/shop/operation-list?"+query, "")
		assert.Equal(t, want, ids(got["items"]), query)
	}
	_, topics := call(t, h, "GET", "/api/v1/apis/shop/topics", "")
	assert.Equal(t, "Orders", in(topics, "topics", 0, "name"))
	assert.Equal(t, float64(3), in(topics, "topics", 0, "count"))

	_, crm := call(t, h, "GET", "/api/v1/apis/crm/operation-list", "")
	assert.Equal(t, []string{"mutation:createNote", "query:orders"}, ids(crm["items"]))
	assert.Equal(t, true, crm["more_not_allowed"])

	code, _ = call(t, h, "GET", "/api/v1/apis/other/operation-list", "")
	assert.Equal(t, http.StatusNotFound, code)
	r := httptest.NewRequestWithContext(t.Context(), "GET", "/api/v1/apis/list", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestOneOperation(t *testing.T) {
	h := page(t, "http://127.0.0.1:1")
	_, get := call(t, h, "GET", "/api/v1/apis/shop/operations/get_order/detail", "")
	assert.Equal(t, true, get["deprecated"])
	require.Len(t, get["parameters"], 1, "a value the path declares for all its operations")
	assert.Equal(t, "order_id", in(get, "parameters", 0, "name"))

	_, create := call(t, h, "GET", "/api/v1/apis/shop/operations/create_order/detail", "")
	assert.Equal(t, "json", in(create, "body", "as"))
	assert.Equal(t, obj{"$ref": "#/shapes/Order"}, in(create, "body", "schema"))
	shapes := create["shapes"]
	assert.Len(t, shapes, 100)
	assert.Equal(t, obj{"$ref": "#/shapes/Order"}, in(shapes, "Order", "properties", "replaces"), "a shape may hold itself")
	assert.NotContains(t, shapes, "L99")
	_, more := call(t, h, "GET", "/api/v1/apis/shop/operations/create_order/shapes/L99", "")
	assert.Contains(t, more["shapes"], "L121")

	_, orders := call(t, h, "GET", "/api/v1/apis/crm/operations/query:orders/detail", "")
	assert.Equal(t, "graphql", orders["kind"])
	assert.Contains(t, orders["document"], "orders")
	assert.Equal(t, obj{"type": "string", "enum": []any{"NEW", "PAID"}}, in(orders, "shapes", "State"))

	for _, path := range []string{
		"/api/v1/apis/shop/operations/delete_customer/detail", "/api/v1/apis/shop/operations/nothing/detail",
		"/api/v1/apis/crm/operations/query:secret/detail", "/api/v1/apis/shop/operations/create_order/shapes/Nothing",
	} {
		code, out := call(t, h, "GET", path, "")
		assert.Equal(t, http.StatusNotFound, code, path)
		assert.Equal(t, "This operation is not here any more.", out["detail"], path)
	}

	_, list := call(t, h, "GET", "/api/v1/admin/api-catalogs/shop/operations/list", "")
	assert.Equal(t, float64(5), list["total"], "a catalog is read by administrators, whole")
	assert.Equal(t, "It is not a valid description of an API.", in(list, "unread", 0, "reason"))
	_, one := call(t, h, "GET", "/api/v1/admin/api-catalogs/shop/operations/delete_customer/detail?spec=shop", "")
	assert.Equal(t, "delete_customer", one["operation_id"])
	code, _ := call(t, h, "GET", "/api/v1/admin/api-catalogs/none/operations/list", "")
	assert.Equal(t, http.StatusNotFound, code)
}

// An administrator chooses among every operation, also the ones that no
// persona may use, and a schema that is not known has none (#3463, #3465).
func TestAllOperationsForAdministrators(t *testing.T) {
	h := page(t, "http://127.0.0.1:1")
	_, mine := call(t, h, "GET", "/api/v1/apis/crm/operation-list", "")
	_, whole := call(t, h, "GET", "/api/v1/admin/connections/graphql/crm/operations/list", "")
	assert.Greater(t, whole["total"], mine["total"])
	assert.Equal(t, whole["all"], in(whole, "connection", "operations"))
	first, ok := in(whole, "items", 0, "operation_id").(string)
	require.True(t, ok)
	_, one := call(t, h, "GET", "/api/v1/admin/connections/graphql/crm/operations/"+first+"/detail", "")
	assert.Equal(t, first, one["operation_id"])
	_, none := call(t, h, "GET", "/api/v1/admin/connections/graphql/empty/operations/list", "")
	assert.Equal(t, []any{}, none["items"])
	for _, path := range []string{"graphql/empty/operations/x/detail", "graphql/empty/operations/x/shapes/y", "api/gone/operations/list"} {
		code, _ := call(t, h, "GET", "/api/v1/admin/connections/"+path, "")
		assert.Equal(t, http.StatusNotFound, code, path)
	}
	_, topics := call(t, h, "GET", "/api/v1/admin/connections/graphql/crm/operations/topics", "")
	assert.Contains(t, topics, "topics")
}

func TestCallingAnOperationFromThePortal(t *testing.T) {
	var got, notes []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/graphql" {
			if strings.Contains(string(body), "createNote") {
				notes = append(notes, string(body))
				_, _ = w.Write([]byte(`{"data":{"createNote":{"id":"7"}}}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		got = append(got, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization")+" "+string(body))
		if strings.HasSuffix(r.URL.Path, "/404") {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte(`{"id":"10482"}`))
	}))
	defer upstream.Close()
	h := page(t, upstream.URL)

	_, out := call(t, h, "POST", "/api/v1/apis/shop/operations/get_order/try", `{"path_params":{"order_id":"10482"}}`)
	assert.Equal(t, "answered", out["outcome"], out)
	assert.Equal(t, obj{"id": "10482"}, out["body"])
	assert.Equal(t, []string{"GET /orders/10482 Bearer top-secret "}, got)
	assert.NotContains(t, fmt.Sprint(out), "top-secret")

	_, out = call(t, h, "POST", "/api/v1/apis/shop/operations/get_order/try", `{"path_params":{"order_id":"404"}}`)
	assert.Equal(t, "answered", out["outcome"])
	assert.Equal(t, float64(404), out["status"])
	_, out = call(t, h, "POST", "/api/v1/apis/shop/operations/create_order/try", `{"body":{"id":"1"}}`)
	assert.Equal(t, "answered", out["outcome"])
	assert.Contains(t, got[2], `{"id":"1"}`)
	_, out = call(t, h, "POST", "/api/v1/apis/shop/operations/get_order/try", `{}`)
	assert.Equal(t, "failed", out["outcome"])
	assert.NotEmpty(t, out["message"])

	code, _ := call(t, h, "POST", "/api/v1/apis/shop/operations/delete_customer/try", `{"path_params":{"id":"1"}}`)
	assert.Equal(t, http.StatusNotFound, code)
	assert.Len(t, got, 3, "nothing is sent for an operation that is not allowed")
	_, out = call(t, h, "POST", "/api/v1/apis/crm/operations/mutation:createNote/try", `{"variables":{"input":{"text":"called back"}}}`)
	assert.Equal(t, "answered", out["outcome"], out)
	assert.Equal(t, obj{"data": obj{"createNote": obj{"id": "7"}}}, out["body"])
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0], "called back")
	code, _ = call(t, h, "POST", "/api/v1/apis/shop/operations/get_order/try", `{`)
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestWhatATrialSays(t *testing.T) {
	say := func(raw string) TryAnswer {
		var structured any
		require.NoError(t, json.Unmarshal([]byte(raw), &structured))
		out := TryAnswer{Outcome: outcomeFailed}
		out.read(&mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "as text"}}}, structured)
		return out
	}
	assert.Equal(t, "as text", say(`{}`).Message)
	assert.Equal(t, "no route", say(`{"error":"no route"}`).Message)
	data := say(`{"status":200,"data":{"a":1},"errors":[{"message":"half"}]}`)
	assert.Equal(t, outcomeAnswered, data.Outcome)
	assert.Equal(t, map[string]any{"data": map[string]any{"a": 1.0}, "errors": []any{map[string]any{"message": "half"}}}, data.Body)
}

func TestTheOperationACallUsed(t *testing.T) {
	api := pagesOf(t, "http://127.0.0.1:1")
	sam, nobody := httptest.NewRequestWithContext(t.Context(), "GET", "/", http.NoBody), httptest.NewRequestWithContext(t.Context(), "GET", "/", http.NoBody)
	sam.Header.Set("X-Who", "sam")
	op, ok := api.Described(sam, "shop", "get_order", false)
	require.True(t, ok)
	assert.Equal(t, []string{"GET", "/orders/{order_id}", "Reads one order"}, []string{op.Method, op.Path, op.Summary})
	for name, asks := range map[string]func() (Op, bool){
		"an operation they may not use":  func() (Op, bool) { return api.Described(sam, "shop", "delete_customer", false) },
		"an operation nothing describes": func() (Op, bool) { return api.Described(sam, "shop", "gone", false) },
		"a service they do not reach":    func() (Op, bool) { return api.Described(sam, "payroll", "get_order", false) },
		"nobody signed in":               func() (Op, bool) { return api.Described(nobody, "shop", "get_order", false) },
		"a service that was deleted":     func() (Op, bool) { return api.Described(nobody, "payroll", "get_order", true) },
	} {
		op, ok := asks()
		assert.False(t, ok, name)
		assert.Empty(t, op, name)
	}
	op, ok = api.Described(nobody, "shop", "delete_customer", true)
	assert.True(t, ok, "administrators read all of them")
	assert.Equal(t, "Deletes a customer", op.Summary)
	_, ok = (&API{}).Described(sam, "shop", "get_order", false)
	assert.False(t, ok, "without connections there are no operations")
	_, ok = (&API{}).Described(sam, "shop", "get_order", true)
	assert.False(t, ok)
}
