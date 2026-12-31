//go:build integration

package autolist

import (
	"context"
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
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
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
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Caller: func(*http.Request) *Caller { return w.who },
		Problems: startable.Reader{DB: w.db, Now: time.Now}.Read,
	})
	return w
}

func (w *world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(stmt, args...)
	require.NoError(w.t, err)
}

func (w *world) add(name, display, owner string) string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.db.QueryRow(`INSERT INTO scripts (name, display_name, owner_email) VALUES ($1, $2, $3) RETURNING id::text`, name, display, owner).Scan(&id))
	w.exec(`INSERT INTO script_versions (script_id, version) VALUES ($1, 1)`, id)
	w.ids[name] = id
	return id
}

func (w *world) run(id, name, status, errText string, ago time.Duration) {
	w.t.Helper()
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, error, requested_by, created_at, started_at, finished_at, heartbeat_at, locked_until)
		SELECT $1, $2::uuid, v.id, 1, $3, $4, 'secret-requester@example.com', $5, $5, $5, $5, NOW() + INTERVAL '1 hour' FROM script_versions v WHERE v.script_id = $2::uuid`,
		id, w.ids[name], status, errText, time.Now().Add(-ago))
}

func (w *world) get(query string) List {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/scripts/list"+query, http.NoBody))
	require.Equal(w.t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(w.t, rec.Body.String(), "secret-requester", "who started a run is not in the list")
	var out List
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func names(l List) []string {
	out := []string{}
	for _, i := range l.Items {
		out = append(out, i.Name)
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

func TestList_RealDB(t *testing.T) {
	w := newWorld(t)
	weekly := w.add("weekly-sales", "Weekly sales by store", jane)
	w.add("stock", "Stock levels", jane)
	w.add("broken", "Broken", sam)
	w.add("looked", "Looked at", sam)
	w.add("gone-quiet", "Gone quiet", sam)
	lib := w.add("dates", "Dates and holidays", sam)
	w.add("never", "", sam)
	w.exec(`INSERT INTO users (email, first_name, last_name) VALUES ($1, 'Samuel', 'Okoro')`, sam)
	w.exec(`UPDATE scripts SET library = TRUE, version = 3 WHERE id = $1`, lib)
	w.exec(`UPDATE scripts SET category = 'reports', tags = '{weekly,sales}', library_loads = '{dates@2,acme/batching@1}' WHERE id = $1`, weekly)
	w.exec(`INSERT INTO script_schedules (script_id, cron_spec, next_run_at) VALUES ($1, '0 7 * * 1', NOW() + INTERVAL '1 day')`, weekly)
	w.exec(`INSERT INTO script_schedules (script_id, cron_spec, enabled) VALUES ($1, '@daily', FALSE)`, w.ids["stock"])
	w.exec(`INSERT INTO script_data_handlers (script_id, file_kind, file_id) VALUES ($1, 'resource', 'x')`, w.ids["never"])
	w.run("r1", "weekly-sales", "succeeded", "", time.Hour)
	w.run("r2", "broken", "succeeded", "", 3*time.Hour)
	w.run("r3", "broken", "failed", "Traceback (most recent call last):\n  broken:18:5: in main\nError: no email", 2*time.Hour)
	w.run("r4", "looked", "failed", "Error: x", time.Hour)
	w.exec(`UPDATE script_runs SET looked_at = NOW(), looked_by = $1, looked_note = 'a private note' WHERE id = 'r4'`, sam)
	w.run("r5", "gone-quiet", "running", "", time.Hour)

	all := w.get("")
	assert.Equal(t, []string{"broken", "dates", "gone-quiet", "looked", "never", "stock", "weekly-sales"}, names(all), "by the name people see")
	assert.Equal(t, 7, all.Total)
	assert.Equal(t, 2, number(all, "show", "yours"))
	assert.Equal(t, 3, number(all, "show", "attention"), "broken, never and gone-quiet, not the one looked at")
	assert.Equal(t, 1, number(all, "started_by", "schedule")-1, "two have a schedule")
	assert.Equal(t, 1, number(all, "started_by", "library"))
	assert.Equal(t, 3, number(all, "started_by", "none"))

	state := map[string]Item{}
	for _, i := range all.Items {
		state[i.Name] = i
	}
	assert.Equal(t, StateFailed, state["broken"].State)
	assert.True(t, state["broken"].Attention)
	assert.Equal(t, "no email", state["broken"].LastRun.Failure.Message)
	assert.Equal(t, 18, state["broken"].LastRun.Failure.Line)
	assert.Equal(t, StateFailed, state["looked"].State)
	assert.False(t, state["looked"].Attention)
	assert.NotNil(t, state["looked"].LastRun.LookedAt)
	assert.Equal(t, StateNoResponse, state["gone-quiet"].State)
	assert.Equal(t, StateLibrary, state["dates"].State)
	assert.Equal(t, StatePaused, state["stock"].State)
	assert.Equal(t, StateCannotRun, state["never"].State)
	assert.Equal(t, "The file was deleted. Nothing starts this automation any more.", state["never"].CannotRun)
	first := state["weekly-sales"]
	assert.Equal(t, StateWorking, first.State)
	assert.True(t, first.CanChange)
	assert.False(t, state["broken"].CanChange)
	assert.Equal(t, []Start{{Type: "schedule", Count: 1, On: 1}}, first.Starts)
	require.Len(t, first.Schedules, 1)
	assert.NotNil(t, first.NextRunAt)
	assert.Equal(t, []Behind{{Library: "dates", Version: 2, Newest: 3}}, first.Behind)

	assert.Equal(t, []string{"stock", "weekly-sales"}, names(w.get("?f.show=yours")))
	assert.Equal(t, []string{"broken", "gone-quiet", "never"}, names(w.get("?f.show=attention")))
	assert.Equal(t, []string{"broken", "looked"}, names(w.get("?f.state=failed")))
	assert.Equal(t, []string{"stock", "weekly-sales"}, names(w.get("?f.started_by=schedule")))
	assert.Equal(t, []string{"weekly-sales"}, names(w.get("?f.behind_on=dates")))
	assert.Equal(t, []string{"weekly-sales"}, names(w.get("?q=SALES+report")))
	assert.Len(t, names(w.get("?q=okoro")), 5, "by the owner's name")
	assert.Empty(t, names(w.get("?q=example.com")), "everybody's address has the domain")
	assert.NotEmpty(t, names(w.get("?q=@example.com")), "with an @ the whole address is compared")
	assert.Equal(t, []string{"weekly-sales"}, names(w.get("?f.tag=weekly&f.category=reports")))
	assert.Equal(t, "weekly-sales", names(w.get("?sort=next_run"))[0])
	assert.Equal(t, "looked", names(w.get("?sort=-last_run"))[1])
	assert.Equal(t, []string{"gone-quiet", "looked"}, names(w.get("?per_page=2&page=2")))

	w.who = &Caller{Email: "root@example.com", Admin: true}
	assert.True(t, w.get("").Items[0].CanChange)
}

// A project the caller does not open is not named, not counted and not found.
func TestList_ProjectsOfTheCaller_RealDB(t *testing.T) {
	w := newWorld(t)
	w.add("plan", "Plan", sam)
	w.exec(`INSERT INTO projects (id, name, created_by) VALUES ('open', 'Spring sale', $1), ('closed', 'Merger', $1)`, sam)
	w.exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('open', 'automation', $1, 'x'), ('closed', 'automation', $1, 'x')`, w.ids["plan"])
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "open", Name: "Spring sale"}}}, nil
	})
	linkfilter.InstallRows(func(_ context.Context, _ string, ids []string) (map[string]linkfilter.Row, error) {
		return map[string]linkfilter.Row{ids[0]: {Projects: []project.Ref{{ID: "open", Name: "Spring sale"}}}}, nil
	})
	t.Cleanup(func() { linkfilter.InstallTrees(nil); linkfilter.InstallRows(nil) })

	got := w.get("")
	require.Len(t, got.Items[0].Projects, 1)
	assert.Equal(t, []listquery.Value{{Value: "open", Label: "Spring sale", Count: 1}, {Value: "none", Label: "Not in a project"}}, got.Filters["project"])
	assert.Len(t, w.get("?q=spring").Items, 1)
	assert.Empty(t, w.get("?q=merger").Items)
	closed := w.get("?f.project=closed")
	assert.True(t, closed.ProjectGone)
	assert.Len(t, w.get("?f.project=open").Items, 1)
}

