//go:build integration

package indexapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type queue struct{ indexjobs.Store }

func (queue) Kinds() []string { return []string{"portal-assets", "resources"} }

func (queue) Coverage(_ context.Context, kind string) (*indexjobs.Coverage, error) {
	if kind == "resources" {
		return &indexjobs.Coverage{Indexed: 7, Expected: 10, ExpectedKnown: true}, nil
	}
	return nil, nil
}

type provider struct{ err error }

func (p provider) Embed(context.Context, string) ([]float32, error)        { return []float32{1}, p.err }
func (provider) EmbedBatch(context.Context, []string) ([][]float32, error) { return nil, nil }
func (provider) Dimension() int                                            { return 1 }
func (provider) Kind() string                                              { return "ollama" }

type trail struct{ events []middleware.AuditEvent }

func (t *trail) Log(_ context.Context, e middleware.AuditEvent) error {
	t.events = append(t.events, e)
	return nil
}

func serve(t *testing.T, db *sql.DB, p provider) (*http.ServeMux, *trail) {
	t.Helper()
	mux, seen := http.NewServeMux(), &trail{}
	Register(mux, func(h http.Handler) http.Handler { return h }, &Config{
		DB: db, KeptDays: 14, Queue: queue{indexjobs.NewPostgresStore(db)}, Service: &Service{DB: db, Provider: p},
		Trail: adminchange.Trail{Audit: seen}, Admin: func(*http.Request) string { return "admin@example.com" },
	})
	return mux, seen
}

func call(t *testing.T, mux *http.ServeMux, method, path, body string, into any) int {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, "/api/v1/admin/index-jobs/"+path, strings.NewReader(body)))
	if into != nil && w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			SELECT 'r' || n, 'user', 'sam', 'a', n || '.pdf', 'Store manual ' || n, 'd', 'application/pdf', 1, 'k' || n, 'u' || n, 'sam', 'sam@example.com' FROM generate_series(1, 9) n`,
		`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key) VALUES ('a1', 'sam', 'Weekly sales', 'text/html', 'b', 'k')`,
		// r1 failed three times, and is put off for longer than five minutes.
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, last_error, created_at, completed_at)
			SELECT 'resources', 'r1', 'reconciler', 'failed', 5, CASE n WHEN 1 THEN 'embed failed: context deadline exceeded' ELSE 'embed failed: input length 9120 exceeds the context length of the model' END,
				NOW(), NOW() - (4 - n) * INTERVAL '1 minute' FROM generate_series(1, 3) n`,
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, last_error, completed_at) VALUES
			('resources', 'r2', 'write', 'failed', 5, 'persist failed: dial tcp: connection refused', NOW() - INTERVAL '2 minutes'),
			('portal-assets', 'a1', 'write', 'failed', 5, 'embed failed: Post "x": context deadline exceeded', NOW() - INTERVAL '9 minutes'),
			('calls', 'not-a-uuid', 'write', 'failed', 5, 'something new', NOW() - INTERVAL '10 minutes'),
			('old_kind', 'x', 'write', 'failed', 1, 'no consumer registered for source_kind "old_kind"', NOW() - INTERVAL '11 minutes')`,
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, last_error, next_run_at) VALUES
			('resources', 'r3', 'write', 'pending', 3, 'embed failed: context deadline exceeded', NOW() + INTERVAL '20 seconds'),
			('resources', 'r4', 'write', 'pending', 0, '', NOW())`,
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, items_done, started_at) VALUES ('resources', 'r5', 'manual_retry', 'running', 1, 68, NOW())`,
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, started_at, completed_at) VALUES ('resources', 'r6', 'write', 'succeeded', 1, NOW(), NOW() - INTERVAL '30 minutes')`,
	} {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
}

