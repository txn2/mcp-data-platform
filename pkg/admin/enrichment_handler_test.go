package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

// stubEnrichmentStore is a programmable in-memory Store suitable for
// exercising the admin handler without a database.
type stubEnrichmentStore struct {
	items     map[string]enrichment.Rule
	listErr   error
	getErr    error
	createErr error
	updateErr error
	deleteErr error
}

func newStubStore() *stubEnrichmentStore {
	return &stubEnrichmentStore{items: map[string]enrichment.Rule{}}
}

func (s *stubEnrichmentStore) List(_ context.Context, connection, tool string, enabledOnly bool) ([]enrichment.Rule, error) {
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

func (s *stubEnrichmentStore) Get(_ context.Context, id string) (*enrichment.Rule, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	r, ok := s.items[id]
	if !ok {
		return nil, enrichment.ErrRuleNotFound
	}
	return &r, nil
}

func (s *stubEnrichmentStore) Create(_ context.Context, r enrichment.Rule) (enrichment.Rule, error) {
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

func (s *stubEnrichmentStore) Update(_ context.Context, r enrichment.Rule) (enrichment.Rule, error) {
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

func (s *stubEnrichmentStore) Delete(_ context.Context, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	if _, ok := s.items[id]; !ok {
		return enrichment.ErrRuleNotFound
	}
	delete(s.items, id)
	return nil
}

var _ EnrichmentStore = (*stubEnrichmentStore)(nil)

func enrichmentHandler(store EnrichmentStore, mutable bool) *Handler {
	mode := "database"
	if !mutable {
		mode = "file"
	}
	return NewHandler(Deps{
		Config:          testConfig(),
		EnrichmentStore: store,
		ConfigStore:     &mockConfigStore{mode: mode},
	}, nil)
}

func TestAuthorEmailOrID(t *testing.T) {
	// nil user → empty string.
	assert.Equal(t, "", authorEmailOrID(context.Background()))

	ctxEmail := context.WithValue(context.Background(), adminUserKey, &User{Email: "e@x.com", UserID: "uid"})
	assert.Equal(t, "e@x.com", authorEmailOrID(ctxEmail))

	ctxID := context.WithValue(context.Background(), adminUserKey, &User{UserID: "uid-only"})
	assert.Equal(t, "uid-only", authorEmailOrID(ctxID))
}

func TestDryRunEnrichmentRule_NotRegisteredWhenNoEngine(t *testing.T) {
	// Without an EnrichmentEngine, the dry-run route is not registered.
	h := enrichmentHandler(newStubStore(), true)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost,
		"/api/v1/admin/gateway/connections/crm/enrichment-rules/x/dry-run", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestRegisterEnrichmentRoutes_SkipsWhenNoStore(t *testing.T) {
	// No store → routes not registered → 404
	h := enrichmentHandler(nil, true)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestRegisterEnrichmentRoutes_SkipsWhenImmutable(t *testing.T) {
	h := enrichmentHandler(newStubStore(), false)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/gateway/connections/crm/enrichment-rules", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}
