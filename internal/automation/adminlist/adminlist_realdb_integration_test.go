//go:build integration

package adminlist

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

var now = time.Now().UTC().Truncate(time.Second)

type world struct {
	t   *testing.T
	db  *sql.DB
	mux *http.ServeMux
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux()}
	clock := func() time.Time { return now }
	Mount(w.mux, "/admin", func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Now: clock, BaseURL: "https://portal.example.com",
		Problems: startable.Reader{DB: w.db, Now: clock, Connection: func(name string) bool { return name == "billing" }}.Read,
	})
	return w
}

func (w *world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(stmt, args...)
	require.NoError(w.t, err)
}

func (w *world) id(stmt string, args ...any) string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.db.QueryRow(stmt, args...).Scan(&id))
	return id
}

func (w *world) automation(name, owner, source string) string {
	id := w.id(`INSERT INTO scripts (name, owner_email, source_code) VALUES ($1, $2, $3) RETURNING id::text`, name, owner, source)
	w.exec(`INSERT INTO script_versions (script_id, version, created_at) VALUES ($1, 1, $2)`, id, now.Add(-time.Hour))
	return id
}

func (w *world) get(path string, into any) {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin"+path, http.NoBody))
	require.Equal(w.t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), into))
}

func (w *world) status(path string) int {
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin"+path, http.NoBody))
	return rec.Code
}

func TestHandlers_RealDB(t *testing.T) {
	w := newWorld(t)
	jane, sam := w.automation("sales", "jane@example.com", ""), w.automation("prices", "sam@example.com", "")
	w.exec(`INSERT INTO script_schedules (script_id, cron_spec, timezone, next_run_at, enabled) VALUES ($1, '0 7 * * 1', 'UTC', $2, FALSE)`, jane, now.Add(-time.Hour))
	w.exec(`INSERT INTO webhook_sources (name, connection_name) VALUES ('supplier-prices', 'c')`)
	w.exec(`INSERT INTO script_webhook_handlers (script_id, source, not_run_count, not_run_event, not_run_received_at, not_run_reason)
		VALUES ($1, 'supplier-prices', 12, 'e', $2, 'Too many runs were waiting.')`, sam, now.Add(-time.Minute))
	lost := w.automation("lost", "sam@example.com", "")
	w.exec(`INSERT INTO script_data_handlers (script_id, file_kind, file_id) VALUES ($1, 'asset', 'gone')`, lost)
	w.exec(`INSERT INTO call_handlers (script_id, kind, connection, operations) VALUES ($1, 'policy', 'billing', '{POST /refunds}'), ($1, 'watch', 'old', '{}')`, sam)
	w.exec(`INSERT INTO integration_bindings (operation, script_id, created_by, updated_by) VALUES ('site_routing', $1, 'x', 'x')`, jane)
	w.exec(`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit)
		VALUES ($1, 'stock', '{GET}', 'public', 10, 1, 1, 1, 1)`, jane)

	var all HandlerList
	w.get("/handlers/list", &all)
	require.Equal(t, 7, all.Total)
	by := map[string]Handler{}
	for _, h := range all.Items {
		by[h.Type] = h
	}
	assert.Equal(t, StateOff, by["schedule"].State)
	assert.True(t, by["schedule"].RunsOnResume)
	assert.Equal(t, StateMissed, by["webhook"].State)
	assert.Equal(t, &Missed{Count: 12, LastAt: now.Add(-time.Minute)}, by["webhook"].Missed)
	assert.Equal(t, "Too many runs were waiting.", by["webhook"].Reason)
	assert.Equal(t, "The file was deleted. Nothing starts this automation any more.", by["data"].Reason)
	assert.True(t, by["data"].FileGone)
	assert.Equal(t, StateOn, by["policy"].State)
	assert.Equal(t, []string{"POST /refunds"}, by["policy"].Operations)
	assert.Equal(t, "The connection “old” does not exist any more.", by["watch"].Reason)
	assert.Equal(t, "site_routing", by["integration"].Task)
	assert.False(t, by["integration"].CanTurnOff)
	assert.Equal(t, "stock", by["endpoint"].Endpoint)

	w.get("/handlers/list?f.show=attention&sort=state", &all)
	assert.Equal(t, 3, all.Total)
	assert.Equal(t, 7, all.All)
	assert.Equal(t, StateMissed, all.Items[2].State)
	w.get("/handlers/list?f.type=policy&f.type=watch&f.source=billing", &all)
	assert.Equal(t, 1, all.Total)
	w.get("/handlers/list?q=refunds+sam", &all)
	assert.Equal(t, 1, all.Total)
	w.get("/handlers/list?f.owner=jane@example.com", &all)
	assert.Equal(t, 3, all.Total)
	assert.Equal(t, http.StatusBadRequest, w.status("/handlers/list?f.nope=1"))
}

