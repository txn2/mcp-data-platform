package basedon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

var changed = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// save stands for a route whose handler knows a refused write only as a
// failure, over a store whose current version is 7.
func save(w http.ResponseWriter, r *http.Request) {
	if err := Check(r.Context(), "7", "dana@example.com", changed); err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "storing failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func send(t *testing.T, method, path, version string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody)
	if version != "" {
		r.Header.Set(Header, version)
	}
	w := httptest.NewRecorder()
	Guard("/api/v1/", http.HandlerFunc(save)).ServeHTTP(w, r)
	return w
}

func TestTheSecondSaveIsToldWhoWasFirst(t *testing.T) {
	w := send(t, http.MethodPut, "/api/v1/x", `"6"`)
	require.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
	var got Conflict
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got), "one body, not two")
	assert.Equal(t, httpjson.ProblemTypePrefix+Code, got.Type)
	assert.Equal(t, "dana@example.com", got.ChangedBy)
	assert.Equal(t, []string{"6", "7"}, []string{got.Version, got.LatestVersion})
	assert.True(t, changed.Equal(*got.ChangedAt))
	assert.Equal(t, "this was changed by dana@example.com since you opened it", got.Detail)
}

func TestASaveOfTheCurrentVersionGoesThrough(t *testing.T) {
	for _, version := range []string{"7", `"7"`, `W/"7"`} {
		w := send(t, http.MethodPut, "/api/v1/x", version)
		assert.Equal(t, http.StatusOK, w.Code, version)
		assert.Equal(t, "1", w.Header().Get(CheckedHeader))
	}
}

func TestWithoutAVersionNothingIsCompared(t *testing.T) {
	for _, w := range []*httptest.ResponseRecorder{
		send(t, http.MethodPut, "/api/v1/x", ""), send(t, http.MethodGet, "/api/v1/x", "6"), send(t, http.MethodPut, "/files/x", "6"),
	} {
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, w.Header().Get(CheckedHeader))
	}
	_, ok := Version(context.Background())
	assert.False(t, ok)
}

func TestWith(t *testing.T) {
	ctx := With(context.Background(), "6")
	v, ok := Version(ctx)
	assert.True(t, ok)
	assert.Equal(t, "6", v)
	require.Error(t, Check(ctx, "7", "", time.Time{}))
	assert.False(t, Write(httptest.NewRecorder(), context.Canceled))
	w := httptest.NewRecorder()
	require.True(t, Write(w, Check(ctx, "7", "", time.Time{})))
	assert.NotContains(t, w.Body.String(), "changed_at")
}
