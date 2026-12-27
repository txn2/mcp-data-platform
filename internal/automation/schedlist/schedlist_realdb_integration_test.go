//go:build integration

package schedlist

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	jane = "jane@example.com"
	sam  = "sam@example.com"
)

type world struct {
	t         *testing.T
	db        *sql.DB
	mux       *http.ServeMux
	who       *Caller
	auto, ids map[string]string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), who: &Caller{Email: jane}, auto: map[string]string{}, ids: map[string]string{}}
	now := func() time.Time { return noon }
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Caller: func(*http.Request) *Caller { return w.who }, Now: now, Problems: startable.Reader{DB: w.db, Now: now}.Read,
	})
	return w
}

func (w *world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(stmt, args...)
	require.NoError(w.t, err)
}

func (w *world) schedule(name, owner, spec, zone string, next time.Time) string {
	w.t.Helper()
	if w.auto[name] == "" {
		var id string
		require.NoError(w.t, w.db.QueryRow(`INSERT INTO scripts (name, owner_email) VALUES ($1, $2) RETURNING id::text`, name, owner).Scan(&id))
		w.exec(`INSERT INTO script_versions (script_id, version, params) VALUES ($1, 1, '[{"name":"word","type":"string"}]')`, id)
		w.auto[name] = id
	}
	var id string
	require.NoError(w.t, w.db.QueryRow(`INSERT INTO script_schedules (script_id, cron_spec, timezone, next_run_at, updated_by, params)
		VALUES ($1, $2, $3, $4, 'editor@example.com', '{"word":"kept-to-the-owner"}') RETURNING id::text`, w.auto[name], spec, zone, next).Scan(&id))
	return id
}

