//go:build integration

package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/schedlist"
	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	jane = "jane@example.com"
	sam  = "sam@example.com"
)

type world struct {
	t       *testing.T
	db      *sql.DB
	mux     *http.ServeMux
	who     string
	handles bool
}

// newWorld is a project of Jane's with work, and an automation of hers that runs
// daily.
func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), who: jane, handles: true}
	now := func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }
	store := projectstore.New(w.db)
	require.NoError(t, store.Insert(context.Background(), &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: jane, Role: project.RoleLead, AddedBy: jane}))
	work := &workitem.Service{DB: w.db, Projects: &project.Service{Repo: store}, Now: now, Team: func(context.Context, string, string) bool { return true }}
	for _, in := range []workitem.ItemInput{
		{Title: "Order the shelves", Assignee: jane, Due: "2026-12-25"}, {Title: "Send the form", Assignee: jane, Due: "2026-12-27"}, {Title: "Hang the signs", Assignee: sam, Due: "2026-12-29"},
	} {
		in.Project = "prj_h"
		_, err := work.CreateItem(context.Background(), project.Actor{Email: jane}, in)
		require.NoError(t, err)
	}
	w.exec(`INSERT INTO scripts (id, name, display_name, owner_email) VALUES ('3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55', 'export', 'Month-end export', $1)`, jane)
	w.exec(`INSERT INTO script_versions (script_id, version) VALUES ('3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55', 1)`)
	w.exec(`INSERT INTO script_schedules (script_id, cron_spec, timezone, next_run_at) VALUES ('3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55', '0 7 * * *', 'UTC', '2026-12-28T07:00:00Z')`)
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Deps{
		Actor:       func(*http.Request) (project.Actor, bool) { return project.Actor{Email: w.who}, true },
		Work:        &worklist.Service{DB: w.db, Work: work, Now: now},
		Runs:        schedlist.Deps{DB: w.db, Now: now, Problems: startable.Reader{DB: w.db, Now: now}.Read},
		Automations: func(context.Context) bool { return w.handles },
	})
	return w
}

func (w *world) exec(stmt string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(stmt, args...)
	require.NoError(w.t, err)
}

func (w *world) get(query string) *Calendar {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/calendar?"+query, http.NoBody))
	require.Equal(w.t, http.StatusOK, rec.Code, rec.Body.String())
	out := &Calendar{}
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), out))
	return out
}

func said(c *Calendar) []string {
	out := []string{}
	for _, it := range c.Items {
		out = append(out, it.Day+" "+it.Kind+" "+it.Name)
	}
	return out
}

func TestTheCalendar_RealDB(t *testing.T) {
	w := newWorld(t)
	const days = "from=2026-12-27&to=2026-12-29"
	assert.Equal(t, []string{"2026-12-27 work Send the form"}, said(w.get(days)))
	assert.Equal(t, []string{"2026-12-25 work Order the shelves", "2026-12-27 work Send the form"}, said(w.get(days+"&late=true")))
	all := w.get(days + "&kind=team&kind=run&tz=America/Los_Angeles")
	assert.Equal(t, []string{"2026-12-27 run Month-end export", "2026-12-28 run Month-end export", "2026-12-29 team Hang the signs", "2026-12-29 run Month-end export"}, said(all))
	assert.Equal(t, []string{KindWork, KindTeam, KindEpic, KindRun}, all.Kinds)
	assert.Equal(t, sam, all.Items[2].Person)
	w.handles = false
	none := w.get(days + "&kind=run")
	assert.Empty(t, none.Items)
	assert.False(t, slices.Contains(none.Kinds, KindRun))

	w.who = sam
	w.handles = true
	assert.Empty(t, w.get(days+"&kind=work&kind=team&kind=epic&kind=run").Items, "Sam is not on the project, though work of it is theirs")
	gone, never := w.get(days+"&project=prj_h"), w.get(days+"&project=prj_never")
	assert.True(t, gone.ProjectGone)
	assert.Equal(t, never, gone, "one that is not Sam's reads as one that never was")
}

// TestAMonthOf500Items_RealDB (#3657): under 300 ms, beside 10,000 items that
// are not of the month.
func TestAMonthOf500Items_RealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) SELECT 'w' || n, 'Work ' || n, 'prj_h', 'work_item' FROM generate_series(1, 10500) n`)
	w.exec(`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT 'w' || n, 'prj_h', 'work_item', 1000 + n, (SELECT page_id FROM project_work WHERE kind = 'epic' LIMIT 1) FROM generate_series(1, 10500) n`)
	w.exec(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, set_by)
		SELECT 'd' || n, 'knowledge_page', 'w' || n, 'atr_work_due', 0, to_char(CASE WHEN n <= 500 THEN DATE '2026-12-01' + n % 31 ELSE DATE '2020-01-01' + n % 1500 END, 'YYYY-MM-DD'), $1 FROM generate_series(1, 10500) n`, jane)
	w.exec(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, set_by)
		SELECT 'a' || n, 'knowledge_page', 'w' || n, 'atr_work_assignee', 0, $1, $1 FROM generate_series(1, 10500) n`, jane)
	const month = "from=2026-11-30&to=2027-01-10&kind=work&kind=team&kind=epic&kind=run"
	w.get(month)
	best := time.Hour
	for range 5 {
		start := time.Now()
		got := w.get(month)
		best = min(best, time.Since(start))
		require.GreaterOrEqual(t, len(got.Items), 503)
	}
	t.Logf("a month of 500 items: %s", best)
	assert.Less(t, best, 300*time.Millisecond)
}
