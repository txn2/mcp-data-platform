package catalogapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const metadataSpec = "openapi: 3.0.0\ninfo: {title: x, version: '1'}\npaths:\n  /orders:\n    get:\n      operationId: listOrders\n      responses: {'200': {description: ok}}\n"

// seedMetadataSpec makes catalog p with spec default saved inline.
func seedMetadataSpec(t *testing.T, mux *http.ServeMux) {
	t.Helper()
	doJSON(t, mux, http.MethodPost, "/api/v1/admin/api-catalogs", map[string]any{"id": "p", "name": "p", "display_name": "P"})
	res := doJSON(t, mux, http.MethodPut, "/api/v1/admin/api-catalogs/p/specs/default", map[string]any{
		"source_kind": "inline", "content": metadataSpec, "base_path": "/", "title": "Orders", "description": "The orders API",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("seed: %d %s", res.Code, res.Body.String())
	}
}

// TestCatalog_UpsertSpecMetadataOnly proves a body naming only base_path
// changes it and keeps the stored content, operations, title and
// description (#3013).
func TestCatalog_UpsertSpecMetadataOnly(t *testing.T) {
	t.Parallel()
	h, store := newCatalogTestHandler(t)
	seedMetadataSpec(t, h)
	res := doJSON(t, h, http.MethodPut, "/api/v1/admin/api-catalogs/p/specs/default", map[string]any{"base_path": "/v2"})
	if res.Code != http.StatusOK {
		t.Fatalf("metadata update: %d %s", res.Code, res.Body.String())
	}
	saved, _ := store.GetSpec(context.Background(), "p", "default")
	if saved == nil {
		t.Fatal("spec gone after a metadata update")
	}
	if saved.BasePath != "/v2" || saved.Content != metadataSpec || saved.SourceKind != "inline" {
		t.Errorf("got base_path %q kind %q, content kept %v", saved.BasePath, saved.SourceKind, saved.Content == metadataSpec)
	}
	if saved.Title != "Orders" || saved.Description != "The orders API" {
		t.Errorf("absent fields changed: title %q description %q", saved.Title, saved.Description)
	}
	if saved.OperationCount != 1 {
		t.Errorf("operation_count = %d, want 1", saved.OperationCount)
	}
}

// TestCatalog_UpsertSpecMetadataClearsNamedField proves a field sent as ""
// is cleared while one left out is kept.
func TestCatalog_UpsertSpecMetadataClearsNamedField(t *testing.T) {
	t.Parallel()
	h, store := newCatalogTestHandler(t)
	seedMetadataSpec(t, h)
	res := doJSON(t, h, http.MethodPut, "/api/v1/admin/api-catalogs/p/specs/default", map[string]any{"title": "", "description": "Orders, v2"})
	if res.Code != http.StatusOK {
		t.Fatalf("metadata update: %d %s", res.Code, res.Body.String())
	}
	saved, _ := store.GetSpec(context.Background(), "p", "default")
	if saved.Title != "" || saved.Description != "Orders, v2" || saved.BasePath != "/" {
		t.Errorf("got title %q description %q base_path %q", saved.Title, saved.Description, saved.BasePath)
	}
}

// TestCatalog_UpsertSpecMetadataOnlyUnknownSpec proves a metadata-only body
// for a spec the catalog lacks is a 404 saying what a new spec needs.
func TestCatalog_UpsertSpecMetadataOnlyUnknownSpec(t *testing.T) {
	t.Parallel()
	h, _ := newCatalogTestHandler(t)
	doJSON(t, h, http.MethodPost, "/api/v1/admin/api-catalogs", map[string]any{"id": "p", "name": "p", "display_name": "P"})
	res := doJSON(t, h, http.MethodPut, "/api/v1/admin/api-catalogs/p/specs/missing", map[string]any{"base_path": "/v2"})
	if res.Code != http.StatusNotFound || !strings.Contains(res.Body.String(), "source_kind") {
		t.Fatalf("got %d %s", res.Code, res.Body.String())
	}
}

// TestCatalog_UpsertSpecMetadataOnlyInvalidBasePath proves the base path
// rules still apply to a metadata-only change.
func TestCatalog_UpsertSpecMetadataOnlyInvalidBasePath(t *testing.T) {
	t.Parallel()
	h, store := newCatalogTestHandler(t)
	seedMetadataSpec(t, h)
	res := doJSON(t, h, http.MethodPut, "/api/v1/admin/api-catalogs/p/specs/default", map[string]any{"base_path": "v2"})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("got %d %s", res.Code, res.Body.String())
	}
	saved, _ := store.GetSpec(context.Background(), "p", "default")
	if saved.BasePath != "/" {
		t.Errorf("a refused change was stored: %q", saved.BasePath)
	}
}

// TestCatalog_ShowsNoValueOfAnAddress proves that the address a spec comes from
// is shown with its values masked, in every answer and in the error of a fetch,
// and that the masked one sent back means the stored one.
func TestCatalog_ShowsNoValueOfAnAddress(t *testing.T) {
	t.Parallel()
	h, store := newCatalogTestHandler(t)
	seedMetadataSpec(t, h)
	const path = "/api/v1/admin/api-catalogs/p/specs/default"
	// 127.0.0.1 is refused by the fetch, with the address in no error.
	const address, shown = "https://127.0.0.1/spec.yaml?key=k-4711", "https://127.0.0.1/spec.yaml?key=••••••"
	if err := store.UpsertSpec(context.Background(), "p", apicatalog.SpecEntry{
		SpecName: "default", SourceKind: apicatalog.SourceURL, SourceURL: address, Content: metadataSpec,
	}); err != nil {
		t.Fatal(err)
	}
	for _, res := range []*httptest.ResponseRecorder{
		doJSON(t, h, http.MethodGet, path, nil),
		doJSON(t, h, http.MethodGet, "/api/v1/admin/api-catalogs/p/specs", nil),
		doJSON(t, h, http.MethodPut, path, map[string]any{"title": "Orders"}),
	} {
		if body := res.Body.String(); strings.Contains(body, "4711") || !strings.Contains(body, shown) {
			t.Errorf("got %d %s", res.Code, body)
		}
	}
	res := doJSON(t, h, http.MethodPut, path, map[string]any{"source_kind": "url", "source_url": shown})
	if body := res.Body.String(); res.Code == http.StatusOK || strings.Contains(body, "masked") || strings.Contains(body, "4711") {
		t.Errorf("the stored address was not used: %d %s", res.Code, body)
	}
	res = doJSON(t, h, http.MethodPut, "/api/v1/admin/api-catalogs/p/specs/other", map[string]any{"source_kind": "url", "source_url": shown})
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "masked") {
		t.Errorf("got %d %s", res.Code, res.Body.String())
	}
}