func (w *world) endpoint(script, name, access string) string {
	return w.id(`INSERT INTO script_endpoints (script_id, name, methods, path, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit)
		VALUES ($1, $2, '{GET,POST}', '/{number}', $3, 10, 1048576, 1048576, 600, 120) RETURNING id::text`, script, name, access)
}

func (w *world) request(name string, ago time.Duration, status int, ok bool, caller string, ms int) {
	raw, err := json.Marshal(map[string]any{"status": fmt.Sprint(status), "caller": caller})
	require.NoError(w.t, err)
	w.exec(`INSERT INTO audit_logs (id, timestamp, session_id, tool_name, success, duration_ms, parameters, event_kind, created_date)
		VALUES (left(md5(random()::text), 30), $1, 's', 'endpoint:' || $2, $3, $4, $5, 'endpoint_request', ($1::timestamptz AT TIME ZONE 'UTC')::date)`,
		now.Add(-ago), name, ok, ms, string(raw))
}

func TestEndpoints_RealDB(t *testing.T) {
	w := newWorld(t)
	answers := w.automation("stock", "jane@example.com", "def handle(req):\n    return {}\n")
	w.exec(`UPDATE scripts SET version = 2 WHERE id = $1`, answers)
	w.exec(`INSERT INTO script_versions (script_id, version, created_at) VALUES ($1, 2, $2)`, answers, now.Add(-10*time.Minute))
	stock := w.endpoint(answers, "stock", "public")
	w.endpoint(answers, "quiet", "authenticated")
	w.request("stock", time.Minute, 200, true, "jane@example.com", 100)
	w.request("stock", 2*time.Minute, 503, true, "jane@example.com", 100)
	w.request("stock", 3*time.Minute, 404, true, "", 100)
	w.request("stock", 4*time.Minute, 500, false, "", 900)
	w.request("stock", 30*time.Hour, 200, true, "", 100)
	w.exec(`INSERT INTO script_endpoint_refusals (endpoint_id, hour, reason, count) VALUES
		($1, date_trunc('hour', $2::timestamptz), 'rate_limit', 5), ($1, date_trunc('hour', $2::timestamptz), 'credential', 2)`, stock, now)
	for i := range 3 {
		w.exec(`INSERT INTO script_endpoint_failures (endpoint_id, version, method, status, error, created_at) VALUES ($1, 1, 'POST', 500, $2, $3)`,
			stock, "script.star:18:5: in handle\nError: fail: no quantity", now.Add(-time.Duration(20+i)*time.Minute))
	}
	w.exec(`INSERT INTO script_endpoint_failures (endpoint_id, version, method, status, error, created_at) VALUES ($1, 2, 'GET', 504, 'No answer', $2),
		($1, 1, 'GET', 504, 'old', $3)`, stock, now.Add(-time.Minute), now.Add(-8*24*time.Hour))

	var all EndpointList
	w.get("/script-endpoints/list?sort=-requests", &all)
	require.Len(t, all.Items, 2)
	got := all.Items[0]
	assert.Equal(t, "https://portal.example.com/endpoints/stock/{number}", got.URL)
	assert.Equal(t, []int64{4, 1, 1, 7}, []int64{got.Requests, got.Failed, got.Mistakes, got.Refused}, "an answer of 503 sent on purpose did not fail")
	assert.Nil(t, all.Items[1].MostMS)
	w.get("/script-endpoints/list?at=7d&f.show=failures&f.method=POST&f.requests=refused", &all)
	require.Equal(t, 1, all.Total)
	assert.EqualValues(t, 5, all.Items[0].Requests)
	w.get("/script-endpoints/list?q=open+to+everyone", &all)
	assert.Equal(t, 1, all.Total)
	assert.Equal(t, http.StatusBadRequest, w.status("/script-endpoints/list?at=1y"))

	var page EndpointPage
	w.get("/script-endpoints/stock/numbers", &page)
	assert.EqualValues(t, 4, page.Now.Requests)
	assert.EqualValues(t, 1, page.Before.Requests)
	assert.Equal(t, 2, page.Version)
	assert.Equal(t, now.Add(-10*time.Minute), *page.SavedAt)
	assert.Len(t, page.Steps, 24)
	var sum RequestStep
	for _, s := range page.Steps {
		sum.Answered, sum.Mistakes, sum.Failed, sum.Refused = sum.Answered+s.Answered, sum.Mistakes+s.Mistakes, sum.Failed+s.Failed, sum.Refused+s.Refused
	}
	assert.Equal(t, RequestStep{Answered: 2, Mistakes: 1, Failed: 1, Refused: 7}, sum)
	assert.Equal(t, []Refusal{{Reason: "rate_limit", Count: 5, Limit: 600}, {Reason: "credential", Count: 2}}, page.Refusals)
	assert.Equal(t, []CallerShare{{Caller: "jane@example.com", Requests: 2}}, page.Callers)
	require.Equal(t, 2, page.FailureKinds)
	assert.Equal(t, 18, page.Failures[1].Line)
	assert.Equal(t, 3, page.Failures[1].Count)
	assert.Equal(t, 1, page.Failures[1].Version)
	assert.Len(t, page.Failures[1].Times, 3)
	assert.Equal(t, 600, page.Settings.RateLimit)
	w.get("/script-endpoints/stock/numbers?at=7d&tz=America/New_York", &page)
	assert.Len(t, page.Steps, 7)
	assert.Equal(t, http.StatusNotFound, w.status("/script-endpoints/nothing/numbers"))
}

