package admin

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

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// retiringInsightStore is the admin mock with the supersede write.
type retiringInsightStore struct {
	*mockInsightStore
	retired []knowledge.Retirement
	err     error
}

func (s *retiringInsightStore) MarkSuperseded(_ context.Context, _ string, r knowledge.Retirement) error {
	if s.err != nil {
		return s.err
	}
	s.retired = append(s.retired, r)
	return nil
}

// slugPages is a page reverter holding one page by slug.
type slugPages struct{ slug string }

func (slugPages) Get(context.Context, string) (*knowledgepage.Page, error) {
	return nil, knowledgepage.ErrNotFound
}

func (p slugPages) GetBySlug(_ context.Context, slug string) (*knowledgepage.Page, error) {
	if slug == p.slug {
		return &knowledgepage.Page{ID: "kp_1", Slug: slug}, nil
	}
	return nil, knowledgepage.ErrNotFound
}

func (slugPages) Update(context.Context, string, knowledgepage.Update) error { return nil }
func (slugPages) SoftDelete(context.Context, string) error                   { return nil }
func (slugPages) ReplaceEntityRefsBySource(context.Context, string, string, []knowledgepage.EntityRef) error {
	return nil
}

func putSupersede(kh *KnowledgeHandler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
		"/api/v1/admin/knowledge/insights/ins-1/status", strings.NewReader(body))
	req.SetPathValue("id", "ins-1")
	w := httptest.NewRecorder()
	kh.UpdateInsightStatus(w, req)
	return w
}

func TestUpdateInsightStatus_Supersede(t *testing.T) {
	applied := func() *retiringInsightStore {
		return &retiringInsightStore{mockInsightStore: &mockInsightStore{
			getResult: &knowledge.Insight{ID: "ins-1", Status: knowledge.StatusApplied},
		}}
	}

	t.Run("an applied insight is superseded with its replacement and note", func(t *testing.T) {
		store := applied()
		kh := NewKnowledgeHandler(store, nil, nil, slugPages{slug: "orders-export"}, nil, nil)
		w := putSupersede(kh, `{"status":"superseded","review_notes":"hourly now","superseded_by":"mcp:knowledge_page:orders-export"}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Len(t, store.retired, 1)
		assert.Equal(t, "hourly now", store.retired[0].Notes)
		assert.Equal(t, "mcp:knowledge_page:orders-export", store.retired[0].SupersededBy)
		assert.Zero(t, store.updateStatusCalled, "the supersede is its own write")
		assert.Positive(t, store.getCalled)
	})

	cases := []struct {
		name  string
		store func() *retiringInsightStore
		body  string
		code  int
	}{
		{"a missing replacement page", applied, `{"status":"superseded","superseded_by":"mcp:knowledge_page:gone"}`, http.StatusBadRequest},
		{"a rejected insight", func() *retiringInsightStore {
			return &retiringInsightStore{mockInsightStore: &mockInsightStore{
				getResult: &knowledge.Insight{ID: "ins-1", Status: knowledge.StatusRejected},
			}}
		}, `{"status":"superseded"}`, http.StatusConflict},
		{"an unknown insight", func() *retiringInsightStore {
			return &retiringInsightStore{mockInsightStore: &mockInsightStore{getErr: errors.New("missing")}}
		}, `{"status":"superseded"}`, http.StatusNotFound},
		{"a write failure", func() *retiringInsightStore {
			s := applied()
			s.err = errors.New("db down")
			return s
		}, `{"status":"superseded"}`, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kh := NewKnowledgeHandler(tc.store(), nil, nil, slugPages{slug: "orders-export"}, nil, nil)
			w := putSupersede(kh, tc.body)
			assert.Equal(t, tc.code, w.Code, w.Body.String())
		})
	}

	t.Run("a store that cannot supersede", func(t *testing.T) {
		store := &mockInsightStore{getResult: &knowledge.Insight{ID: "ins-1", Status: knowledge.StatusApplied}}
		w := putSupersede(NewKnowledgeHandler(store, nil, nil, nil, nil, nil), `{"status":"superseded"}`)
		assert.Equal(t, http.StatusNotImplemented, w.Code)
	})
}

func TestUpdateInsightStatus_TheVersionThatWasRead(t *testing.T) {
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	for _, status := range []string{"approved", "rejected", "superseded"} {
		store := &retiringInsightStore{mockInsightStore: &mockInsightStore{getResult: &knowledge.Insight{
			ID: "ins-1", Status: knowledge.StatusPending, Version: "b2", ChangedBy: "sam@example.com", ChangedAt: at,
		}}}
		kh := NewKnowledgeHandler(store, nil, nil, nil, nil, nil)
		w := putSupersede(kh, `{"status":"`+status+`","version":"a1"}`)
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		var said basedon.Conflict
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &said))
		assert.Equal(t, []any{"a1", "b2", "sam@example.com", at}, []any{said.Version, said.LatestVersion, said.ChangedBy, *said.ChangedAt})
		assert.Empty(t, store.retired)
		for _, version := range []string{`,"version":"b2"`, ""} {
			w = putSupersede(kh, `{"status":"`+status+`"`+version+`}`)
			assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		}
	}
}