func (w *world) run(id, name, schedule, status string, at time.Time) {
	w.t.Helper()
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, schedule_id, fire_time, created_at)
		SELECT $1, $2::uuid, v.id, 1, $3, 'schedule', $4::uuid, $5, $5 FROM script_versions v WHERE v.script_id = $2::uuid`, id, w.auto[name], status, schedule, at)
}

func (w *world) get(path string, into any) string {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/schedules"+path, http.NoBody))
	require.Equal(w.t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), into))
	assert.NotContains(w.t, rec.Body.String(), "kept-to-the-owner", "the values of a schedule are not in the answer")
	return rec.Body.String()
}

func TestSchedules_RealDB(t *testing.T) {
	w := newWorld(t)
	daily := w.schedule("daily", jane, "0 7 * * *", "UTC", noon.Add(19*time.Hour))
	paused := w.schedule("weekly", jane, "0 7 * * 1", "UTC", noon.Add(-time.Hour))
	w.exec(`UPDATE script_schedules SET enabled = FALSE WHERE id = $1`, paused)
	odd := w.schedule("odd", sam, "0 7 * * *", "Europe/Atlantis", noon)
	stuck := w.schedule("stuck", sam, "0 8 * * *", "UTC", noon.Add(-time.Hour))
	busy := w.schedule("busy", sam, "*/5 * * * *", "UTC", noon.Add(5*time.Minute))
	off := w.schedule("off", sam, "0 7 * * *", "UTC", noon.Add(19*time.Hour))
	w.exec(`UPDATE scripts SET enabled = FALSE WHERE id = $1`, w.auto["off"])
	w.run("b1", "busy", busy, "running", noon.Add(-time.Minute))

	var all List
	body := w.get("/list", &all)
	by := map[string]Schedule{}
	for _, s := range all.Items {
		by[s.ID] = s
	}
	assert.Equal(t, StateOn, by[daily].State)
	assert.Equal(t, "editor@example.com", by[daily].ChangedBy)
	assert.Equal(t, StatePaused, by[paused].State)
	assert.True(t, by[paused].RunsOnResume)
	assert.Equal(t, StateUnreadable, by[odd].State)
	assert.Contains(t, by[odd].Reason, "Europe/Atlantis")
	assert.Empty(t, by[odd].ChangedBy, body)
	assert.False(t, by[odd].CanChange)
	assert.Equal(t, StateOverdue, by[stuck].State)
	assert.Equal(t, StateRunning, by[busy].State)
	assert.True(t, by[busy].HasRun)
	assert.Equal(t, StateOff, by[off].State)
	assert.Equal(t, "The automation is turned off.", by[off].Reason)
	assert.Equal(t, []string{odd, stuck, busy, daily}, []string{all.Items[0].ID, all.Items[1].ID, all.Items[2].ID, all.Items[3].ID})

	var some List
	w.get("/list?f.show=yours", &some)
	assert.Equal(t, 2, some.Total)
	assert.Equal(t, 6, some.All)
	w.get("/list?f.show=paused", &some)
	assert.Equal(t, 1, some.Total)
	w.get("/list?f.how_often=minutes&q=busy", &some)
	assert.Equal(t, busy, some.Items[0].ID)
	w.get("/list?f.project=none&f.category=&f.tag=", &some)
	assert.Equal(t, 6, some.Total)
}

func TestTimeline_RealDB(t *testing.T) {
	w := newWorld(t)
	seven := noon.Add(-5 * time.Hour)
	ids := map[string]string{}
	for i, name := range []string{"one", "two", "three", "four", "five"} {
		ids[name] = w.schedule(name, sam, "0 7 * * *", "UTC", seven.AddDate(0, 0, 1))
		w.run(name, name, ids[name], []string{"succeeded", "failed", "skipped_overlap", "canceled", "approved"}[i], seven)
	}
	w.schedule("one", sam, "0 7 * * 4", "UTC", seven.AddDate(0, 0, 7))
	evening := w.schedule("one", sam, "0 20 * * *", "UTC", noon.Add(8*time.Hour))
	dense := w.schedule("dense", jane, "*/10 * * * *", "UTC", noon.Add(10*time.Minute))
	w.run("d1", "dense", dense, "succeeded", seven)
	w.run("d2", "dense", dense, "failed", seven.Add(10*time.Minute))
	minutely := w.schedule("minutely", jane, "* * * * *", "UTC", noon.Add(time.Minute))
	w.run("m1", "minutely", minutely, "succeeded", seven.Add(time.Minute))
	w.run("m2", "minutely", minutely, "failed", seven.Add(2*time.Minute))
	hourly := w.schedule("hourly", jane, "0 * * * *", "UTC", noon.Add(time.Hour))

	var day Timeline
	w.get("/timeline", &day)
	assert.Equal(t, noon.Add(-12*time.Hour), day.From.UTC())
	rows := map[string]Row{}
	for _, r := range day.Rows {
		rows[r.Schedule.ID] = r
	}
	assert.Equal(t, []Mark{{At: seven, What: markDone, RunID: "one"}}, rows[ids["one"]].Marks)
	assert.Equal(t, markFailed, rows[ids["two"]].Marks[0].What)
	assert.Equal(t, markSkipped, rows[ids["three"]].Marks[0].What)
	assert.Equal(t, markOther, rows[ids["four"]].Marks[0].What)
	assert.Equal(t, []Mark{{At: noon.Add(8 * time.Hour), What: markPlanned}}, rows[evening].Marks)
	assert.True(t, rows[dense].Band)
	assert.Equal(t, 72, rows[dense].Counts[markPlanned])
	assert.Equal(t, []int{7 * 60}, rows[dense].Lines[markDone])
	assert.Len(t, rows[dense].Lines[markPlanned], 72)
	assert.Equal(t, []Mark{{At: seven.Add(10 * time.Minute), What: markFailed, RunID: "d2"}}, rows[dense].Marks)
	assert.Nil(t, rows[minutely].Lines)
	assert.Equal(t, []Mark{{At: seven.Add(2 * time.Minute), What: markFailed, RunID: "m2"}}, rows[minutely].Marks)
	require.Len(t, rows[minutely].Bars, 2)
	assert.Equal(t, Bar{markDone, seven.Add(time.Minute), seven.Add(2 * time.Minute)}, rows[minutely].Bars[0])
	assert.Equal(t, 5, day.Starts[7], "those every few minutes are left out")
	assert.Equal(t, 1, day.Starts[20])
	require.NotNil(t, day.Busy)
	assert.Equal(t, seven, day.Busy.At)
	assert.Equal(t, 5, day.Busy.Automations)
	assert.Equal(t, 1, day.Busy.Others, "the one that had a run then")
	assert.Equal(t, 10, day.Total)

	var next Timeline
	w.get("/timeline?from=2026-12-31", &next)
	require.NotNil(t, next.Busy)
	assert.Equal(t, seven.AddDate(0, 0, 7), next.Busy.At)
	assert.Equal(t, 5, next.Busy.Automations, "two schedules of one automation count once")
	assert.Len(t, next.Busy.Schedules, 6)
	assert.Equal(t, 3, next.Busy.Others, "every 10 minutes, every minute and every hour")
	w.get("/timeline?from=2026-12-31&q=dense", &next)
	require.Len(t, next.Rows, 1)
	assert.Equal(t, dense, next.Rows[0].Schedule.ID)
	var few Timeline
	w.get("/timeline?from=2026-12-25&f.automation="+w.auto["one"]+"&f.automation="+w.auto["two"]+"&f.automation="+w.auto["three"]+"&f.automation="+w.auto["four"]+"&f.automation="+w.auto["hourly"], &few)
	assert.Nil(t, few.Busy, "among those that match, four are not many")
	assert.False(t, rows[hourly].Band)

	var week Timeline
	w.get("/timeline?by=week&tz=America/New_York", &week)
	assert.Equal(t, time.Monday, week.From.Weekday())
	assert.Len(t, week.Starts, 28)
	assert.Empty(t, week.Clocks)
	var quarter Timeline
	w.get("/timeline?by=quarter&from=2027-03-01&tz=America/New_York", &quarter)
	assert.Equal(t, []ClockChange{{Day: "2027-03-14", Forward: true}}, quarter.Clocks)
	assert.Nil(t, quarter.Busy)

	for _, bad := range []string{"by=year", "tz=Nowhere", "from=yesterday", "f.nope=1"} {
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/schedules/timeline?"+bad, http.NoBody))
		assert.Equal(t, http.StatusBadRequest, rec.Code, bad)
	}
	w.who = nil
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/schedules/preview?cron=@daily", http.NoBody))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestSchedulesPlan_RealDB holds the statements of the page to the index of the
// fires: without its condition each reads every run, once for each schedule
// (#3643).
func TestSchedulesPlan_RealDB(t *testing.T) {
	w := newWorld(t)
	busy := w.schedule("busy", sam, "* * * * *", "UTC", noon)
	never := w.schedule("never", sam, "0 7 * * *", "UTC", noon)
	again := w.schedule("again", sam, "0 7 * * *", "UTC", noon)
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, schedule_id, fire_time, created_at)
		SELECT 'r' || n, $1::uuid, v.id, 1, 'succeeded', 'schedule', $2::uuid, $3::timestamptz - n * INTERVAL '1 minute', $3::timestamptz - n * INTERVAL '1 minute'
		  FROM script_versions v, generate_series(1, 20000) n WHERE v.script_id = $1::uuid`, w.auto["busy"], busy, noon)
	w.run("first", "again", again, "approved", noon.Add(-time.Hour))
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind, schedule_id, fire_time, created_at, continues_run_id)
		SELECT 'second', script_id, script_version_id, 1, 'succeeded', 'approval', schedule_id, fire_time, created_at, id FROM script_runs WHERE id = 'first'`)
	w.exec(`ANALYZE script_runs`)

	ids := pq.Array([]string{never, again})
	for name, q := range map[string]struct {
		stmt string
		args []any
	}{
		"the schedules": {schedulesStmt, []any{nil}},
		"the counts":    {countStmt, []any{ids, noon.AddDate(0, 0, -1), noon}},
		"the runs":      {eachStmt, []any{ids, noon.AddDate(0, 0, -1), noon}},
		"the odd ones":  {oddStmt, []any{ids, noon.AddDate(0, 0, -1), noon, oddMarks}},
	} {
		rows, err := w.db.Query("EXPLAIN "+q.stmt, q.args...)
		require.NoError(t, err, name)
		var plan strings.Builder
		for rows.Next() {
			var line string
			require.NoError(t, rows.Scan(&line))
			plan.WriteString(line + "\n")
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		assert.NotContains(t, plan.String(), "Seq Scan on script_runs", name)
		assert.Contains(t, plan.String(), "idx_script_runs_schedule_fire", name)
	}

	has := func() map[string]bool {
		var all List
		w.get("/list", &all)
		out := map[string]bool{}
		for _, s := range all.Items {
			out[s.ID] = s.HasRun
		}
		return out
	}
	want := map[string]bool{busy: true, never: false, again: true}
	assert.Equal(t, want, has())
	w.exec(`DELETE FROM script_runs WHERE id = 'first'`)
	assert.Equal(t, want, has(), "the run that continued the first one is still there")
}
