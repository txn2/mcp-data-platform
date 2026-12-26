package waitingwire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

type insights struct {
	rows []knowledgekit.Insight
	last knowledgekit.InsightFilter
	err  error
}

func (s *insights) List(_ context.Context, f knowledgekit.InsightFilter) ([]knowledgekit.Insight, int, error) {
	s.last = f
	return s.rows, len(s.rows), s.err
}

func isAdmin(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" }

var (
	admin   = &access.User{Email: "root@example.com", Roles: []string{"admin"}}
	analyst = &access.User{Email: "lee@example.com", Roles: []string{"analyst"}}
)

// TestInsightSource_IsTheReviewQueueForAdministrators holds the insight
// entries (#2907): the pending insights, for the administrators who review
// them, each linked to the review queue.
func TestInsightSource_IsTheReviewQueueForAdministrators(t *testing.T) {
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	store := &insights{rows: []knowledgekit.Insight{{
		ID: "ins_1", CapturedBy: "lee@example.com", CreatedAt: at,
		InsightText: "  amount is gross margin before returns\nnot revenue",
	}}}
	src := InsightSource(store, isAdmin)
	got, err := entriesOf(src.Waiting(httptest.NewRequestWithContext(t.Context(), http.MethodGet, waiting.Route, http.NoBody), admin, waiting.DefaultLimit))
	require.NoError(t, err)
	require.Len(t, got, 1)
	e := got[0]
	assert.Equal(t, waiting.KindInsight, e.Kind)
	assert.Equal(t, "amount is gross margin before returns", e.Title, "the first line")
	assert.Equal(t, "lee@example.com", e.AskedBy)
	assert.True(t, e.Since.Equal(at))
	assert.Equal(t, "/portal/knowledge#review", e.Link)
	assert.Equal(t, knowledgekit.StatusPending, store.last.Status)
	assert.Equal(t, knowledgekit.MaxLimit, store.last.Limit)

	store.last = knowledgekit.InsightFilter{}
	got, err = entriesOf(src.Waiting(httptest.NewRequestWithContext(t.Context(), http.MethodGet, waiting.Route, http.NoBody), analyst, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got, "the review queue is an administrator's")
	assert.Empty(t, store.last.Status, "the store was not asked")

	store.err = errors.New("down")
	_, err = src.Waiting(httptest.NewRequestWithContext(t.Context(), http.MethodGet, waiting.Route, http.NoBody), admin, waiting.DefaultLimit)
	require.Error(t, err)
}

// TestNew_ServesTheInsightsWhenThereIsAStore holds the assembly: the list
// carries the insight source with a store and none without one.
func TestNew_ServesTheInsightsWhenThereIsAStore(t *testing.T) {
	count := func(svc *waiting.Service) int {
		mux := http.NewServeMux()
		svc.Register(mux)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, waiting.Route, http.NoBody)
		req = req.WithContext(access.ContextWithUser(req.Context(), admin))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		var res waiting.Result
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
		return res.Total
	}
	store := &insights{rows: []knowledgekit.Insight{{ID: "ins_1", InsightText: "x"}}}
	assert.Equal(t, 1, count(New(store, isAdmin)))
	assert.Equal(t, 0, count(New(nil, isAdmin)))
	assert.Equal(t, 0, count(New(store, nil)))
}

func TestFirstLine(t *testing.T) {
	assert.Equal(t, "short", firstLine(" short ", 10))
	long := strings.Repeat("é", 12)
	assert.Equal(t, strings.Repeat("é", 9)+"…", firstLine(long, 10))
}

// entriesOf is what a source lists, once its number was checked against it.
func entriesOf(found waiting.Found, err error) ([]waiting.Entry, error) {
	if err == nil && found.Total != len(found.Entries) {
		return nil, fmt.Errorf("a source lists %d entries and counts %d", len(found.Entries), found.Total)
	}
	return found.Entries, err
}
