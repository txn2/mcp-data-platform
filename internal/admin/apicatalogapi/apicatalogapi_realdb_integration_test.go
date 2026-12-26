//go:build integration

package apicatalogapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/catalogapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const shop = `openapi: 3.0.3
info: {title: Shop API, version: "3.1"}
servers: [{url: "https://api.shop.example/v2"}]
paths:
  /orders:
    get: {operationId: ordersList, summary: List orders, responses: {"200": {description: ok}}}
`

type audits struct{ tools []string }

func (a *audits) Log(_ context.Context, e middleware.AuditEvent) error {
	a.tools = append(a.tools, e.ToolName)
	return nil
}

type world struct {
	mux   http.Handler
	users map[string][]apicatalog.UsingConnection
	moved []string
	audit *audits
}

func newWorld(t *testing.T, mutable bool) *world {
	t.Helper()
	db := testdb.New(t)
	mux, w := http.NewServeMux(), &world{users: map[string][]apicatalog.UsingConnection{}, audit: &audits{}}
	steps := undo.New(db)
	writer := catalogapi.Config{Catalogs: apicatalog.NewPostgresStore(db)}
	open := func(h http.Handler) http.Handler { return h }
	Register(mux, open, Config{
		Service: &apicatalogs.Service{
			DB: db, Steps: steps, Prepare: catalogapi.PrepareSpec, Write: writer.WriteSpec, Saved: func(context.Context, string, ...string) {},
			Connections: func(context.Context) (map[string][]apicatalog.UsingConnection, error) { return w.users, nil },
			Fetch: func(_ context.Context, url string, _ apicatalog.FetchOptions) (*apicatalog.FetchResult, error) {
				if url != "https://api.shop.example/openapi.yaml" {
					return nil, errors.New("dial tcp 10.0.0.7:443: connection refused")
				}
				return &apicatalog.FetchResult{Content: shop, FetchedAt: time.Now()}, nil
			},
		},
		Author: func(*http.Request) string { return "alex@example.com" }, Mutable: mutable,
		Trail: adminchange.Trail{Audit: w.audit, Steps: steps, DB: db},
	})
	steps.Mount(mux, undo.Portal{SignedIn: open, Gate: undotest.Open, Who: func(*http.Request) string { return "alex@example.com" }})
	mux.HandleFunc("PUT /api/v1/admin/connection-instances/{kind}/{name}/catalog", func(_ http.ResponseWriter, r *http.Request) {
		w.moved = append(w.moved, r.PathValue("kind")+"/"+r.PathValue("name"))
	})
	w.mux = basedon.Guard("/api/v1/", mux)
	return w
}

func (w *world) do(t *testing.T, method, path, body, version string, into any) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, base+path, strings.NewReader(body))
	if version != "" {
		req.Header.Set("If-Match", version)
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, req)
	if into != nil {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	return rec.Code
}

type refusal struct {
	Type      string `json:"type"`
	Detail    string `json:"detail"`
	ChangedBy string `json:"changed_by"`
}

func quoted(text string) string {
	out, _ := json.Marshal(text)
	return string(out)
}

