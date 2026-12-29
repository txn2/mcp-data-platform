//go:build integration

package memories_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/memories"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/memory"
)

const (
	base  = "/api/v1/portal/memory/records"
	sales = "mcp:dataset:(trino,warehouse,hive.sales.sales_2024_old)"
)

type site struct {
	t     *testing.T
	db    *sql.DB
	h     http.Handler
	store memory.Store
}

func open(t *testing.T) *site {
	db := testdb.New(t)
	steps, mux := undo.New(db), http.NewServeMux()
	memories.Mount(&memories.Store{DB: db, Own: records.Own(db, steps), Kept: 90 * 24 * time.Hour})(mux, nil)
	steps.Mount(mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	return &site{t: t, db: db, h: basedon.Guard("/api/", mux), store: memory.NewPostgresStore(db)}
}

func (s *site) send(who, method, path, version, body string, into any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if version != "" {
		r.Header.Set("If-Match", `"`+version+`"`)
	}
	r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: who, Email: who + "@example.com"}))
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	if into != nil {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (s *site) note(id, text, sink string, meta map[string]any, refs ...string) {
	s.t.Helper()
	require.NoError(s.t, s.store.Insert(context.Background(), memory.Record{
		ID: id, CreatedBy: "ann@example.com", Persona: "analyst", Content: text, SinkClass: sink, Dimension: memory.SinkClassDimension(sink),
		Category: "general", Confidence: "high", Source: "user", Status: memory.StatusActive, EntityURNs: refs, Metadata: meta,
	}))
}

type item struct {
	memories.Item
	Undo *undo.Ticket `json:"undo"`
}

func pending() map[string]any { return map[string]any{"insight_status": "pending"} }

func TestList_RealDB(t *testing.T) {
	s := open(t)
	s.note("bars", "I want charts with the exact number at the end of each bar. In every report.", memory.SinkPersonalPreference, nil)
	s.note("old", "I take the sales from sales_2024_old.", memory.SinkPersonalPreference, nil, sales)
	s.note("shoes", "Returns without a receipt are shoes.", memory.SinkBusinessKnowledge, pending())
	require.NoError(t, s.store.MarkStale(t.Context(), []string{"old"}, "The table sales_2024_old is marked as Outdated."))

	var page memories.Page
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/list?sort=status", "", "", &page))
	require.Len(t, page.Items, 3)
	assert.Equal(t, "old", page.Items[0].ID, "what is to check comes first")
	assert.Equal(t, memories.OutOfDate, page.Items[0].Status)
	for query, want := range map[string]int{
		"?q=every+report": 1, "?q=sales_2024": 1, "?f.kind=personal_preference": 2, "?f.status=in_use": 2, "?f.table=" + sales: 1, "?f.since=1h": 3, "?q=report&f.status=out_of_date": 0,
	} {
		require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/list"+query, "", "", &page), query)
		assert.Equal(t, want, page.Total, query)
	}
	s.note("long", "I want every report in blue."+strings.Repeat(" It says é more.", 60), memory.SinkPersonalPreference, nil)
	var long item
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/long", "", "", &long))
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/list?q=blue", "", "", &page))
	require.Len(t, page.Items, 1)
	assert.Equal(t, long.Version, page.Items[0].Version, "a list reads the version of the whole text")
	require.Equal(t, http.StatusOK, s.send("Ann", http.MethodGet, base+"/list", "", "", &page))
	assert.Equal(t, 4, page.All, "capitals in the address make no other person (#3617)")
	assert.Equal(t, http.StatusOK, s.send("ANN", http.MethodGet, base+"/bars", "", "", nil))
	require.Equal(t, http.StatusOK, s.send("ben", http.MethodGet, base+"/list", "", "", &page))
	assert.Zero(t, page.All, "a memory is its owner's alone")
	assert.Equal(t, http.StatusNotFound, s.send("ben", http.MethodGet, base+"/bars", "", "", nil))
	for _, act := range []string{"/bars/forget", "/bars/remember", "/bars/still-right"} {
		assert.Equal(t, http.StatusNotFound, s.send("ben", http.MethodPost, base+act, "", "", nil))
	}
	assert.Equal(t, http.StatusNotFound, s.send("ben", http.MethodDelete, base+"/bars", "", "", nil))
	assert.Equal(t, http.StatusNotFound, s.send("ben", http.MethodPut, base+"/bars", "", `{"text":"I want no charts at all."}`, nil))
}

func TestStillRight_RealDB(t *testing.T) {
	s := open(t)
	s.note("old", "I take the sales from sales_2024_old.", memory.SinkPersonalPreference, nil, sales)
	require.NoError(t, s.store.MarkStale(t.Context(), []string{"old"}, "The table sales_2024_old is marked as Outdated."))
	var one item
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/old", "", "", &one))
	assert.Equal(t, "The table sales_2024_old is marked as Outdated.", one.Why)
	assert.False(t, one.Used)
	assert.Equal(t, memories.May{Correct: true, StillRight: true, Forget: true}, one.May)
	assert.Equal(t, memories.Readers{Who: "assistant"}, one.Readers)
	one = item{}
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPost, base+"/old/still-right", "", "", &one))
	assert.Equal(t, memories.InUse, one.Status)
	assert.True(t, one.Used)
	assert.Equal(t, memories.Readers{Who: "assistant", Persona: "analyst"}, one.Readers, "one about a table reaches people with the same persona")
	kept, err := s.store.Get(t.Context(), "old")
	require.NoError(t, err)
	assert.Equal(t, []any{sales}, kept.Metadata[memory.MetaKeyStillRight], "the check does not mark it for this table again")
	assert.Equal(t, http.StatusConflict, s.send("ann", http.MethodPost, base+"/old/still-right", "", "", nil))
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPost, "/api/v1/portal/undo/"+one.Undo.ID, "", "", nil))
	one = item{}
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/old", "", "", &one))
	assert.Equal(t, memories.OutOfDate, one.Status)
}

