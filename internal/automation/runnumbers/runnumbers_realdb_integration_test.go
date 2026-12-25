//go:build integration

package runnumbers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	jane = "jane@example.com"
	sam  = "sam@example.com"
)

type world struct {
	t   *testing.T
	db  *sql.DB
	mux *http.ServeMux
	ids map[string]string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), ids: map[string]string{}}
	Mount(w.mux, "/api/v1/admin", func(h http.Handler) http.Handler { return h }, w.db)
	for name, owner := range map[string]string{"weekly": jane, "stock": jane, "check": sam} {
		var id string
		require.NoError(t, w.db.QueryRow(`INSERT INTO scripts (name, display_name, owner_email) VALUES ($1, initcap($1), $2) RETURNING id::text`, name, owner).Scan(&id))
		w.exec(`INSERT INTO script_versions (script_id, version) VALUES ($1, 1)`, id)
		w.ids[name] = id
	}
	return w
}

func (w *world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(stmt, args...)
	require.NoError(w.t, err)
}

func (w *world) raw(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
	return rec
}

func (w *world) run(id, name, status, trigger, by, text string, ago time.Duration, ms int) {
	w.t.Helper()
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, error, requested_by, created_at, started_at, finished_at,
			heartbeat_at, locked_until, metrics, progress_message, progress_done, progress_total, request_id)
		SELECT $1, $2::uuid, v.id, 1, $3::text, $4, $5, $6, $7::timestamptz, $7::timestamptz, CASE WHEN $3::text IN ('running', 'pending', 'waiting') THEN NULL ELSE $7::timestamptz END,
			NOW(), NOW() + INTERVAL '1 hour', jsonb_build_object('duration_ms', $8::int), 'secret-progress', 1, 2, CASE WHEN $3::text = 'waiting' THEN 'apr_secret' END
		  FROM script_versions v WHERE v.script_id = $2::uuid`, id, w.ids[name], status, trigger, text, by, time.Now().Add(-ago), ms)
}

func TestNumbers_RealDB(t *testing.T) {
	w := newWorld(t)
	w.run("n1", "weekly", "succeeded", "schedule", jane, "", time.Minute, 1000)
	w.run("n2", "weekly", "failed", "schedule", jane, "Error: x", 2*time.Minute, 3000)
	w.run("n3", "stock", "skipped_overlap", "schedule", jane, "x", 3*time.Minute, 0)
	w.run("n4", "check", "running", "portal", sam, "", 4*time.Minute, 0)
	w.run("n5", "check", "canceled", "portal", sam, "", 26*time.Hour, 500)
	w.run("n6", "check", "failed", "portal", sam, "", 27*time.Hour, 500)
	var schedule string
	require.NoError(t, w.db.QueryRow(`INSERT INTO script_schedules (script_id, cron_spec) VALUES ($1, '@hourly') RETURNING id::text`, w.ids["weekly"]).Scan(&schedule))
	w.exec(`UPDATE script_runs SET schedule_id = $1 WHERE id IN ('n1', 'n2')`, schedule)
	w.exec(`UPDATE script_schedules SET missed_fires = missed_fires + 3 WHERE id = $1`, schedule)
	w.exec(`UPDATE script_schedules SET missed_fires = missed_fires + 2, updated_at = NOW() WHERE id = $1`, schedule)
	w.exec(`UPDATE script_schedules SET updated_at = NOW() WHERE id = $1`, schedule)

	rec := w.raw("/api/v1/admin/scripts/runs/numbers?at=24h&tz=Europe/Berlin")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var got Numbers
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, 4, got.Now.Runs)
	assert.Equal(t, 1, got.Now.Failed)
	assert.Equal(t, 1, got.Now.Skipped)
	assert.Equal(t, int64(2000), *got.Now.UsualMS)
	assert.Equal(t, 2, got.Before.Runs)
	assert.Equal(t, 1, got.Before.Failed)
	assert.Equal(t, 1, got.Running)
	assert.Len(t, got.Steps, 24)
	var sum Step
	for _, s := range got.Steps {
		sum.Done, sum.Failed, sum.Skipped, sum.Other = sum.Done+s.Done, sum.Failed+s.Failed, sum.Skipped+s.Skipped, sum.Other+s.Other
	}
	assert.Equal(t, Step{Done: 1, Failed: 1, Skipped: 1, Other: 1}, sum)
	require.Len(t, got.FailedMost, 1)
	assert.Equal(t, "Weekly", got.FailedMost[0].DisplayName)
	assert.Equal(t, 2, got.FailedMost[0].Runs)
	assert.Equal(t, "Weekly", got.MostRuns[0].DisplayName)
	require.Len(t, got.Longest, 1)
	assert.Equal(t, int64(3000), got.Longest[0].LongestMS)
	require.Len(t, got.Missed, 1)
	assert.Equal(t, 5, got.Missed[0].Missed)
	assert.Equal(t, 7, got.Missed[0].Planned, "two that started and five that did not")
	assert.Equal(t, http.StatusBadRequest, w.raw("/api/v1/admin/scripts/runs/numbers?at=90d").Code)
}
