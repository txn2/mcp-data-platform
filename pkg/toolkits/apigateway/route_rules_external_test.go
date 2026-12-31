package apigateway_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/routepolicy"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const shipmentsSpec = `openapi: 3.0.0
info: {title: logistics, version: "1"}
paths:
  /v2/shipments/{ref}/events:
    get:
      operationId: listShipmentEvents
      parameters:
        - {name: ref, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
`

// ruledGateway is the gateway's tools behind an MCP client, for a caller whose
// persona has the route rules given, on an upstream that records what it is
// asked for.
type ruledGateway struct {
	client *mcp.ClientSession
	seen   chan string
}

func newRuledGateway(t *testing.T, rules []persona.APIRouteRule) *ruledGateway {
	t.Helper()
	g := &ruledGateway{seen: make(chan string, 4)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.seen <- r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	store := catalog.NewMemoryStore()
	must(t, store.CreateCatalog(t.Context(), catalog.Catalog{ID: "logistics", Name: "logistics", DisplayName: "logistics"}))
	must(t, store.UpsertSpec(t.Context(), "logistics", catalog.SpecEntry{SpecName: "default", Content: shipmentsSpec, SourceKind: catalog.SourceInline}))
	tk := apigateway.New("primary")
	tk.SetCatalogStore(store)
	must(t, tk.AddConnection("crm", map[string]any{"base_url": srv.URL, "catalog_id": "logistics"}))

	personas := persona.NewRegistry()
	must(t, personas.Register(&persona.Persona{Name: "analyst", Roles: []string{"analyst"}, APIRoutes: rules}))
	tk.SetRoutePolicy(routepolicy.New(routepolicy.Deps{Authorizer: persona.NewAuthorizer(personas, &persona.OIDCRoleMapper{Registry: personas})}))

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(middleware.WithPreAuthenticatedUser(ctx, &middleware.UserInfo{UserID: "u1", Roles: []string{"analyst"}}), method, req)
		}
	})
	tk.RegisterTools(server)
	serverSide, clientSide := mcp.NewInMemoryTransports()
	serving, err := server.Connect(t.Context(), serverSide, nil)
	must(t, err)
	t.Cleanup(func() { _ = serving.Close() })
	g.client, err = mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), clientSide, nil)
	must(t, err)
	t.Cleanup(func() { _ = g.client.Close() })
	return g
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// call runs api_invoke_endpoint and returns the text it answers with.
func (g *ruledGateway) call(t *testing.T, args map[string]any) string {
	t.Helper()
	res, err := g.client.CallTool(t.Context(), &mcp.CallToolParams{Name: apigateway.ToolInvokeEndpoint, Arguments: args})
	must(t, err)
	if len(res.Content) == 0 {
		return ""
	}
	text, _ := res.Content[0].(*mcp.TextContent)
	return text.Text
}

// asked is what the upstream was asked for, "" when no request came. A call is
// answered after its request, so there is nothing to wait for.
func (g *ruledGateway) asked() string {
	select {
	case target := <-g.seen:
		return target
	default:
		return ""
	}
}

// TestRouteRules_AnswerAsBefore holds each rule to the answer it gave before
// the sent spelling of a path parameter changed (#3727) and before a query in
// path was sent as one (#3728).
func TestRouteRules_AnswerAsBefore(t *testing.T) {
	op := func(ref string) map[string]any {
		return map[string]any{"connection": "crm", "operation_id": "listShipmentEvents", "path_params": map[string]any{"ref": ref}}
	}
	at := func(path string) map[string]any {
		return map[string]any{"connection": "crm", "method": "GET", "path": path}
	}
	for _, tc := range []struct {
		rule  string
		call  map[string]any
		match bool
	}{
		{"/v2/shipments/wh:7/events", op("wh:7"), true},
		{"/v2/shipments/wh:*/events", op("wh:7"), true},
		{"/v2/shipments/a=b&c+d$e%2C*/events", op("a=b&c+d$e,f"), true},
		{"/v2/shipments/*/events", op("wh:7/x"), true},
		{"/v2/shipments/wh:7%2Fx/events", op("wh:7/x"), true},
		{"/v2/shipments/ana%40example.com/events", op("ana@example.com"), true},
		{"/v2/shipments/a%3Fb%23c/events", op("a?b#c"), true},
		{"/v2/shipments/a", op("a?b#c"), false},
		{"/v2/shipments/a%253Ab/events", op("a%3Ab"), true},
		{"/v2/shipments/a:b/events", op("a%3Ab"), false},
		{"/v2/shipments/{ref}/events", op("wh:7"), true},
		{"/v2/shipments/wh:7/events", at("/v2/shipments/wh:7/events"), true},
		{"/v2/shipments/wh%3A7/events", at("/v2/shipments/wh%3A7/events"), true},
		{"/v2/shipments/{ref}/events", at("/v2/shipments/wh%3A7/events"), true},
		{"/v2/shipments/{ref}/events", at("/v2/shipments/wh:7/events?limit=5"), true},
		{"/v1/orders", at("/v1/orders?limit=5"), true},
		{"/v1/orders", at("/v1/orders?limit=(a:/b)"), true},
		{"/v1/admin", at("/v1/orders?next=/v1/admin"), false},
		{"/v1/files/a%2Fb", at("/v1/files/a%2Fb?v=1"), true},
	} {
		for _, deny := range []bool{true, false} {
			rules, sent := []persona.APIRouteRule{{Connection: "crm", Paths: []string{tc.rule}}}, tc.match
			if deny {
				rules, sent = []persona.APIRouteRule{{Connection: "crm"}, {Connection: "crm", Paths: []string{tc.rule}, Action: persona.ActionDeny}}, !tc.match
			}
			g := newRuledGateway(t, rules)
			answer := g.call(t, tc.call)
			if got := g.asked(); (got != "") != sent {
				t.Errorf("rule %s (deny %v) on %v: asked for %q, %s; want the call sent: %v", tc.rule, deny, tc.call, got, answer, sent)
			}
		}
	}
}

// TestRouteRules_AnUpstreamIsAskedForThePathThatWasJudged: an encoded slash
// stays one when another character of the path has to be encoded. The two were
// one spelling to a rule and another to the upstream.
func TestRouteRules_AnUpstreamIsAskedForThePathThatWasJudged(t *testing.T) {
	g := newRuledGateway(t, []persona.APIRouteRule{{Connection: "crm", Paths: []string{"/v1/*"}}})
	g.call(t, map[string]any{"connection": "crm", "method": "GET", "path": `/v1/admin%2Fkeys"`})
	if got := g.asked(); got != "/v1/admin%2Fkeys%22" {
		t.Errorf("the upstream is asked for %q", got)
	}
}