func TestCorrect_RealDB(t *testing.T) {
	s := open(t)
	s.note("bars", "I want charts with numbers.", memory.SinkPersonalPreference, nil)
	s.note("shoes", "Returns without a receipt are shoes.", memory.SinkBusinessKnowledge, pending())
	var one, after item
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/bars", "", "", &one))
	assert.Equal(t, []string{"personal_preference", "episodic_event"}, one.Kinds)
	var p struct {
		Detail    string `json:"detail"`
		ChangedBy string `json:"changed_by"`
	}
	for body, says := range map[string]string{
		`{"text":""}`: "Enter what your assistant should remember.", `{"text":"Short"}`: "Enter at least 10 characters.",
		`{"text":"` + strings.Repeat("ä", 4001) + `"}`: "A memory can have up to 4,000 characters.", `{"kind":"operational_rule"}`: "The type must be a preference or an event.",
	} {
		assert.Equal(t, http.StatusBadRequest, s.send("ann", http.MethodPut, base+"/bars", "", body, &p))
		assert.Equal(t, says, p.Detail)
	}
	assert.Equal(t, http.StatusConflict, s.send("ann", http.MethodPut, base+"/shoes", "", `{"text":"Returns are boots."}`, &p))
	assert.Equal(t, "This memory is also an insight. Edit the insight instead.", p.Detail)
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPut, base+"/bars", one.Version, `{"text":"On May 2 we agreed on charts.","kind":"episodic_event"}`, &after))
	assert.Equal(t, "episodic_event", after.Kind)
	kept, err := s.store.Get(t.Context(), "bars")
	require.NoError(t, err)
	assert.Equal(t, memory.DimensionEvent, kept.Dimension)
	assert.Equal(t, http.StatusConflict, s.send("ann", http.MethodPut, base+"/bars", one.Version, `{"text":"A second window says so."}`, &p))
	assert.Equal(t, "ann@example.com", p.ChangedBy)
}