func TestOverview_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	mux, _ := serve(t, db, provider{})
	var got Overview
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "overview", "", &got))
	assert.Equal(t, 5, got.Failed)
	why := map[string]int{}
	for _, r := range got.Reasons {
		why[r.Value] = r.Count
	}
	assert.Equal(t, map[string]int{"too_long": 1, "not_saved": 1, "too_slow": 1, "other": 1, "no_longer": 1}, why)
	for _, r := range got.Reasons {
		if r.Value != "too_long" {
			continue
		}
		f := r.Newest[0]
		assert.Equal(t, "resources/r1", f.Key)
		assert.Equal(t, "Store manual 1", f.Name)
		assert.Equal(t, 15, f.Tries)
		require.NotNil(t, f.NextAt, "after three rounds the platform waits longer")
	}
	assert.Equal(t, "Resources", got.Kinds[0].Name)
	assert.Equal(t, 3, got.Kinds[0].Missing)
	assert.Equal(t, 2, got.Kinds[0].Failed)
	assert.Equal(t, 3, got.Kinds[0].Left)
	assert.False(t, got.Kinds[1].Known)
	assert.Equal(t, 1, got.Work.Running)
	assert.Equal(t, 2, got.Work.Waiting)
	assert.Equal(t, 68, got.Work.Now[0].Parts)
	assert.Equal(t, "r5", got.Work.Now[0].ItemID)
	require.Len(t, got.Work.Retrying, 1)
	assert.Equal(t, 3, got.Work.Retrying[0].Tries)
	assert.NotNil(t, got.Work.Retrying[0].NextAt)
	assert.Equal(t, "ready", got.Service.State)

	mux, _ = serve(t, db, provider{err: errors.New("no")})
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "overview", "", &got))
	assert.Equal(t, "not_answering", got.Service.State)
	require.NotNil(t, got.Service.LastAt)
	assert.WithinDuration(t, time.Now().Add(-30*time.Minute), *got.Service.LastAt, time.Minute)
}

func TestLists_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	mux, _ := serve(t, db, provider{})
	var failed Failures
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "failed/list?sort=name&f.kind=resources&q=manual", "", &failed))
	require.Len(t, failed.Items, 2)
	assert.Equal(t, "r1", failed.Items[0].ID)
	assert.Equal(t, 5, failed.All)
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "failed/list?sort=why&f.at=24h", "", &failed))
	assert.Len(t, failed.Items, 5)

	for query, want := range map[string]int{
		"": 11, "q=weekly": 1, "f.st=failed": 7, "f.st=running": 1, "f.st=pending&f.kind=resources": 2, "f.by=manual_retry": 1,
		"f.item=" + url.QueryEscape("resources/r1"): 3, "f.why=too_slow&f.st=failed": 2, "f.at=24h": 11, "sort=-tries": 11, "sort=st": 11, "sort=kind": 11,
	} {
		var got Runs
		require.Equal(t, http.StatusOK, call(t, mux, "GET", "runs/list?"+query, "", &got), query)
		assert.Equal(t, want, got.Total, query)
		assert.Len(t, got.Items, want, query)
	}
	assert.Equal(t, http.StatusBadRequest, call(t, mux, "GET", "runs/list?sort=name", "", nil))
	var one struct {
		Items []struct {
			ID     int64  `json:"id"`
			ItemID string `json:"item_id"`
		} `json:"items"`
	}
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "runs/list?q=weekly", "", &one))
	assert.Equal(t, "a1", one.Items[0].ItemID)
	assert.Positive(t, one.Items[0].ID, "the id is the run's")
}

