package admin

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// --- Mock ConnectionStore ---

type mockConnectionStore struct {
	instances []platform.ConnectionInstance
	getResult *platform.ConnectionInstance
	setErr    error
	deleteErr error
	listErr   error
	getErr    error
	// setCalls records each ConnectionInstance passed to Set so tests
	// can assert the persisted config is what the handler sent. Used
	// to prove fields like static_headers reach the store, not just
	// that the HTTP request returned 200.
	setCalls []platform.ConnectionInstance
	// deleteCalls records each (kind,name) passed to Delete so a test can
	// assert a refused delete never reached the store, not merely that the
	// response carried the refusal status.
	deleteCalls []string
}

func (m *mockConnectionStore) List(_ context.Context) ([]platform.ConnectionInstance, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.instances, nil
}

func (m *mockConnectionStore) Get(_ context.Context, _, _ string) (*platform.ConnectionInstance, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	return m.getResult, nil
}

func (m *mockConnectionStore) Set(_ context.Context, inst platform.ConnectionInstance) error {
	m.setCalls = append(m.setCalls, inst)
	return m.setErr
}

func (m *mockConnectionStore) Delete(_ context.Context, kind, name string) error {
	m.deleteCalls = append(m.deleteCalls, kind+"/"+name)
	return m.deleteErr
}

// Verify interface compliance.
var _ ConnectionStore = (*mockConnectionStore)(nil)

// connTestHandler builds a Handler with the given connection store and mutable config store.
func connTestHandler(connStore ConnectionStore, mutable bool) *Handler {
	mode := "file"
	if mutable {
		mode = "database"
	}
	return NewHandler(Deps{
		Config:          testConfig(),
		ConnectionStore: connStore,
		ConfigStore:     &mockConfigStore{mode: mode},
	}, nil)
}

// connTestHandlerWithCatalogStore mirrors connTestHandler but also
// wires an APICatalogStore so the api-kind catalog_id validator
// runs. Tests that exercise the api-kind path use this to confirm
// the validator rejects a missing catalog_id.
func connTestHandlerWithCatalogStore(connStore ConnectionStore, catStore APICatalogStore) *Handler {
	return NewHandler(Deps{
		Config:          testConfig(),
		ConnectionStore: connStore,
		ConfigStore:     &mockConfigStore{mode: "database"},
		APICatalogStore: catStore,
	}, nil)
}

// --- List ---

