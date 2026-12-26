package enrichapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

// routes serves the rules of store. The connection crm answers and has the
// tools crm__get and crm__list; no other connection answers.
func routes(store enrichment.Store, lookups *enrichment.SourceRegistry) http.Handler {
	mux := http.NewServeMux()
	Register(mux, Config{
		Rules: store, Sources: lookups,
		Tools: func(connection string) ([]string, bool) {
			return []string{"crm__get", "crm__list"}, connection == "crm"
		},
		Decode: func(w http.ResponseWriter, r *http.Request, dst any) error {
			return httpjson.DecodeBody(w, r, dst, 1<<20)
		},
		Author: func(context.Context) string { return "dana@example.com" },
	})
	return mux
}

func fakeSources() *enrichment.SourceRegistry {
	reg := enrichment.NewSourceRegistry()
	reg.Register(&fakeSource{})
	return reg
}

// stubStore is a programmable in-memory Store suitable for
// exercising the admin handler without a database.
type stubStore struct {
	items     map[string]enrichment.Rule
	listErr   error
	getErr    error
	createErr error
	updateErr error
	deleteErr error
}

func newStubStore() *stubStore {
	return &stubStore{items: map[string]enrichment.Rule{}}
}

func (s *stubStore) List(_ context.Context, connection, tool string, enabledOnly bool) ([]enrichment.Rule, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	out := make([]enrichment.Rule, 0, len(s.items))
	for _, r := range s.items {
		if connection != "" && r.ConnectionName != connection {
			continue
		}
		if tool != "" && r.ToolName != tool {
			continue
		}
		if enabledOnly && !r.Enabled {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *stubStore) Get(_ context.Context, id string) (*enrichment.Rule, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	r, ok := s.items[id]
	if !ok {
		return nil, enrichment.ErrRuleNotFound
	}
	return &r, nil
}

func (s *stubStore) Create(_ context.Context, r enrichment.Rule) (enrichment.Rule, error) {
	if s.createErr != nil {
		return enrichment.Rule{}, s.createErr
	}
	if r.ID == "" {
		r.ID = "stub-" + r.ConnectionName + "-" + r.ToolName
	}
	r.CreatedAt = time.Now().UTC()
	r.UpdatedAt = r.CreatedAt
	s.items[r.ID] = r
	return r, nil
}

func (s *stubStore) Update(_ context.Context, r enrichment.Rule) (enrichment.Rule, error) {
	if s.updateErr != nil {
		return enrichment.Rule{}, s.updateErr
	}
	if _, ok := s.items[r.ID]; !ok {
		return enrichment.Rule{}, enrichment.ErrRuleNotFound
	}
	r.UpdatedAt = time.Now().UTC()
	s.items[r.ID] = r
	return r, nil
}

func (s *stubStore) Delete(_ context.Context, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	if _, ok := s.items[id]; !ok {
		return enrichment.ErrRuleNotFound
	}
	delete(s.items, id)
	return nil
}

func bodyJSON(t *testing.T, tool string) []byte {
	t.Helper()
	b, err := json.Marshal(ruleBody{
		ToolName:     tool,
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
		Enabled:      true,
	})
	require.NoError(t, err)
	return b
}

func TestListEnrichmentRules_Empty(t *testing.T) {
	h := routes(newStubStore(), nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var rules []enrichment.Rule
	require.NoError(t, json.NewDecoder(w.Body).Decode(&rules))
	assert.Empty(t, rules)
}

func TestListEnrichmentRules_FiltersByConnection(t *testing.T) {
	store := newStubStore()
	store.items["1"] = enrichment.Rule{ID: "1", ConnectionName: "crm", ToolName: "a", Enabled: true}
	store.items["2"] = enrichment.Rule{ID: "2", ConnectionName: "marketing", ToolName: "b", Enabled: true}
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var rules []enrichment.Rule
	require.NoError(t, json.NewDecoder(w.Body).Decode(&rules))
	assert.Len(t, rules, 1)
	assert.Equal(t, "crm", rules[0].ConnectionName)
}

func TestListEnrichmentRules_ListError(t *testing.T) {
	store := newStubStore()
	store.listErr = errors.New("db down")
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestCreateEnrichmentRule_Success(t *testing.T) {
	store := newStubStore()
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/crm/enrichment-rules",
		bytes.NewReader(bodyJSON(t, "crm__get_contact")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code)

	var created enrichment.Rule
	require.NoError(t, json.NewDecoder(w.Body).Decode(&created))
	assert.Equal(t, "crm", created.ConnectionName)
	assert.Equal(t, "crm__get_contact", created.ToolName)
	assert.True(t, created.Enabled)
	assert.NotEmpty(t, created.ID)
}

func TestCreateEnrichmentRule_ValidationError(t *testing.T) {
	store := newStubStore()
	h := routes(store, nil)

	// Body missing enrich_action.operation
	bad, _ := json.Marshal(ruleBody{
		ToolName:     "crm__x",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino},
	})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/crm/enrichment-rules",
		bytes.NewReader(bad))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEnrichmentRule_BadJSON(t *testing.T) {
	h := routes(newStubStore(), nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/crm/enrichment-rules",
		bytes.NewReader([]byte("{bad")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEnrichmentRule_StoreError(t *testing.T) {
	store := newStubStore()
	store.createErr = errors.New("db down")
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/crm/enrichment-rules",
		bytes.NewReader(bodyJSON(t, "crm__x")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestGetEnrichmentRule_Success(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "crm", ToolName: "x"}
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
}

func TestGetEnrichmentRule_NotFound(t *testing.T) {
	h := routes(newStubStore(), nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules/missing", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestGetEnrichmentRule_ConnectionMismatchIs404(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "marketing", ToolName: "x"}
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestGetEnrichmentRule_StoreError(t *testing.T) {
	store := newStubStore()
	store.getErr = errors.New("db down")
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules/x", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestUpdateEnrichmentRule_Success(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{
		ID: "abc", ConnectionName: "crm", ToolName: "x",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
		Enabled:      true,
	}
	h := routes(store, nil)

	body, _ := json.Marshal(ruleBody{
		ToolName:     "x",
		Description:  "updated",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
		Enabled:      false,
	})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc",
		bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "updated", store.items["abc"].Description)
	assert.False(t, store.items["abc"].Enabled)
}

func TestUpdateEnrichmentRule_NotFound(t *testing.T) {
	h := routes(newStubStore(), nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/missing",
		bytes.NewReader(bodyJSON(t, "x")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestUpdateEnrichmentRule_ConnectionMismatchIs404(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "marketing", ToolName: "x"}
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc",
		bytes.NewReader(bodyJSON(t, "x")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestUpdateEnrichmentRule_BadJSON(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "crm"}
	h := routes(store, nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc",
		bytes.NewReader([]byte("{bad")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEnrichmentRule_ValidationError(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{
		ID: "abc", ConnectionName: "crm", ToolName: "x",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
	}
	h := routes(store, nil)

	bad, _ := json.Marshal(ruleBody{
		ToolName: "",
	})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc",
		bytes.NewReader(bad))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEnrichmentRule_GetStoreError(t *testing.T) {
	store := newStubStore()
	store.getErr = errors.New("db down")
	h := routes(store, nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc",
		bytes.NewReader(bodyJSON(t, "x")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestUpdateEnrichmentRule_UpdateStoreError(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{
		ID: "abc", ConnectionName: "crm", ToolName: "x",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
	}
	store.updateErr = errors.New("db down")
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc",
		bytes.NewReader(bodyJSON(t, "x")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestDeleteEnrichmentRule_Success(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "crm"}
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodDelete, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
	_, stillThere := store.items["abc"]
	assert.False(t, stillThere)
}

func TestDeleteEnrichmentRule_NotFound(t *testing.T) {
	h := routes(newStubStore(), nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodDelete, "/api/v1/admin/gateway/connections/crm/enrichment-rules/missing", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestDeleteEnrichmentRule_ConnectionMismatchIs404(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "marketing"}
	h := routes(store, nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodDelete, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestDeleteEnrichmentRule_GetStoreError(t *testing.T) {
	store := newStubStore()
	store.getErr = errors.New("db down")
	h := routes(store, nil)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodDelete, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestDeleteEnrichmentRule_DeleteStoreError(t *testing.T) {
	store := newStubStore()
	store.items["abc"] = enrichment.Rule{ID: "abc", ConnectionName: "crm"}
	store.deleteErr = errors.New("db down")
	h := routes(store, nil)

	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodDelete, "/api/v1/admin/gateway/connections/crm/enrichment-rules/abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

type fakeSource struct{}

func (*fakeSource) Name() string         { return enrichment.SourceTrino }
func (*fakeSource) Operations() []string { return []string{"query"} }
func (*fakeSource) Execute(_ context.Context, _ string, params map[string]any) (any, error) {
	return map[string]any{"echo": params}, nil
}

func TestDryRunEnrichmentRule_Success(t *testing.T) {
	store := newStubStore()
	store.items["rule-1"] = enrichment.Rule{
		ID: "rule-1", ConnectionName: "crm", ToolName: "crm__get",
		EnrichAction: enrichment.Action{
			Source: enrichment.SourceTrino, Operation: "query",
			Parameters: map[string]any{
				"sql_template": "SELECT 1",
				"email":        "$.response.email",
			},
		},
		MergeStrategy: enrichment.Merge{Kind: enrichment.MergePath, Path: "extra"},
		Enabled:       true,
	}
	h := routes(store, fakeSources())

	body, _ := json.Marshal(sample{
		Args:     map[string]any{"id": 7},
		Response: map[string]any{"email": "x@x.com"},
		User:     sampleUser{ID: "u-1", Email: "u@x.com"},
	})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost,
		"/api/v1/admin/gateway/connections/crm/enrichment-rules/rule-1/dry-run",
		bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var resp dryRunResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))

	merged, ok := resp.Response.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "x@x.com", merged["email"])
	require.Contains(t, merged, "extra")
	require.Len(t, resp.Fired, 1)
	assert.Equal(t, "rule-1", resp.Fired[0].RuleID)
}

func TestDryRunEnrichmentRule_NotFound(t *testing.T) {
	h := routes(newStubStore(), fakeSources())
	body, _ := json.Marshal(sample{})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost,
		"/api/v1/admin/gateway/connections/crm/enrichment-rules/missing/dry-run",
		bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestDryRunEnrichmentRule_ConnectionMismatchIs404(t *testing.T) {
	store := newStubStore()
	store.items["rule-1"] = enrichment.Rule{
		ID: "rule-1", ConnectionName: "marketing", ToolName: "x",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
		Enabled:      true,
	}
	h := routes(store, fakeSources())
	body, _ := json.Marshal(sample{})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost,
		"/api/v1/admin/gateway/connections/crm/enrichment-rules/rule-1/dry-run",
		bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestDryRunEnrichmentRule_BadJSON(t *testing.T) {
	store := newStubStore()
	store.items["rule-1"] = enrichment.Rule{
		ID: "rule-1", ConnectionName: "crm", ToolName: "x",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
		Enabled:      true,
	}
	h := routes(store, fakeSources())
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost,
		"/api/v1/admin/gateway/connections/crm/enrichment-rules/rule-1/dry-run",
		bytes.NewReader([]byte("{bad")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestDryRunEnrichmentRule_StoreError(t *testing.T) {
	store := newStubStore()
	store.getErr = errors.New("db down")
	h := routes(store, fakeSources())
	body, _ := json.Marshal(sample{})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost,
		"/api/v1/admin/gateway/connections/crm/enrichment-rules/rule-1/dry-run",
		bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
