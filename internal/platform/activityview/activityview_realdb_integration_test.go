//go:build integration

package activityview

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

func TestOverview_IsOnesOwnAndCompared_RealDB(t *testing.T) {
	db, compiled := testdb.Compiling(t)
	store := auditpg.New(db, auditpg.Config{})
	now := time.Now().UTC()
	n := 0
	log := func(user, tool string, ago time.Duration, ms int64, ok bool, category string) {
		n++
		require.NoError(t, store.Log(context.Background(), audit.Event{
			ID: fmt.Sprintf("evt-%02d", n), Timestamp: now.Add(-ago), SessionID: "dps_1", UserID: user, ToolName: tool,
			Purpose: "Reason " + tool, Success: ok, ErrorCategory: category, DurationMS: ms,
		}))
	}
	log("ann", "search", 10*time.Minute, 100, true, "")
	log("ann", "trino_query", 11*time.Minute, 300, true, "")
	log("ann", "trino_query", 12*time.Minute, 900, false, "upstream_error")
	log("ann", "run_script", 13*time.Minute, 200, false, audit.CategoryInputRequired)
	log("ann", "search", 80*time.Minute, 5000, true, "")
	log("ben", "secret_tool", 10*time.Minute, 90000, false, "x")
	_, err := db.Exec(`INSERT INTO call_records (event_id, kind, tool_name) VALUES ('evt-03', 'sql', 'trino_query')`)
	require.NoError(t, err)

	mux := http.NewServeMux()
	Mount(mux, Deps{
		DB: db, RetentionDays: 90, Title: func(_ context.Context, tool string) string { return "Title of " + tool },
		Wrap: func(h http.Handler) http.Handler { return h }, Caller: func(r *http.Request) string { return r.Header.Get("X-User") },
	})
	get := func(user, at string) (o Overview) {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/activity/summary?f.at="+at, http.NoBody)
		r.Header.Set("X-User", user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &o))
		return o
	}
	o := get("ann", "1h")
	assert.Equal(t, []int{4, 1}, []int{o.Total.Calls, o.Total.Failed}, "a call held for a person did not fail")
	require.NotNil(t, o.Total.Median)
	assert.InDelta(t, 250, *o.Total.Median, 0.1)
	require.NotNil(t, o.Before)
	assert.Equal(t, 1, o.Before.Calls)
	sum := 0
	for _, p := range o.Parts {
		sum += p.Calls
	}
	assert.Equal(t, 4, sum)
	assert.Equal(t, []Tool{{"trino_query", "Title of trino_query", 2, 1}, {"run_script", "Title of run_script", 1, 0}, {"search", "Title of search", 1, 0}}, o.Tools)
	assert.Equal(t, 3, o.ToolCount)
	require.Len(t, o.Slowest, 4)
	assert.Equal(t, int64(900), o.Slowest[0].DurationMS)
	assert.Equal(t, "Title of trino_query", o.Slowest[0].Title)
	assert.NotEmpty(t, o.Slowest[0].CallID)
	assert.Empty(t, o.Slowest[1].CallID)
	assert.True(t, o.Ever)

	o = get("cara", "7d")
	assert.False(t, o.Ever)
	assert.Zero(t, o.Total.Calls)
	assert.Nil(t, o.Total.Median)
	assert.Len(t, o.Parts, 7)
	assert.True(t, o.Parts[6].To.Equal(o.To), "today ends now")
	assert.Empty(t, compiled.Reading(mine), "adding up a person's calls is not compiled")
}