func TestEnded_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, started_at, completed_at, resolved_at) VALUES
		('resources', 'r1', 'write', 'succeeded', '2026-12-01 10:00+00', '2026-12-01 10:00:01+00', NULL),
		('resources', 'r2', 'write', 'succeeded', '2026-12-01 10:00+00', '2026-12-01 10:00:03+00', NULL),
		('resources', 'r3', 'write', 'failed', '2026-12-01 10:00+00', '2026-12-01 10:05+00', NOW()),
		('resources', 'r4', 'write', 'failed', '2026-12-01 23:20+00', '2026-12-01 23:30+00', NULL),
		('resources', 'r5', 'write', 'succeeded', '2026-12-02 00:00+00', '2026-12-02 00:00:09+00', NULL)`)
	require.NoError(t, err)
	mux, _ := serve(t, db, provider{})
	var got Ended
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "ended?at=2026-12-01..2026-12-01", "", &got))
	assert.Equal(t, Figures{Indexed: 2, Failed: 2, MedianMS: new(2000.0), P95MS: new(2900.0)}, got.Now)
	require.Len(t, got.Steps, 24)
	assert.Equal(t, Figures{Indexed: 2, Failed: 1, MedianMS: new(2000.0), P95MS: new(2900.0)}, got.Steps[10].Figures)
	assert.Equal(t, Figures{Failed: 1}, got.Steps[23].Figures, "a run that failed is not timed")
	assert.Equal(t, 14, got.KeptDays)
	// In Berlin the last run is of the second day's second hour.
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "ended?at=2026-12-02..2026-12-02&tz=Europe/Berlin", "", &got))
	assert.Equal(t, 1, got.Steps[1].Indexed)
	assert.Equal(t, 1, got.Steps[0].Failed)
	got = Ended{}
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "ended?at=1h", "", &got))
	assert.Equal(t, Figures{}, got.Now)
	assert.Len(t, got.Steps, 12)
	assert.Equal(t, http.StatusBadRequest, call(t, mux, "GET", "ended?at=soon", "", nil))
}

func TestBulk_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	mux, seen := serve(t, db, provider{})
	for _, bad := range []string{`{`, `{"action":"x","reason":"other"}`, `{"action":"retry"}`, `{"action":"retry","reason":"nope"}`, `{"action":"retry","reason":"other","keys":["a"]}`} {
		assert.Equal(t, http.StatusBadRequest, call(t, mux, "POST", "failed/bulk", bad, nil), bad)
	}
	require.Empty(t, seen.events)

	var got BulkAnswer
	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"retry","keys":["resources/r1","resources/r6"]}`, &got))
	assert.Equal(t, []string{"resources/r1"}, got.Applied)
	assert.Equal(t, "resources/r6", got.Skipped[0].ID)
	// The first of its errors was another one, and does not count.
	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"retry","reason":"too_slow"}`, &got))
	assert.Equal(t, 1, got.Done)
	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"retry","reason":"no_longer"}`, &got))
	assert.Zero(t, got.Done, "nothing indexes this kind")
	var state Overview
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "overview", "", &state))
	for _, r := range state.Reasons {
		if r.Value == "too_long" || r.Value == "too_slow" {
			assert.Equal(t, 1, r.Again, r.Value)
		}
	}

	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"remove","keys":["old_kind/x","resources/r1"]}`, &got))
	assert.Equal(t, 2, got.Done)
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "overview", "", &state))
	assert.Equal(t, 3, state.Failed)
	n, err := Failed(context.Background(), db)
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	require.Len(t, seen.events, 4)
	assert.Equal(t, "remove_from_failed_indexing", seen.events[3].ToolName)
	assert.Equal(t, "admin@example.com", seen.events[3].UserEmail)
}

func TestLargeQueue_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	for _, q := range []string{
		`INSERT INTO memory_records (id, content, created_by, persona, dimension) SELECT 'm' || n, 'Note ' || n, 'sam', 'analyst', 'knowledge' FROM generate_series(1, 20000) n`,
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, completed_at) SELECT 'memory', 'm' || (n % 20000), 'write', 'succeeded', 1, NOW() - n * INTERVAL '1 second' FROM generate_series(1, 200000) n`,
		`INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, last_error, completed_at) SELECT 'memory', 'm' || n, 'write', 'failed', 5, 'embed failed: context deadline exceeded', NOW() FROM generate_series(1, 19000) n`,
		`ANALYZE`,
	} {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
	mux, _ := serve(t, db, provider{})
	for _, path := range []string{"overview", "failed/list", "failed/list?q=nothing", "runs/list", "runs/list?q=note", "runs/list?q=nothing", "runs/list?f.st=failed", "ended?at=7d"} {
		began := time.Now()
		require.Equal(t, http.StatusOK, call(t, mux, "GET", path, "", nil))
		t.Logf("%s: %s", path, time.Since(began))
	}
	began := time.Now()
	var got BulkAnswer
	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"retry","reason":"too_slow"}`, &got))
	t.Logf("retry: %s", time.Since(began))
	assert.Zero(t, got.Done-1, "memory is not indexed in this test, the asset is")
}