func TestListConnectionInstances(t *testing.T) {
	t.Run("success with entries", func(t *testing.T) {
		store := &mockConnectionStore{
			instances: []platform.ConnectionInstance{
				{Kind: "trino", Name: "prod", Description: "Production Trino", Config: map[string]any{"host": "trino.local"}},
				{Kind: "graphql", Name: "primary", Description: "Primary GraphQL", Config: map[string]any{"url": "https://graphql.local"}},
			},
		}
		h := connTestHandler(store, false)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []platform.ConnectionInstance
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Len(t, body, 2)
		assert.Equal(t, "trino", body[0].Kind)
		assert.Equal(t, "graphql", body[1].Kind)
	})

	t.Run("empty list returns empty array", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, false)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []platform.ConnectionInstance
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Len(t, body, 0)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockConnectionStore{listErr: errors.New("db down")}
		h := connTestHandler(store, false)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// --- Get ---

func TestGetConnectionInstance(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		store := &mockConnectionStore{
			getResult: &platform.ConnectionInstance{
				Kind:        "trino",
				Name:        "prod",
				Description: "Production Trino",
				Config:      map[string]any{"host": "trino.local"},
				CreatedBy:   "admin@test.com",
			},
		}
		h := connTestHandler(store, false)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/trino/prod", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body platform.ConnectionInstance
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Equal(t, "trino", body.Kind)
		assert.Equal(t, "prod", body.Name)
		assert.Equal(t, "trino.local", body.Config["host"])
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockConnectionStore{
			getErr: platform.ErrConnectionNotFound,
		}
		h := connTestHandler(store, false)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/trino/missing", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "not found")
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockConnectionStore{
			getErr: errors.New("db down"),
		}
		h := connTestHandler(store, false)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/trino/prod", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// --- Set ---

func TestSetConnectionInstance(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"config":{"host":"trino.local","port":8080},"description":"New Trino"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/prod", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result platform.ConnectionInstance
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))
		assert.Equal(t, "trino", result.Kind)
		assert.Equal(t, "prod", result.Name)
		assert.Equal(t, "New Trino", result.Description)
		assert.Equal(t, "trino.local", result.Config["host"])
	})

	t.Run("success with user context", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"config":{"host":"trino.local"},"description":"Test"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/prod", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		ctx := context.WithValue(req.Context(), adminUserKey, &User{Email: "admin@test.com"})
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result platform.ConnectionInstance
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))
		assert.Equal(t, "admin@test.com", result.CreatedBy)
	})

	t.Run("invalid kind returns 400", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"config":{},"description":"Bad kind"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/unknown/prod", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "unknown connection kind")
	})

	t.Run("invalid body returns 400", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/prod", strings.NewReader("not-json"))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "invalid request body")
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockConnectionStore{setErr: errors.New("db down")}
		h := connTestHandler(store, true)

		body := `{"config":{"host":"trino.local"},"description":"Test"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/prod", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("nil config gets default empty map", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"description":"No config"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/s3/bucket1", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var result platform.ConnectionInstance
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))
		assert.NotNil(t, result.Config)
		assert.Empty(t, result.Config)
	})

	t.Run("invalid trino config returns 400", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"config":{},"description":"Missing host"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/prod", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "host is required")
	})

	t.Run("invalid api config returns 400", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"config":{},"description":"Missing base_url"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/api/test", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "base_url is required")
	})

	t.Run("invalid mcp config returns 400", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		body := `{"config":{},"description":"Missing endpoint"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/mcp/test", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "endpoint is required")
	})

	// #3248: every missing key at once, the schema route, and no value sent
	// in the config repeated in the refusal.
	t.Run("an oauth mcp config with nothing else names every missing key", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)
		body := `{"config":{"auth_mode":"oauth","trust_level":"sk-live-0123456789abcdef"}}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/mcp/test", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		for _, key := range []string{"endpoint", "oauth_token_url", "oauth_client_id", "oauth_client_secret", "invalid trust_level", "GET /api/v1/admin/connection-kinds/mcp"} {
			assert.Contains(t, pd.Detail, key)
		}
		assert.NotContains(t, w.Body.String(), "sk-live")
	})

	t.Run("a key the kind does not read is saved with a warning naming it", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)
		body := `{"config":{"endpoint":"https://mcp.example.com/mcp","end_point":"tok-SECRET-value"}}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/mcp/test", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got connectionSaveResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		require.Len(t, got.Warnings, 1)
		assert.Contains(t, got.Warnings[0], `"end_point" is not a key the mcp kind reads`)
		assert.Contains(t, got.Warnings[0], `Did you mean "endpoint"?`)
		assert.Contains(t, got.Warnings[0], "connection-kinds/mcp")
		assert.NotContains(t, strings.Join(got.Warnings, " "), "SECRET")
	})

	t.Run("read-only mode returns 404 for PUT", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, false) // file mode = not mutable

		body := `{"config":{},"description":"Test"}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/prod", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		// In file mode, the PUT route is not registered so mux returns 405 or 404
		assert.True(t, w.Code == http.StatusMethodNotAllowed || w.Code == http.StatusNotFound,
			"expected 404 or 405 in read-only mode, got %d", w.Code)
	})
}

// --- Delete ---

func TestDeleteConnectionInstance(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		store := &mockConnectionStore{}
		h := connTestHandler(store, true)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/admin/connection-instances/trino/prod", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockConnectionStore{
			deleteErr: platform.ErrConnectionNotFound,
		}
		h := connTestHandler(store, true)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/admin/connection-instances/trino/missing", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		pd := decodeProblem(w.Body.Bytes())
		assert.Contains(t, pd.Detail, "not found")
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockConnectionStore{
			deleteErr: errors.New("db down"),
		}
		h := connTestHandler(store, true)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/admin/connection-instances/trino/prod", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// --- Effective Connections ---

func TestListEffectiveConnections(t *testing.T) {
	t.Run("file-only connections", func(t *testing.T) {
		reg := &mockToolkitRegistry{
			allResult: []mockToolkit{
				{kind: "trino", name: "prod", connection: "prod", tools: []string{"trino_query"}},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ToolkitRegistry: reg,
			ConfigStore:     &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 1)
		assert.Equal(t, "trino", body[0].Kind)
		assert.Equal(t, "file", body[0].Source)
	})

	t.Run("DB-only connections", func(t *testing.T) {
		store := &mockConnectionStore{
			instances: []platform.ConnectionInstance{
				{Kind: "s3", Name: "lake", Description: "Data Lake", Config: map[string]any{"bucket": "b"}},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ConnectionStore: store,
			ConfigStore:     &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 1)
		assert.Equal(t, "database", body[0].Source)
		assert.Equal(t, "lake", body[0].Name)
	})

	t.Run("both sources merged", func(t *testing.T) {
		reg := &mockToolkitRegistry{
			allResult: []mockToolkit{
				{kind: "trino", name: "prod", connection: "prod", tools: []string{"trino_query"}},
			},
		}
		store := &mockConnectionStore{
			instances: []platform.ConnectionInstance{
				{Kind: "trino", Name: "prod", Description: "DB override", Config: map[string]any{"host": "trino.local"}},
				{Kind: "s3", Name: "lake", Description: "Data Lake", Config: map[string]any{"bucket": "b"}},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ToolkitRegistry: reg,
			ConnectionStore: store,
			ConfigStore:     &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 2)

		// Listed by name (#2389): s3/lake from the database only, then
		// trino/prod from both sources.
		assert.Equal(t, "database", body[0].Source)
		assert.Equal(t, "lake", body[0].Name)
		assert.Equal(t, "both", body[1].Source)
		assert.Equal(t, "prod", body[1].Name)
		assert.Equal(t, "DB override", body[1].Description)
	})

	t.Run("empty state returns empty array", func(t *testing.T) {
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Len(t, body, 0)
	})

	t.Run("multi-connection toolkit expands all connections", func(t *testing.T) {
		reg := &mockToolkitRegistry{
			rawToolkits: []registry.Toolkit{
				mockMultiConnectionToolkit{
					mockToolkit: mockToolkit{
						kind: "trino", name: "cassandra", connection: "cassandra",
						tools: []string{"trino_query", "trino_describe"},
					},
					connections: []toolkit.ConnectionDetail{
						{Name: "cassandra", Description: "Cassandra backend", IsDefault: true},
						{Name: "elasticsearch", Description: "Elasticsearch backend"},
						{Name: "warehouse", Description: "ERP data"},
					},
				},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ToolkitRegistry: reg,
			ConfigStore:     &mockConfigStore{mode: "database"},
			ToolkitsConfig: map[string]any{
				"trino": map[string]any{
					"instances": map[string]any{
						"cassandra":     map[string]any{"host": "trino.example.com", "catalog": "cassandra"},
						"elasticsearch": map[string]any{"host": "trino.example.com", "catalog": "elasticsearch"},
						"warehouse":     map[string]any{"host": "trino.example.com", "catalog": "warehouse"},
					},
				},
			},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 3, "all three connections should be expanded")

		assert.Equal(t, "cassandra", body[0].Name)
		assert.Equal(t, "Cassandra backend", body[0].Description)
		assert.Equal(t, "trino.example.com", body[0].Config["host"])
		assert.Equal(t, "file", body[0].Source)

		assert.Equal(t, "elasticsearch", body[1].Name)
		assert.Equal(t, "Elasticsearch backend", body[1].Description)
		assert.Equal(t, "trino.example.com", body[1].Config["host"])

		assert.Equal(t, "warehouse", body[2].Name)
		assert.Equal(t, "ERP data", body[2].Description)
		assert.Equal(t, "trino.example.com", body[2].Config["host"])

		// All should share the same tools
		for _, ec := range body {
			assert.Equal(t, []string{"trino_query", "trino_describe"}, ec.Tools)
		}
	})

	t.Run("multi-connection with DB merge", func(t *testing.T) {
		reg := &mockToolkitRegistry{
			rawToolkits: []registry.Toolkit{
				mockMultiConnectionToolkit{
					mockToolkit: mockToolkit{
						kind: "trino", name: "cassandra", connection: "cassandra",
						tools: []string{"trino_query"},
					},
					connections: []toolkit.ConnectionDetail{
						{Name: "cassandra", Description: "File Cassandra", IsDefault: true},
						{Name: "elasticsearch", Description: "File ES"},
					},
				},
			},
		}
		store := &mockConnectionStore{
			instances: []platform.ConnectionInstance{
				{
					Kind: "trino", Name: "elasticsearch", Description: "DB override for ES",
					Config: map[string]any{"host": "es-override.example.com"},
				},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ToolkitRegistry: reg,
			ConnectionStore: store,
			ConfigStore:     &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 2)

		assert.Equal(t, "cassandra", body[0].Name)
		assert.Equal(t, "file", body[0].Source)
		assert.Equal(t, "File Cassandra", body[0].Description, "file-only keeps toolkit description")

		assert.Equal(t, "elasticsearch", body[1].Name)
		assert.Equal(t, "both", body[1].Source)
		assert.Equal(t, "DB override for ES", body[1].Description, "DB description overrides file")
	})

	t.Run("gateway connection health is surfaced", func(t *testing.T) {
		reg := &mockToolkitRegistry{
			rawToolkits: []registry.Toolkit{
				mockMultiConnectionToolkit{
					mockToolkit: mockToolkit{
						kind: "mcp", name: "gateway", connection: "gateway",
						tools: []string{"vendor_echo"},
					},
					connections: []toolkit.ConnectionDetail{
						{
							Name: "up", Description: "reachable upstream",
							Health: &toolkit.ConnectionHealth{
								Reachable: true, LastSuccessUnix: 1_700_000_000,
							},
						},
						{
							Name: "down", Description: "unreachable upstream",
							Health: &toolkit.ConnectionHealth{
								Reachable: false, LastError: "dial tcp: connection refused",
							},
						},
					},
				},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ToolkitRegistry: reg,
			ConfigStore:     &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 2)

		byName := make(map[string]effectiveConnection, len(body))
		for _, ec := range body {
			byName[ec.Name] = ec
		}

		up := byName["up"]
		require.NotNil(t, up.Health, "reachable connection must carry health")
		assert.True(t, up.Health.Reachable)
		assert.Equal(t, "2023-11-14T22:13:20Z", up.Health.LastSuccess, "unix success formatted as RFC3339 UTC")
		assert.Empty(t, up.Health.LastError)

		down := byName["down"]
		require.NotNil(t, down.Health, "unreachable connection must carry health")
		assert.False(t, down.Health.Reachable)
		assert.Equal(t, "dial tcp: connection refused", down.Health.LastError)
		assert.Empty(t, down.Health.LastSuccess, "no success time when never reachable")
	})

	t.Run("connection without health tracking omits the field", func(t *testing.T) {
		reg := &mockToolkitRegistry{
			rawToolkits: []registry.Toolkit{
				mockMultiConnectionToolkit{
					mockToolkit: mockToolkit{
						kind: "trino", name: "warehouse", connection: "warehouse",
						tools: []string{"trino_query"},
					},
					connections: []toolkit.ConnectionDetail{
						{Name: "warehouse", Description: "no health"},
					},
				},
			},
		}
		h := NewHandler(Deps{
			Config:          testConfig(),
			ToolkitRegistry: reg,
			ConfigStore:     &mockConfigStore{mode: "database"},
		}, nil)

		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connection-instances/effective", http.NoBody)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		var body []effectiveConnection
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		require.Len(t, body, 1)
		assert.Nil(t, body[0].Health, "toolkits that do not track reachability omit health")
	})
}

func TestMergeConnections(t *testing.T) {
	t.Run("file and DB overlap uses both source", func(t *testing.T) {
		live := []liveConnectionInfo{
			{kind: "trino", name: "prod", connection: "prod", tools: []string{"trino_query"}},
		}
		db := []platform.ConnectionInstance{
			{Kind: "trino", Name: "prod", Description: "DB", Config: map[string]any{"host": "h"}},
		}

		result := mergeConnections(live, db)
		require.Len(t, result, 1)
		assert.Equal(t, "both", result[0].Source)
		assert.Equal(t, "DB", result[0].Description)
		assert.Equal(t, []string{"trino_query"}, result[0].Tools)
	})

	t.Run("DB-only entries are merged in by name", func(t *testing.T) {
		live := []liveConnectionInfo{
			{kind: "trino", name: "prod", connection: "prod", tools: []string{"trino_query"}},
		}
		db := []platform.ConnectionInstance{
			{Kind: "s3", Name: "lake", Description: "Lake"},
		}

		result := mergeConnections(live, db)
		require.Len(t, result, 2)
		assert.Equal(t, "database", result[0].Source)
		assert.Equal(t, "file", result[1].Source)
	})

	// Every connection list a person picks from is in name order, case-
	// insensitive with numbers compared by value, whatever order the toolkits
	// were registered and the rows stored; a name held by two kinds is ordered
	// by kind (#2389).
	t.Run("listed by name, then kind", func(t *testing.T) {
		live := []liveConnectionInfo{
			{kind: "trino", name: "conn-10"}, {kind: "trino", name: "Beta"}, {kind: "trino", name: "shared"},
		}
		db := []platform.ConnectionInstance{
			{Kind: "s3", Name: "conn-2"}, {Kind: "api", Name: "alpha"}, {Kind: "api", Name: "shared"},
		}
		got := make([]string, 0, 6)
		for _, c := range mergeConnections(live, db) {
			got = append(got, c.Kind+"/"+c.Name)
		}
		assert.Equal(t, []string{"api/alpha", "trino/Beta", "s3/conn-2", "trino/conn-10", "api/shared", "trino/shared"}, got)
	})

	t.Run("file-only connection attributed to system", func(t *testing.T) {
		live := []liveConnectionInfo{
			{kind: "api", name: "platform-admin", connection: "platform-admin", description: "Built-in.", tools: []string{"api_invoke_endpoint"}},
		}
		result := mergeConnections(live, nil)
		require.Len(t, result, 1)
		assert.Equal(t, "file", result[0].Source)
		assert.Equal(t, "system", result[0].CreatedBy)
		assert.Equal(t, "Built-in.", result[0].Description)
	})

	t.Run("DB instance overrides system attribution", func(t *testing.T) {
		live := []liveConnectionInfo{
			{kind: "trino", name: "prod", connection: "prod", tools: []string{"trino_query"}},
		}
		db := []platform.ConnectionInstance{
			{Kind: "trino", Name: "prod", Description: "DB", CreatedBy: "admin@test.com"},
		}
		result := mergeConnections(live, db)
		require.Len(t, result, 1)
		assert.Equal(t, "both", result[0].Source)
		assert.Equal(t, "admin@test.com", result[0].CreatedBy)
	})

	t.Run("nil inputs return empty array", func(t *testing.T) {
		result := mergeConnections(nil, nil)
		assert.NotNil(t, result)
		assert.Len(t, result, 0)
	})

	t.Run("nil Tools from live connection normalizes to empty slice", func(t *testing.T) {
		live := []liveConnectionInfo{
			{kind: "mcp", name: "gateway", connection: "", tools: nil},
		}
		result := mergeConnections(live, nil)
		require.Len(t, result, 1)
		assert.NotNil(t, result[0].Tools, "Tools must not be nil after merge")
		assert.Equal(t, []string{}, result[0].Tools)
	})

	t.Run("DB-only entries get empty Tools slice not nil", func(t *testing.T) {
		db := []platform.ConnectionInstance{
			{Kind: "trino", Name: "prod", Description: "DB"},
		}
		result := mergeConnections(nil, db)
		require.Len(t, result, 1)
		assert.NotNil(t, result[0].Tools, "DB-only Tools must not be nil")
		assert.Equal(t, []string{}, result[0].Tools)
	})
}

// TestSetConnectionInstance_StripsMTLSCertNotAfterFromIncomingBody
// proves the second half of the fix end-to-end: a PUT that includes
// mtls_cert_not_after (the shape the UI sends when it loads GET into
// the editor and re-saves) does NOT round-trip the field into the
// connection store. The check is on the persisted ConnectionInstance,
// not the HTTP response, because the response goes through
// connredacted.Redact, which would always strip the field; only
// reaching into the store proves the strip happened before persist.
func TestSetConnectionInstance_StripsMTLSCertNotAfterFromIncomingBody(t *testing.T) {
	store := &mockConnectionStore{}
	h := connTestHandler(store, true)
	body := strings.NewReader(`{
		"config": {
			"base_url": "https://upstream.example",
			"mtls_cert_not_after": "2020-01-01T00:00:00Z"
		},
		"description": "test"
	}`)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
		"/api/v1/admin/connection-instances/api/test", body)
	req.SetPathValue("kind", "api")
	req.SetPathValue("name", "test")
	rr := httptest.NewRecorder()
	h.setConnectionInstance(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, "unexpected: %s", rr.Body.String())

	require.Len(t, store.setCalls, 1, "PUT must invoke ConnectionStore.Set exactly once")
	_, present := store.setCalls[0].Config["mtls_cert_not_after"]
	assert.False(t, present, "server-derived field must be stripped before persistence")
}

func TestLookupToolkitInstanceConfig(t *testing.T) {
	t.Run("returns config for existing instance", func(t *testing.T) {
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
			ToolkitsConfig: map[string]any{
				"trino": map[string]any{
					"instances": map[string]any{
						"prod": map[string]any{
							"host": "trino.example.com",
							"port": 443,
						},
					},
				},
			},
		}, nil)

		cfg := h.lookupToolkitInstanceConfig("trino", "prod")
		require.NotNil(t, cfg)
		assert.Equal(t, "trino.example.com", cfg["host"])
		assert.Equal(t, 443, cfg["port"])
	})

	t.Run("returns nil for missing kind", func(t *testing.T) {
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
			ToolkitsConfig: map[string]any{
				"trino": map[string]any{},
			},
		}, nil)

		assert.Nil(t, h.lookupToolkitInstanceConfig("s3", "lake"))
	})

	t.Run("returns nil for missing instance", func(t *testing.T) {
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
			ToolkitsConfig: map[string]any{
				"trino": map[string]any{
					"instances": map[string]any{
						"prod": map[string]any{"host": "trino.local"},
					},
				},
			},
		}, nil)

		assert.Nil(t, h.lookupToolkitInstanceConfig("trino", "staging"))
	})

	t.Run("returns nil for nil config", func(t *testing.T) {
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
		}, nil)

		assert.Nil(t, h.lookupToolkitInstanceConfig("trino", "prod"))
	})

	t.Run("returns nil for missing instances key", func(t *testing.T) {
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
			ToolkitsConfig: map[string]any{
				"trino": map[string]any{"enabled": true},
			},
		}, nil)

		assert.Nil(t, h.lookupToolkitInstanceConfig("trino", "prod"))
	})

	t.Run("returns a copy not a reference", func(t *testing.T) {
		original := map[string]any{"host": "trino.local", "password": "secret"}
		h := NewHandler(Deps{
			Config:      testConfig(),
			ConfigStore: &mockConfigStore{mode: "database"},
			ToolkitsConfig: map[string]any{
				"trino": map[string]any{
					"instances": map[string]any{
						"prod": original,
					},
				},
			},
		}, nil)

		cfg := h.lookupToolkitInstanceConfig("trino", "prod")
		require.NotNil(t, cfg)

		// Mutate the returned copy
		cfg["host"] = "MUTATED"

		// Original should be unchanged
		assert.Equal(t, "trino.local", original["host"])
	})
}

func TestSetConnectionInstance_APICatalogValidation(t *testing.T) {
	t.Run("rejects unknown catalog_id", func(t *testing.T) {
		store := &mockConnectionStore{}
		catStore := apicatalog.NewMemoryStore()
		h := connTestHandlerWithCatalogStore(store, catStore)

		body := `{"config":{"base_url":"https://x","catalog_id":"ghost"},"description":""}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
			"/api/v1/admin/connection-instances/api/c", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "ghost")
	})

	t.Run("accepts existing catalog_id", func(t *testing.T) {
		store := &mockConnectionStore{}
		catStore := apicatalog.NewMemoryStore()
		_ = catStore.CreateCatalog(context.Background(), apicatalog.Catalog{
			ID: "petstore", Name: "petstore", DisplayName: "Petstore",
		})
		h := connTestHandlerWithCatalogStore(store, catStore)

		body := `{"config":{"base_url":"https://x","catalog_id":"petstore"},"description":""}`
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
			"/api/v1/admin/connection-instances/api/c", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.NotContains(t, w.Body.String(), "warnings", "a connection with a catalog carries no warning")
	})
}