func TestAdministerCatalogs_RealDB(t *testing.T) {
	w := newWorld(t, true)
	var told apicatalogs.Told
	require.Equal(t, http.StatusOK, w.do(t, http.MethodPost, "/read-description", `{"url":"https://api.shop.example/openapi.yaml"}`, "", &told))
	assert.Equal(t, 1, told.Operations)
	var no refusal
	require.GreaterOrEqual(t, w.do(t, http.MethodPost, "/read-description", `{"url":"https://inside.example/openapi.yaml"}`, "", &no), 400)
	assert.NotContains(t, no.Detail, "10.0.0.7", "an address inside the network is not told")
	assert.Equal(t, []string{toolRead, toolRead}, w.audit.tools, "an address the server opens for a person is recorded, a refused one too")

	var d apicatalogs.Detail
	require.Equal(t, http.StatusCreated, w.do(t, http.MethodPost, "/add", `{"name":"Shop","version":"3","api_description":{"content":`+quoted(shop)+`}}`, "", &d))
	require.Equal(t, "shop-3", d.ID)
	require.Equal(t, http.StatusConflict, w.do(t, http.MethodPost, "/add", `{"name":"shop","version":"3"}`, "", &no))
	assert.Contains(t, no.Type, "problem:version", "the refusal names the field it stands at")

	var free struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	}
	require.Equal(t, http.StatusOK, w.do(t, http.MethodGet, "/name-available?name=Shop&version=3", "", "", &free))
	assert.False(t, free.Available)
	assert.NotEmpty(t, free.Reason)

	first := d.Revision
	require.Equal(t, http.StatusOK, w.do(t, http.MethodPatch, "/shop-3", `{"description":"Orders."}`, first, &d))
	assert.Equal(t, "Orders.", d.Description)
	assert.NotEqual(t, first, d.Revision)
	require.Equal(t, http.StatusConflict, w.do(t, http.MethodPatch, "/shop-3", `{"description":"Other."}`, first, &no))
	assert.Contains(t, no.Type, "changed-since")
	assert.Equal(t, "alex@example.com", no.ChangedBy)

	var r Replaced
	next := strings.Replace(shop, "ordersList", "ordersAll", 1)
	require.Equal(t, http.StatusOK, w.do(t, http.MethodPost, "/shop-3/specs/default/replace", `{"content":`+quoted(next)+`}`, "", &r))
	require.NotNil(t, r.Undo)
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal/undo/"+r.Undo.ID, http.NoBody))
	assert.Less(t, rec.Code, 300, "%s", rec.Body.String())

	require.Equal(t, http.StatusOK, w.do(t, http.MethodPatch, "/shop-3/specs/default", `{"title":"Orders API"}`, "", &d))
	assert.Equal(t, "Orders API", d.APIDescriptions[0].Title)
	require.Equal(t, http.StatusCreated, w.do(t, http.MethodPost, "/shop-3/specs", `{"name":"extra","content":`+quoted(next)+`}`, "", &d))
	assert.Len(t, d.APIDescriptions, 2)
	require.Equal(t, http.StatusCreated, w.do(t, http.MethodPost, "/shop-3/copy", `{"version":"4"}`, "", &d))
	assert.Equal(t, "shop-4", d.ID)

	var page apicatalogs.Page
	require.Equal(t, http.StatusOK, w.do(t, http.MethodGet, "/list?q=shop&f.used=no&sort=-name", "", "", &page))
	assert.Equal(t, 2, page.Total)
	assert.Equal(t, http.StatusBadRequest, w.do(t, http.MethodGet, "/list?f.nope=1", "", "", nil))
	assert.Equal(t, http.StatusNotFound, w.do(t, http.MethodGet, "/gone/detail", "", "", nil))
	assert.Equal(t, http.StatusOK, w.do(t, http.MethodGet, "/shop-3/missing-in/shop-4", "", "", nil))
	assert.Equal(t, http.StatusOK, w.do(t, http.MethodGet, "/shop-3/specs/default/used-by", "", "", nil))
}

func TestMoveConnections_RealDB(t *testing.T) {
	w := newWorld(t, true)
	for _, v := range []string{"3", "4"} {
		require.Equal(t, http.StatusCreated, w.do(t, http.MethodPost, "/add", `{"name":"Shop","version":"`+v+`"}`, "", nil))
	}
	w.users["shop-3"] = []apicatalog.UsingConnection{{Kind: "api", Name: "web store"}, {Kind: "api", Name: "till", File: true}}
	var out struct {
		Applied []string `json:"applied"`
		Skipped []struct{ ID, Reason string }
	}
	require.Equal(t, http.StatusOK, w.do(t, http.MethodPost, "/shop-3/move-connections", `{"to":"shop-4","connections":["api/web store","api/till","api/other"]}`, "", &out))
	assert.Equal(t, []string{"api/web store"}, out.Applied)
	assert.Equal(t, []string{"api/web store"}, w.moved)
	require.Len(t, out.Skipped, 2)
	assert.Equal(t, "This catalog is no longer used by the connection.", out.Skipped[0].Reason)
	assert.Equal(t, "It is set in the configuration file of the server.", out.Skipped[1].Reason)
	assert.Equal(t, http.StatusBadRequest, w.do(t, http.MethodPost, "/shop-3/move-connections", `{"to":"shop-4"}`, "", nil))
}

func TestAServerThatIsReadOnlyChangesNothing_RealDB(t *testing.T) {
	w := newWorld(t, false)
	assert.Equal(t, http.StatusOK, w.do(t, http.MethodGet, "/list", "", "", nil))
	for _, path := range []string{"/add", "/read-description", "/shop-3/copy", "/shop-3/move-connections"} {
		assert.GreaterOrEqual(t, w.do(t, http.MethodPost, path, `{}`, "", nil), 404, path)
	}
}
