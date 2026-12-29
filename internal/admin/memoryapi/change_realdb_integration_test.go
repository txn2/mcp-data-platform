//go:build integration

package memoryapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type trailLog struct{ events []middleware.AuditEvent }

func (l *trailLog) Log(_ context.Context, ev middleware.AuditEvent) error {
	l.events = append(l.events, ev)
	return nil
}

func TestChangeAnothersRecord_RealDB(t *testing.T) {
	store, log := memory.NewPostgresStore(testdb.New(t)), &trailLog{}
	mux := http.NewServeMux()
	Register(mux, Config{Records: store, Changes: store, Actor: func(*http.Request) string { return "dana@example.com" }, Trail: adminchange.Trail{Audit: log}})
	h := basedon.Guard("/api/v1/", mux)
	const base = "/api/v1/admin/memory/records"
	send := func(method, path, version, body string) (int, recordView, string) {
		r := httptest.NewRequestWithContext(t.Context(), method, base+path, strings.NewReader(body))
		if version != "" {
			r.Header.Set("If-Match", `"`+version+`"`)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out recordView
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out, w.Body.String()
	}
	note := func(id, author, review string) {
		rec := memory.Record{
			ID: id, CreatedBy: author, Persona: "analyst", Dimension: memory.DimensionPreference, Content: "Call the tool list_tables first.",
			Category: "general", Confidence: "high", Source: "user", Status: memory.StatusActive,
		}
		if review != "" {
			rec.Dimension, rec.Metadata = memory.DimensionKnowledge, map[string]any{memory.MetaKeyInsightStatus: review}
		}
		require.NoError(t, store.Insert(t.Context(), rec))
	}
	note("anns", "ann@example.com", "")
	note("danas", "Dana@example.com", "")
	note("applied", "ann@example.com", memory.InsightStatusApplied)

	code, first, _ := send(http.MethodGet, "/anns", "", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, first.Version)
	var page recordListResponse
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, base+"?created_by=ann@example.com&dimension=preference", http.NoBody))
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
	require.Len(t, page.Data, 1)
	assert.Equal(t, first.Version, page.Data[0].Version)

	for _, body := range []string{`{}`, `not json`, `{"content":"Short"}`, `{"category":"nonsense"}`, `{"confidence":"sure"}`} {
		code, _, _ := send(http.MethodPatch, "/anns", "", body)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}
	code, now, body := send(http.MethodPatch, "/anns", first.Version, `{"content":"Call the tool search first."}`)
	require.Equal(t, http.StatusOK, code, body)
	assert.Equal(t, "Call the tool search first.", now.Content)
	assert.Equal(t, "ann@example.com", now.CreatedBy)
	by, _, _ := now.AdminChange()
	assert.Equal(t, "dana@example.com", by)

	for _, change := range []struct{ method, path, body string }{
		{http.MethodPatch, "/anns", `{"content":"Call nothing at all."}`}, {http.MethodPost, "/anns/forget", ""},
	} {
		code, _, body := send(change.method, change.path, first.Version, change.body)
		assert.Equal(t, http.StatusConflict, code)
		assert.Contains(t, body, now.Version, "the refusal names the version there is")
	}
	kept, err := store.Get(t.Context(), "anns")
	require.NoError(t, err)
	assert.Equal(t, now.Version, kept.Version(), "a refused change writes nothing")

	code, _, body = send(http.MethodPatch, "/applied", "", `{"content":"Call the tool search first."}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "memory_capture")

	code, now, _ = send(http.MethodPost, "/anns/forget", now.Version, "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, memory.StatusArchived, now.Status)
	for _, change := range []struct{ method, path, body string }{
		{http.MethodPatch, "/anns", `{"category":"correction"}`}, {http.MethodPost, "/anns/forget", ""},
	} {
		code, _, _ := send(change.method, change.path, "", change.body)
		assert.Equal(t, http.StatusConflict, code, "one that is archived is not changed")
	}
	code, now, _ = send(http.MethodPatch, "/danas", "", `{"confidence":"low"}`)
	require.Equal(t, http.StatusOK, code)
	_, _, changed := now.AdminChange()
	assert.False(t, changed, "their own memory is changed by its author")
	recorded := len(log.events)
	for _, change := range []struct{ method, path string }{{http.MethodGet, "/none"}, {http.MethodPatch, "/none"}, {http.MethodPost, "/none/forget"}} {
		code, _, _ := send(change.method, change.path, "", `{"confidence":"low"}`)
		assert.Equal(t, http.StatusNotFound, code)
	}
	assert.Len(t, log.events, recorded)
	assert.Equal(t, toolCorrect, log.events[0].ToolName)
	assert.Equal(t, map[string]any{"id": "anns", "created_by": "ann@example.com"}, log.events[0].Parameters, "the entry holds no text")
	assert.True(t, log.events[0].Success)
	assert.False(t, log.events[1].Success)
}