// TestSetConnectionInstance_NoCatalogWarns is #2271: an api connection saved
// with no catalog is saved, and the answer names what that means and the fix;
// a connection of another kind, or one with a catalog, carries no warning.
func TestSetConnectionInstance_NoCatalogWarns(t *testing.T) {
	put := func(kind, body string) map[string]any {
		h := connTestHandlerWithCatalogStore(&mockConnectionStore{}, apicatalog.NewMemoryStore())
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
			"/api/v1/admin/connection-instances/"+kind+"/c", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	for name, body := range map[string]string{
		"absent": `{"config":{"base_url":"https://x"},"description":""}`,
		"empty":  `{"config":{"base_url":"https://x","catalog_id":""},"description":""}`,
	} {
		out := put("api", body)
		warnings, _ := out["warnings"].([]any)
		require.Len(t, warnings, 1, name)
		assert.Contains(t, warnings[0], "api_discover", name)
		assert.Contains(t, warnings[0], "catalog_id", name)
		assert.Equal(t, "c", out["name"], "the connection is saved and returned beside the warning")
	}
	trino := put("trino", `{"config":{"host":"localhost","port":8080,"user":"u"},"description":""}`)
	assert.NotContains(t, trino, "warnings")
}

// A Google key file sent as an object is stored as its text, the form the
// at-rest encryption encrypts, and a value of another type is refused (#2061).
func TestSetConnectionInstance_GoogleKeyFileForms(t *testing.T) {
	put := func(t *testing.T, store *mockConnectionStore, key string) *httptest.ResponseRecorder {
		t.Helper()
		body := strings.NewReader(`{"config": {"base_url": "https://sheets.googleapis.com", "oauth_scope": "https://www.googleapis.com/auth/spreadsheets.readonly", "google_service_account_json": ` + key + `}}`)
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/api/google-sheets", body)
		req.SetPathValue("kind", "api")
		req.SetPathValue("name", "google-sheets")
		rr := httptest.NewRecorder()
		connTestHandler(store, true).setConnectionInstance(rr, req)
		return rr
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	file, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "a@b.iam.gserviceaccount.com", "token_uri": "https://oauth2.googleapis.com/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	require.NoError(t, err)
	store := &mockConnectionStore{}
	rr := put(t, store, string(file))
	require.Len(t, store.setCalls, 1, "unexpected: %d %s", rr.Code, rr.Body.String())
	text, ok := store.setCalls[0].Config["google_service_account_json"].(string)
	require.True(t, ok, "the object was stored as %T", store.setCalls[0].Config["google_service_account_json"])
	assert.Contains(t, text, `"client_email":"a@b.iam.gserviceaccount.com"`)

	refused := &mockConnectionStore{}
	rr = put(t, refused, `42`)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "must be the key file")
	assert.Empty(t, refused.setCalls)
}

// TestPutConnection_AnApplicationDatabaseAndATrinoConnectionCannotShareAName
// holds the save to the routing rule: platform.query names a connection alone,
// so one name must not be both kinds (#2428).
func TestPutConnection_AnApplicationDatabaseAndATrinoConnectionCannotShareAName(t *testing.T) {
	put := func(store *mockConnectionStore, path, body string) *httptest.ResponseRecorder {
		h := connTestHandler(store, true)
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	appdbBody := `{"config":{"host":"db","database":"orders","user":"app","sslmode":"disable"}}`

	trinoNamedOrders := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "trino", Name: "orders"}}
	w := put(trinoNamedOrders, "/api/v1/admin/connection-instances/appdb/orders", appdbBody)
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `\"orders\" is already a Trino connection`)
	assert.Empty(t, trinoNamedOrders.setCalls, "nothing stored")

	appdbNamedOrders := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "appdb", Name: "orders"}}
	w = put(appdbNamedOrders, "/api/v1/admin/connection-instances/trino/orders", `{"config":{"host":"trino.local"}}`)
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `is already an application database`)

	// The same kind saved again is an update, not a clash.
	w = put(appdbNamedOrders, "/api/v1/admin/connection-instances/appdb/orders", appdbBody)
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	// Another kind is never compared.
	w = put(&mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "trino", Name: "orders"}},
		"/api/v1/admin/connection-instances/s3/orders", `{"config":{"region":"us-east-1"}}`)
	assert.NotEqual(t, http.StatusConflict, w.Code, w.Body.String())
}