// TestRouteRules_AnotherSpellingOfADeniedPath: many upstreams decode a path
// before they route it, so a spelling that reads as a denied path there is not
// sent, and one that reads as an allowed path is still judged as written.
func TestRouteRules_AnotherSpellingOfADeniedPath(t *testing.T) {
	op := func(ref string) map[string]any {
		return map[string]any{"connection": "crm", "operation_id": "listShipmentEvents", "path_params": map[string]any{"ref": ref}}
	}
	at := func(path string) map[string]any {
		return map[string]any{"connection": "crm", "method": "GET", "path": path}
	}
	for _, tc := range []struct {
		rule string
		call map[string]any
	}{
		{"/v1/admin/*", at("/v1/%61dmin/keys")},
		{"/v1/admin/*", at("/v1/admin%2Fkeys?v=1")},
		{"/v1/admin/*", at("/v1/x%2F..%2Fadmin/keys")},
		{"/v1/admin/*", at("/v1/admin;v=1/keys")},
		{"/v1/admin/*", at("/v1/admin%2Fkeys%")},
		{"/v1/admin", at("/v1/admin/")},
		{"/v2/shipments/wh:7/events", at("/v2/shipments/wh%3A7/events")},
		{"/v2/shipments/{ref}/events", at("/v2/shipments/7/%65vents")},
		{"/v2/shipments/wh%3A7/events", op("wh:7")},
		{"/v2/shipments/wh%3a7/events", at("/v2/shipments/wh:7/events")},
		{"/v1/files/a%2Fb", at("/v1/files/a%2fb")},
		{"/v1/files/a%2fb", at("/v1/files/a%2Fb")},
		{"/v1/files/a%20b", at("/v1/files/a b")},
		{"/v2/shipments/a=b,*/events", op("a=b,c")},
		{"/v2/shipments/{ref}/events", at("/v2/shipments%2F7%2Fevents")},
		{"/v2/shipments/wh:7/x/events", op("wh:7/x")},
	} {
		g := newRuledGateway(t, []persona.APIRouteRule{{Connection: "crm"}, {Connection: "crm", Paths: []string{tc.rule}, Action: persona.ActionDeny}})
		if answer := g.call(t, tc.call); g.asked() != "" {
			t.Errorf("deny %s: %v was sent: %s", tc.rule, tc.call, answer)
		}
	}
	for _, rule := range []string{"/v1/files/a/b", "/v2/shipments/{ref}/events"} {
		g := newRuledGateway(t, []persona.APIRouteRule{{Connection: "crm", Paths: []string{rule}}})
		for _, path := range []string{"/v1/files/a%2Fb", "/v2/shipments%2F7%2Fevents"} {
			if answer := g.call(t, at(path)); g.asked() != "" {
				t.Errorf("allow %s: %s was sent: %s", rule, path, answer)
			}
		}
	}
	g := newRuledGateway(t, []persona.APIRouteRule{{Connection: "crm", Paths: []string{"/v1/files/*"}}})
	g.call(t, at("/v1/%66iles/a%2Fb"))
	if got := g.asked(); got != "/v1/files/a%2Fb" {
		t.Errorf("an allowed path is asked for as %q", got)
	}
}
