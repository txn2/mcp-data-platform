//go:build integration

package runlist

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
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
	who *Caller
	ids map[string]string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), who: &Caller{Email: jane}, ids: map[string]string{}}
	open := func(h http.Handler) http.Handler { return h }
	Mount(w.mux, open, Deps{DB: w.db, Caller: func(*http.Request) *Caller { return w.who }, Keep: 90 * 24 * time.Hour})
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

func (w *world) run(id, name, status, trigger, by, text string, ago time.Duration, ms int) {
	w.t.Helper()
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, error, requested_by, created_at, started_at, finished_at,
			heartbeat_at, locked_until, metrics, progress_message, progress_done, progress_total, request_id)
		SELECT $1, $2::uuid, v.id, 1, $3::text, $4, $5, $6, $7::timestamptz, $7::timestamptz, CASE WHEN $3::text IN ('running', 'pending', 'waiting') THEN NULL ELSE $7::timestamptz END,
			NOW(), NOW() + INTERVAL '1 hour', jsonb_build_object('duration_ms', $8::int), 'secret-progress', 1, 2, CASE WHEN $3::text = 'waiting' THEN 'apr_secret' END
		  FROM script_versions v WHERE v.script_id = $2::uuid`, id, w.ids[name], status, trigger, text, by, time.Now().Add(-ago), ms)
}

func (w *world) raw(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
	return rec
}

func (w *world) get(query string) (List, string) {
	w.t.Helper()
	return w.read("/api/v1/portal/scripts/runs/list" + query)
}

func (w *world) read(path string) (List, string) {
	w.t.Helper()
	rec := w.raw(path)
	require.Equal(w.t, http.StatusOK, rec.Code, rec.Body.String())
	var out List
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out, rec.Body.String()
}

func ids(l List) []string {
	out := []string{}
	for _, i := range l.Items {
		out = append(out, i.ID)
	}
	return out
}

func number(l List, filter, value string) int {
	for _, v := range l.Filters[filter] {
		if v.Value == value {
			return v.Count
		}
	}
	return 0
}

func TestRuns_RealDB(t *testing.T) {
	w := newWorld(t)
	w.run("r1", "weekly", "failed", "schedule", jane, "Traceback (most recent call last):\n  weekly:18:5: in main\nError: no email", 5*time.Hour, 1000)
	w.run("r2", "weekly", "succeeded", "schedule", jane, "", 4*time.Hour, 3000)
	w.run("r3", "stock", "failed", "data", jane, "Error: broken", 3*time.Hour, 2000)
	w.run("r4", "stock", "skipped_overlap", "schedule", jane, "run r3 was still open", 2*time.Hour, 0)
	w.run("r5", "check", "running", "portal", jane, "", time.Hour, 0)
	w.run("r6", "check", "waiting", "portal", sam, "", 30*time.Minute, 10)
	w.run("r7", "check", "running", "watch", jane, "", 48*time.Hour, 0)
	w.exec(`UPDATE script_runs SET heartbeat_at = NOW() - INTERVAL '5 minutes' WHERE id = 'r7'`)

	all, _ := w.get("")
	assert.Equal(t, 90, all.KeptDays)
	assert.Equal(t, []string{"r6", "r5", "r4", "r3", "r2", "r1", "r7"}, ids(all))
	by := map[string]Item{}
	for _, i := range all.Items {
		by[i.ID] = i
	}
	assert.True(t, by["r1"].WorksAgain)
	assert.False(t, by["r1"].Attention)
	assert.Equal(t, 18, by["r1"].Failure.Line)
	assert.Equal(t, "no email", by["r1"].Failure.Message)
	assert.True(t, by["r3"].Attention)
	assert.True(t, by["r3"].CanChange)
	assert.Equal(t, Skipped, by["r4"].Result)
	assert.Equal(t, "run r3 was still open", by["r4"].Note)
	assert.Equal(t, NotResponding, by["r7"].Result)

	// jane asked for r5 and reads all of it; r6 is sam's, and r7 holds another
	// person's call, which only an administrator reads.
	require.NotNil(t, by["r5"].Progress)
	assert.True(t, by["r5"].CanOpen)
	assert.False(t, by["r5"].CanChange)
	assert.False(t, by["r6"].CanOpen)
	assert.Empty(t, by["r6"].RequestID)
	assert.False(t, by["r7"].CanOpen)
	assert.Nil(t, by["r7"].Progress)

	assert.Equal(t, 1, number(all, "show", "attention"))
	assert.Equal(t, 2, number(all, "show", "running"))
	assert.Equal(t, 1, number(all, "show", "to_approve"))
	assert.Equal(t, 1, number(all, "result", "done"))
	assert.Equal(t, 3, number(all, "automation", w.ids["check"]))
	assert.Contains(t, all.Filters["automation"], listquery.Value{Value: w.ids["weekly"], Label: "Weekly", Count: 2})

	for query, want := range map[string][]string{
		"?f.show=attention": {"r3"}, "?f.show=running": {"r5", "r7"}, "?f.result=failed&f.result=skipped": {"r4", "r3", "r1"},
		"?f.hide=" + w.ids["check"]: {"r4", "r3", "r2", "r1"}, "?f.automation=" + w.ids["weekly"]: {"r2", "r1"}, "?f.when=24h&f.owner=" + sam: {"r6", "r5"},
		"?q=email": {"r1"}, "?q=not+resp": {"r7"}, "?q=data+event": {"r3"}, "?q=weekly+failed": {"r1"}, "?sort=-took&f.owner=" + jane: {"r2", "r3", "r1", "r4"},
	} {
		got, _ := w.get(query)
		assert.Equal(t, want, ids(got), query)
	}
	// Who asked for a run and what it says are not to be found by searching.
	for _, secret := range []string{"secret-progress", "apr_secret"} {
		got, _ := w.get("?q=" + secret)
		assert.Zero(t, got.Total)
	}
	_, body := w.get("?f.owner=" + sam + "&f.started_by=watch")
	assert.NotContains(t, body, "secret-progress")

	one, _ := w.read("/api/v1/portal/scripts/" + w.ids["weekly"] + "/runs/list")
	usual := int64(2000)
	assert.Equal(t, &Figures{Runs: 2, Worked: 1, Failed: 1, UsualMS: &usual}, one.Figures)
	assert.NotContains(t, one.Filters, "owner")
	failed, _ := w.read("/api/v1/portal/scripts/" + w.ids["weekly"] + "/runs/list?f.result=failed")
	assert.Equal(t, 1, failed.Figures.Runs)
	assert.Equal(t, 2, failed.All)

	w.who = &Caller{Email: "root@example.com", Admin: true}
	full, _ := w.get("?f.owner=" + sam)
	for _, i := range full.Items {
		assert.True(t, i.CanOpen && i.CanChange, i.ID)
	}
	assert.Equal(t, "apr_secret", full.Items[0].RequestID)
}

func TestRuns_Refusals_RealDB(t *testing.T) {
	w := newWorld(t)
	for path, want := range map[string]int{
		"/api/v1/portal/scripts/runs/list?f.show=x": 400, "/api/v1/portal/scripts/runs/list?f.when=soon": 400,
		"/api/v1/portal/scripts/nope/runs/list": 404, "/api/v1/portal/scripts/3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55/runs/list": 404,
		"/api/v1/portal/scripts/" + w.ids["weekly"] + "/runs/list?f.owner=x": 400,
	} {
		assert.Equal(t, want, w.raw(path).Code, path)
	}
	w.who = nil
	assert.Equal(t, http.StatusUnauthorized, w.raw("/api/v1/portal/scripts/runs/list").Code)
}

func TestRunsOfOneHandler_RealDB(t *testing.T) {
	w := newWorld(t)
	w.run("n1", "weekly", "succeeded", "schedule", jane, "", time.Minute, 1000)
	w.run("n2", "weekly", "failed", "schedule", jane, "Error: x", 2*time.Minute, 3000)
	w.run("n3", "stock", "skipped_overlap", "schedule", jane, "x", 3*time.Minute, 0)
	var schedule string
	require.NoError(t, w.db.QueryRow(`INSERT INTO script_schedules (script_id, cron_spec) VALUES ($1, '@hourly') RETURNING id::text`, w.ids["weekly"]).Scan(&schedule))
	w.exec(`UPDATE script_runs SET schedule_id = $1 WHERE id IN ('n1', 'n2')`, schedule)

	var hook string
	require.NoError(t, w.db.QueryRow(`WITH s AS (INSERT INTO webhook_sources (name, enabled, auth, config, connection_name)
		VALUES ('new-orders', true, '{}', '{}', 'warehouse') RETURNING name)
		INSERT INTO script_webhook_handlers (script_id, source) SELECT $1::uuid, name FROM s RETURNING id::text`, w.ids["stock"]).Scan(&hook))
	w.run("h1", "stock", "succeeded", "event", jane, "", 30*24*time.Hour, 10)
	w.run("h2", "stock", "succeeded", "event", jane, "", 30*24*time.Hour, 10)
	w.exec(`UPDATE script_runs SET event_source = 'new-orders', environment = CASE id WHEN 'h1' THEN '' ELSE 'dev' END WHERE id IN ('h1', 'h2')`)
	started, _ := w.get("?f.handler=" + schedule)
	assert.Equal(t, []string{"n1", "n2"}, ids(started))
	started, _ = w.get("?f.handler=" + hook)
	assert.Equal(t, []string{"h1"}, ids(started), "not the runs of another environment's webhook")
	assert.Equal(t, http.StatusBadRequest, w.raw("/api/v1/portal/scripts/runs/list?f.handler=x").Code)
}

// What a watch or an integration run failed with is for an administrator. Its
// owner and another member learn that it failed, when, and who can help, and
// find nothing by its words.
func TestTheErrorOfAWatch_RealDB(t *testing.T) {
	w := newWorld(t)
	w.run("w1", "weekly", "failed", "watch", jane, "Traceback (most recent call last):\n  weekly:18:5: in main\nError: guest 4711 has no booking", 3*time.Hour, 10)
	w.run("w2", "weekly", "failed", "integration", "", "Error: guest 4711 is unknown", 2*time.Hour, 10)
	w.run("w3", "weekly", "skipped_backlog", "watch", "", "guest 4711 waits", time.Hour, 0)
	w.run("w4", "weekly", "failed", "schedule", "", "Error: no email", 30*time.Minute, 10)
	w.exec(`UPDATE script_runs SET failure_cause = 'refused' WHERE id = 'w2'`)

	for _, who := range []*Caller{{Email: jane}, {Email: sam}} {
		w.who = who
		for _, path := range []string{"/api/v1/portal/scripts/runs/list", "/api/v1/portal/scripts/" + w.ids["weekly"] + "/runs/list"} {
			all, body := w.read(path)
			assert.NotContains(t, body, "4711")
			require.Equal(t, []string{"w4", "w3", "w2", "w1"}, ids(all))
			assert.Equal(t, "no email", all.Items[0].Failure.Message, "an ordinary failure is everyone's to read")
			for _, i := range all.Items[2:] {
				assert.True(t, i.Failure.Withheld)
				assert.NotEmpty(t, i.Failure.Cause)
				assert.Empty(t, i.Failure.Message)
				assert.Contains(t, i.Failure.Advice, "only an administrator can read it")
				assert.NotNil(t, i.FinishedAt)
				assert.False(t, i.CanOpen)
			}
			found, _ := w.read(path + "?q=4711")
			assert.Empty(t, found.Items)
			assert.Zero(t, found.Total)
			assert.Zero(t, number(found, "result", Failed)+number(found, "started_by", "watch"), "no number says that the word is there")
			if found.Figures != nil {
				assert.Zero(t, found.Figures.Runs)
			}
		}
	}

	w.who = &Caller{Email: "admin@example.com", Admin: true}
	found, _ := w.get("?q=4711")
	assert.Equal(t, []string{"w3", "w2", "w1"}, ids(found))
	assert.Equal(t, "guest 4711 has no booking", found.Items[2].Failure.Message)
}
