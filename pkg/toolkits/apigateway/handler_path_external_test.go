package apigateway_test

import (
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const paymentsSpec = `openapi: 3.0.0
info: {title: pay, version: "1"}
paths:
  /v2/payments:
    get:
      operationId: listPayments
      responses: {"200": {description: ok}}
  /v2/payments/{id}/refund:
    post:
      operationId: refundPayment
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
`

// TestAHandlerIsNotPassedByAnotherSpelling: a handler on an operation applies
// to every way the same address is written, whether the handler names the
// operation or its path.
func TestAHandlerIsNotPassedByAnotherSpelling(t *testing.T) {
	store := catalog.NewMemoryStore()
	must(t, store.CreateCatalog(t.Context(), catalog.Catalog{ID: "pay", Name: "pay", DisplayName: "pay"}))
	must(t, store.UpsertSpec(t.Context(), "pay", catalog.SpecEntry{SpecName: "default", Content: paymentsSpec, SourceKind: catalog.SourceInline}))
	tk := apigateway.New("primary")
	tk.SetCatalogStore(store)
	must(t, tk.AddConnection("pay", map[string]any{"base_url": "https://pay.example.com/api", "catalog_id": "pay"}))
	shapes := callrun.APIShapes{API: tk}

	for _, tc := range []struct {
		operation, pattern, method string
		paths                      []string
	}{
		{"listPayments", "GET /v2/payments", "GET", []string{
			"/v2/payments", "/v2/%70ayments", "/v2/payments?limit=5", "/v2/payments/", "/v2/payments;v=1", "/v2%2Fpayments",
			"https://pay.example.com/api/v2/payments", "https://pay.example.com/api/v2/%70ayments?limit=5",
		}},
		{"refundPayment", "POST /v2/payments/*/refund", "POST", []string{
			"/v2/payments/p-1/refund", "/v2/payments/p%2D1/refund", "/v2/payments/p-1/refund/", "/v2/payments/p-1%2Frefund",
			"https://pay.example.com/api/v2/payments/p-1/refund",
		}},
	} {
		for _, path := range tc.paths {
			s := shapes.CallShape(t.Context(), "pay", map[string]any{"method": tc.method, "path": path})
			call := &callhandler.Call{Tool: apigateway.ToolInvokeEndpoint, Connection: "pay", Operation: s.Operation, Method: s.Method, Path: s.Path, PathParams: s.Params}
			for _, names := range []string{tc.operation, tc.pattern} {
				h := &callhandler.Handler{Enabled: true, Connection: "pay", Operations: []string{names}}
				if miss := h.Misses(call); miss.Reason != "" {
					t.Errorf("a handler on %s does not apply to %s %s (read as %+v): %s", names, tc.method, path, s, miss.Reason)
				}
			}
			if tc.method == "POST" && s.Params["id"] != "p-1" {
				t.Errorf("%s has the parameters %v, want id p-1", path, s.Params)
			}
		}
	}
	s := shapes.CallShape(t.Context(), "pay", map[string]any{"operation_id": "refundPayment", "path_params": map[string]any{"id": "p/1"}})
	if s.Operation != "refundPayment" || s.Path != "/v2/payments/p%2F1/refund" {
		t.Errorf("a call by operation id reads as %+v", s)
	}
}