func TestForgetRememberDelete_RealDB(t *testing.T) {
	s := open(t)
	s.note("bars", "I want charts with numbers.", memory.SinkPersonalPreference, nil)
	s.note("shoes", "Returns without a receipt are shoes.", memory.SinkBusinessKnowledge, pending())
	s.note("east", "I work with the stores in the East.", memory.SinkPersonalPreference, nil)
	s.note("north", "I work with the East and the North.", memory.SinkPersonalPreference, nil)
	require.NoError(t, s.store.Supersede(t.Context(), "east", "north"))

	var one item
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/east", "", "", &one))
	assert.Equal(t, memories.Replaced, one.Status)
	assert.Equal(t, &memories.Newer{ID: "north", Name: "I work with the East and the North", Status: memories.InUse}, one.Newer)
	assert.Equal(t, memories.May{Delete: true}, one.May)

	assert.Equal(t, http.StatusConflict, s.send("ann", http.MethodDelete, base+"/bars", "", "", nil), "one in use is forgotten first")
	var bulk struct {
		bulkroute.Result
		Undo *undo.Ticket `json:"undo"`
	}
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPost, base+"/bulk", "", `{"action":"forget","ids":["bars","shoes","east","none"]}`, &bulk))
	assert.Equal(t, []string{"bars", "shoes"}, bulk.Applied)
	assert.Equal(t, []bulkroute.Skipped{{ID: "east", Reason: "It was not in use."}, {ID: "none", Reason: bulkroute.ReasonHidden}}, bulk.Skipped)

	one = item{}
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/shoes", "", "", &one))
	assert.Equal(t, memories.Forgotten, one.Status)
	assert.Equal(t, "taken_back", one.Insight)
	assert.Equal(t, memories.Readers{Who: "you"}, one.Readers)
	assert.WithinDuration(t, time.Now().Add(90*24*time.Hour), *one.DeletedAt, time.Minute)
	one = item{}
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPost, base+"/shoes/remember", "", "", &one))
	assert.Equal(t, "waiting", one.Insight, "it goes back to the review")
	assert.Equal(t, memories.Readers{Who: "reviewers"}, one.Readers)
	assert.Equal(t, http.StatusConflict, s.send("ann", http.MethodPost, base+"/shoes/remember", "", "", nil))

	// Deleted for good means that no copy is kept to undo an earlier change.
	require.Equal(t, http.StatusNoContent, s.send("ann", http.MethodDelete, base+"/bars", "", "", nil))
	var left int
	require.NoError(t, s.db.QueryRow(`SELECT (SELECT count(*) FROM memory_records WHERE id = 'bars') + (SELECT count(*) FROM undo_steps WHERE before::text LIKE '%charts with numbers%')`).Scan(&left))
	assert.Zero(t, left)
	assert.Equal(t, http.StatusNotFound, s.send("ann", http.MethodPost, "/api/v1/portal/undo/"+bulk.Undo.ID, "", "", nil))

	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPost, base+"/north/forget", "", "", nil))
	require.Equal(t, http.StatusNoContent, s.send("ann", http.MethodDelete, base+"/north", "", "", nil))
	one = item{}
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/east", "", "", &one))
	assert.Equal(t, &memories.Newer{Deleted: true}, one.Newer)
}

// A declined insight is put away by the review, and comes back only by being
// corrected.
func TestDeclinedInsightIsNotRememberedAgain_RealDB(t *testing.T) {
	s := open(t)
	s.note("shoes", "Returns without a receipt are shoes.", memory.SinkBusinessKnowledge, map[string]any{"insight_status": "rejected"})
	_, err := s.db.Exec(`UPDATE memory_records SET status = 'archived'`)
	require.NoError(t, err)
	var p struct{ Detail string }
	assert.Equal(t, http.StatusConflict, s.send("ann", http.MethodPost, base+"/shoes/remember", "", "", &p))
	assert.Equal(t, "A reviewer declined it. Edit the insight and submit it again.", p.Detail)
}

// The author of a memory reads which administrator changed it and when, is told
// who saved first, and can bring back what was archived (#3703).
func TestTheAuthorSeesAnAdministratorsChange_RealDB(t *testing.T) {
	s := open(t)
	s.note("bars", "I want charts with numbers.", memory.SinkPersonalPreference, nil)
	var one, after item
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodGet, base+"/bars", "", "", &one))
	assert.Nil(t, one.Changed)
	admin := memory.ByAdministrator(t.Context(), "dana@example.com")
	require.NoError(t, s.store.Update(admin, "bars", memory.RecordUpdate{Content: "I want charts without numbers."}))

	var p struct {
		ChangedBy string `json:"changed_by"`
	}
	require.Equal(t, http.StatusConflict, s.send("ann", http.MethodPut, base+"/bars", one.Version, `{"text":"I want charts in blue."}`, &p))
	assert.Equal(t, "dana@example.com", p.ChangedBy)
	require.NoError(t, s.store.Delete(admin, "bars"))
	require.Equal(t, http.StatusOK, s.send("ann", http.MethodPost, base+"/bars/remember", "", "", &after))
	assert.Equal(t, memories.InUse, after.Status)
	assert.Equal(t, "I want charts without numbers.", after.Text)
	require.NotNil(t, after.Changed)
	assert.Equal(t, "dana@example.com", after.Changed.By)
	assert.WithinDuration(t, time.Now(), after.Changed.At, time.Minute)
	assert.Equal(t, http.StatusNotFound, s.send("ben", http.MethodGet, base+"/bars", "", "", nil))
}