func TestList_Refusals_RealDB(t *testing.T) {
	w := newWorld(t)
	for query, code := range map[string]int{"?f.nope=1": http.StatusBadRequest, "?sort=nope": http.StatusBadRequest, "?f.show=all": http.StatusBadRequest, "?first=failed": http.StatusBadRequest} {
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/scripts/list"+query, http.NoBody))
		assert.Equal(t, code, rec.Code, query)
	}
	w.who = nil
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/scripts/list", http.NoBody))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// The newest run may be one that only an administrator reads: the list says
// that it failed and not with what.
func TestTheErrorOfAWatch_RealDB(t *testing.T) {
	w := newWorld(t)
	w.add("weekly-sales", "Weekly sales by store", jane)
	w.run("r1", "weekly-sales", "failed", "Error: guest 4711 has no booking", time.Hour)
	w.exec(`UPDATE script_runs SET trigger_kind = 'watch'`)
	last := func(c *Caller) *Run {
		w.who = c
		return w.get("").Items[0].LastRun
	}
	for _, who := range []string{jane, sam} {
		got := last(&Caller{Email: who})
		assert.Equal(t, "failed", got.Status)
		assert.True(t, got.Failure.Withheld)
		assert.Empty(t, got.Failure.Message+got.Note)
	}
	assert.Equal(t, "guest 4711 has no booking", last(&Caller{Email: sam, Admin: true}).Failure.Message)

	w.exec(`UPDATE script_runs SET status = 'skipped_backlog'`)
	assert.Empty(t, last(&Caller{Email: jane}).Note)
}

// TestList_AttentionFirst_RealDB (#3666): a failure nobody looked at is first
// however many others there are, before the page is cut and in every order. One
// that somebody looked at stands where its order puts it.
func TestList_AttentionFirst_RealDB(t *testing.T) {
	w := newWorld(t)
	for i := range 20 {
		name := fmt.Sprintf("job-%02d", i)
		w.exec(`INSERT INTO script_schedules (script_id, cron_spec, next_run_at) VALUES ($1, '@daily', NOW() + $2 * INTERVAL '1 minute')`, w.add(name, name, jane), i+1)
		w.run("ok-"+name, name, "succeeded", "", time.Duration(i+1)*time.Minute)
	}
	w.add("zz-failed", "ZZ failed", jane)
	w.run("bad", "zz-failed", "failed", "Error: the warehouse did not answer", 48*time.Hour)

	for query, after := range map[string]string{"?sort=next_run": "job-00", "?sort=-last_run": "job-00", "?sort=name": "job-00"} {
		assert.Equal(t, []string{"job-00", "job-01", "job-02"}, names(w.get(query+"&per_page=3")), "without it, %s", query)
		got := w.get(query + "&first=attention&per_page=3")
		assert.Equal(t, []string{"zz-failed", after, "job-01"}, names(got), query)
		assert.Equal(t, "the warehouse did not answer", got.Items[0].LastRun.Failure.Message)
	}
	next := names(w.get("?sort=next_run&per_page=50"))
	assert.Equal(t, "zz-failed", next[len(next)-1], "one with no planned run is last")

	w.exec(`UPDATE script_runs SET looked_at = NOW(), looked_by = $1 WHERE id = 'bad'`, sam)
	assert.Equal(t, "job-00", names(w.get("?sort=next_run&first=attention&per_page=3"))[0], "somebody looked at it")
}