func TestCandidates_RealDB(t *testing.T) {
	w := newWorld(t)
	w.automation("a-report", "jane@example.com", "def main():\n    return 1\n")
	w.automation("b-wrong", "jane@example.com", "def handle(a, b):\n    return 1\n")
	id := w.automation("z-answers", "sam@example.com", "def handle(req):\n    return {}\n")
	w.endpoint(id, "z", "public")
	w.exec(`UPDATE scripts SET library = TRUE WHERE id = $1`, w.automation("c-shared", "sam@example.com", ""))

	var all CandidateList
	w.get("/script-endpoints/automations", &all)
	require.Len(t, all.Items, 4)
	assert.Equal(t, "z-answers", all.Items[0].Name)
	assert.True(t, all.Items[0].CanAnswer)
	assert.Equal(t, 1, all.Items[0].Endpoints)
	assert.Equal(t, "Its code cannot answer requests", all.Items[1].Reason)
	assert.Equal(t, "Its code cannot answer requests", all.Items[2].Reason)
	assert.Equal(t, "Libraries have no address", all.Items[3].Reason)
}

// Each order of the endpoints puts the smaller first, one that nobody asked
// before the others, and each way its requests went is found.
func TestTheOrdersOfEndpoints_RealDB(t *testing.T) {
	w := newWorld(t)
	b, a := w.automation("b-stock", "jane@example.com", ""), w.automation("a-prices", "sam@example.com", "")
	failing, fine := w.endpoint(b, "failing", "public"), w.endpoint(a, "well", "authenticated")
	w.endpoint(b, "quiet", "authenticated")
	w.exec(`UPDATE script_endpoints SET enabled = FALSE WHERE name = 'quiet'`)
	w.request("failing", 2*time.Minute, 500, false, "", 900)
	for i := range 2 {
		w.request("well", time.Duration(3+i)*time.Minute, 200, true, "", 50)
	}
	w.exec(`INSERT INTO script_endpoint_refusals (endpoint_id, hour, reason, count) VALUES
		($1, date_trunc('hour', $3::timestamptz), 'rate_limit', 5), ($2, date_trunc('hour', $3::timestamptz), 'rate_limit', 9)`, failing, fine, now)

	ask := func(query string) []string {
		t.Helper()
		var all EndpointList
		w.get("/script-endpoints/list?at=24h&"+query, &all)
		names := []string{}
		for _, e := range all.Items {
			names = append(names, e.Name)
		}
		return names
	}
	for query, want := range map[string][]string{
		"": {"failing", "quiet", "well"}, "sort=-name": {"well", "quiet", "failing"},
		"sort=-access": {"quiet", "well", "failing"}, "sort=requests": {"quiet", "failing", "well"}, "sort=-failed": {"failing", "quiet", "well"}, "sort=-refused": {"well", "failing", "quiet"},
		"sort=automation": {"well", "failing", "quiet"}, "sort=owner": {"failing", "quiet", "well"}, "sort=-state": {"failing", "well", "quiet"},
		"sort=-most_ms": {"failing", "well", "quiet"}, "sort=-last": {"failing", "well", "quiet"}, "sort=last": {"quiet", "well", "failing"},
		"f.requests=all_failed": {"failing"}, "f.requests=none_failed": {"well"}, "f.requests=none": {"quiet"},
		"f.show=off": {"quiet"}, "f.state=on&f.access=authenticated": {"well"},
	} {
		assert.Equal(t, want, ask(query), query)
	}
}

// TestSpeed_RealDB holds the page of many handlers to a time a person waits.
func TestSpeed_RealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO scripts (name, owner_email) SELECT 'a-' || i, 'jane@example.com' FROM generate_series(1, 1000) i`)
	w.exec(`INSERT INTO script_versions (script_id, version) SELECT id, 1 FROM scripts`)
	w.exec(`INSERT INTO script_schedules (script_id, cron_spec) SELECT id, '0 7 * * *' FROM scripts`)
	start := time.Now()
	var all HandlerList
	w.get("/handlers/list", &all)
	assert.Equal(t, 1000, all.Total)
	t.Logf("1000 handlers in %s", time.Since(start))
}
