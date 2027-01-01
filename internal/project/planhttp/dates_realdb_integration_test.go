//go:build integration

package planhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

// Priya leads Store openings and Harbor Street under it. Sam is a Member and
// Vera a Viewer of Harbor Street alone, and Olga is on neither.
const (
	priya = "priya@example.com"
	sam   = "sam@example.com"
	vera  = "vera@example.com"
	olga  = "olga@example.com"
)

type whoKey struct{}

func callerOf(ctx context.Context) (project.Actor, bool) {
	who, ok := ctx.Value(whoKey{}).(string)
	return project.Actor{Email: who}, ok
}

// town is those two projects behind the routes.
type town struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	steps *undo.Steps
	team  *project.Service
	dates *projectdate.Service
	plans *planned.Service
}

func newTown(t *testing.T) *town {
	t.Helper()
	db, ctx := testdb.New(t), t.Context()
	store := projectstore.New(db)
	w := &town{t: t, db: db, mux: http.NewServeMux(), steps: undo.New(db), team: &project.Service{Repo: store}}
	lead := project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_open", Name: "Store openings", Status: project.StatusActive}, lead))
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_harbor", Name: "Harbor Street", Status: project.StatusActive, ParentID: "prj_open"}, lead))
	for who, role := range map[string]string{sam: project.RoleMember, vera: project.RoleViewer} {
		_, err := w.team.SetMember(ctx, project.Actor{Email: priya}, "prj_harbor", project.MemberInput{Email: who, Role: role}, nil)
		require.NoError(t, err)
	}
	w.run(`UPDATE projects SET work_key = 'OPS' WHERE id = 'prj_harbor'`)
	w.run(`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ('ep', 'Fit out the store', 'prj_harbor', 'epic'), ('w1', 'Order the tills', 'prj_harbor', 'work_item'),
	       ('pg', 'Floor plan', 'prj_harbor', NULL), ('far', 'Budget', 'prj_open', NULL)`)
	w.run(`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) VALUES ('ep', 'prj_harbor', 'epic', 90, NULL), ('w1', 'prj_harbor', 'work_item', 91, 'ep')`)
	w.dates = &projectdate.Service{DB: db, Projects: w.team, Steps: w.steps}
	w.dates.Register(callerOf)
	w.plans = &planned.Service{DB: db, Projects: w.team, Dates: w.dates}
	(&API{Dates: w.dates, Planned: w.plans, Actor: callerOf}).Register(w.mux, undotest.Open)
	return w
}

func (w *town) run(q string, args ...any) {
	w.t.Helper()
	_, err := w.db.ExecContext(w.t.Context(), q, args...)
	require.NoError(w.t, err, q)
}

func as(ctx context.Context, who string) context.Context {
	return context.WithValue(ctx, whoKey{}, who)
}

// send asks as who and reads the answer into out, which may be nil.
func (w *town) send(who, method, path, body string, out any) int {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequestWithContext(as(w.t.Context(), who), method, "/api/v1/portal"+path, strings.NewReader(body)))
	if out != nil {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), out), rec.Body.String())
	}
	return rec.Code
}

func (w *town) list(who, projectID string) projectdate.List {
	w.t.Helper()
	var out projectdate.List
	require.Equal(w.t, http.StatusOK, w.send(who, http.MethodGet, "/projects/"+projectID+"/dates", "", &out))
	return out
}

func (w *town) take(who string, t *undo.Ticket) error {
	w.t.Helper()
	require.NotNil(w.t, t)
	return undotest.TakeOn(as(w.t.Context(), who), w.steps, t.ID, who)
}

// history is the entries of dates in a project's history, oldest first.
func (w *town) history(projectID string) []string {
	w.t.Helper()
	rows, err := w.db.QueryContext(w.t.Context(), `SELECT action || ' ' || from_value || ' > ' || to_value FROM project_events WHERE project_id = $1 AND subject_kind = 'date' ORDER BY id`, projectID)
	require.NoError(w.t, err)
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var line string
		require.NoError(w.t, rows.Scan(&line))
		out = append(out, line)
	}
	require.NoError(w.t, rows.Err())
	return out
}

const harbor = "/projects/prj_harbor/dates"

// said is a refusal's words.
type said struct{ Detail string }

// TestADateIsAddedChangedDeletedAndPutBackRealDB (#3592): a day and a range, each
// change one entry of the history, and each taken back by who made it, while
// nobody has changed the date again.
func TestADateIsAddedChangedDeletedAndPutBackRealDB(t *testing.T) {
	w := newTown(t)
	var day, days projectdate.Saved
	require.Equal(t, http.StatusCreated, w.send(sam, http.MethodPost, harbor, `{"name":" Opening day ","first":"2027-03-01"}`, &day))
	require.Equal(t, http.StatusCreated, w.send(sam, http.MethodPost, harbor, `{"name":"Supplier closed","first":"2027-02-10","last":"2027-02-20","note":"Nothing is delivered."}`, &days))
	assert.Equal(t, projectdate.Date{ID: day.ID, Name: "Opening day", First: "2027-03-01", Project: "prj_harbor", ProjectName: "Harbor Street", Version: 1}, day.Date)
	assert.Equal(t, []projectdate.Date{days.Date, day.Date}, w.list(vera, "prj_harbor").Dates, "by day")

	path := harbor + "/" + day.ID
	var now projectdate.Saved
	require.Equal(t, http.StatusOK, w.send(sam, http.MethodPatch, path, `{"last":"2027-03-03","base_version":1}`, &now))
	assert.Equal(t, []any{"Opening day", "2027-03-01", "2027-03-03", 2}, []any{now.Name, now.First, now.Last, now.Version}, "what is left out stays")
	var same projectdate.Saved
	require.Equal(t, http.StatusOK, w.send(sam, http.MethodPatch, path, `{"name":"Opening day"}`, &same))
	assert.Nil(t, same.Undo, "a change of nothing")
	assert.Equal(t, 2, same.Version)

	var stale struct {
		Type      string `json:"type"`
		ChangedBy string `json:"changed_by"`
	}
	require.Equal(t, http.StatusConflict, w.send(priya, http.MethodPatch, path, `{"name":"The opening","base_version":1}`, &stale))
	assert.Contains(t, stale.Type, "changed-since")
	assert.Equal(t, sam, stale.ChangedBy)

	require.ErrorIs(t, w.take(sam, day.Undo), undo.ErrChanged, "it was changed since it was added")
	require.ErrorIs(t, w.take(priya, now.Undo), undo.ErrNotThere, "only who made a change takes it back")
	require.NoError(t, w.take(sam, now.Undo))
	assert.Empty(t, w.list(sam, "prj_harbor").Dates[1].Last, "one day again")

	var gone DateRemoved
	require.Equal(t, http.StatusOK, w.send(sam, http.MethodDelete, path, "", &gone))
	assert.Len(t, w.list(sam, "prj_harbor").Dates, 1)
	var no said
	assert.Equal(t, http.StatusNotFound, w.send(sam, http.MethodPatch, path, `{"name":"x"}`, &no))
	assert.Equal(t, "This date was deleted.", no.Detail)
	assert.Equal(t, http.StatusNotFound, w.send(sam, http.MethodDelete, path, "", nil))
	require.NoError(t, w.take(sam, gone.Undo))
	assert.Len(t, w.list(sam, "prj_harbor").Dates, 2)
	require.NoError(t, w.take(sam, days.Undo), "a new one is taken off again")
	assert.Len(t, w.list(sam, "prj_harbor").Dates, 1)

	assert.Equal(t, []string{
		"date_added  > 2027-03-01", "date_added  > 2027-02-10/2027-02-20", "date_changed 2027-03-01 > 2027-03-01/2027-03-03", "date_changed 2027-03-01/2027-03-03 > 2027-03-01",
		"date_removed 2027-03-01 > 2027-03-01", "date_restored 2027-03-01 > 2027-03-01", "date_removed 2027-02-10/2027-02-20 > 2027-02-10/2027-02-20",
	}, w.history("prj_harbor"))
}

// TestADeletedDateIsPutBackWithItsChangeRealDB: restore puts back a date the caller
// deleted in the last ten minutes, in the transaction of the change. Whatever is
// refused leaves it deleted, with nothing in the history.
func TestADeletedDateIsPutBackWithItsChangeRealDB(t *testing.T) {
	w := newTown(t)
	var day projectdate.Saved
	require.Equal(t, http.StatusCreated, w.send(priya, http.MethodPost, harbor, `{"name":"Opening day","first":"2027-03-01"}`, &day))
	path := harbor + "/" + day.ID
	var gone DateRemoved
	require.Equal(t, http.StatusOK, w.send(priya, http.MethodDelete, path, "", &gone))
	before := w.history("prj_harbor")

	for _, c := range []struct {
		who, path, body string
		status          int
		says            string
	}{
		{priya, "/projects/prj_open/dates/" + day.ID, `{"first":"2027-03-02","restore":true}`, http.StatusNotFound, "There is no such date in this project."},
		{priya, path, `{"first":"2027-03-05","last":"2027-03-02","restore":true}`, http.StatusBadRequest, "The last day, 2027-03-02, is before the first, 2027-03-05."},
		{priya, path, `{"link":"OPS-7","restore":true}`, http.StatusBadRequest, `no epic, work item or page "OPS-7"`},
		{priya, path, `{"first":"2027-03-02"}`, http.StatusNotFound, "This date was deleted."},
		{sam, path, `{"first":"2027-03-02","restore":true}`, http.StatusNotFound, "This date was deleted."},
		{vera, path, `{"first":"2027-03-02","restore":true}`, http.StatusForbidden, ""},
	} {
		var no said
		assert.Equal(t, c.status, w.send(c.who, http.MethodPatch, c.path, c.body, &no), "%s %s", c.who, c.body)
		assert.Contains(t, no.Detail, c.says, c.body)
		assert.Empty(t, w.list(priya, "prj_harbor").Dates, "still deleted after %s", c.body)
	}
	assert.Equal(t, before, w.history("prj_harbor"))

	w.run(`UPDATE project_dates SET updated_at = NOW() - INTERVAL '11 minutes' WHERE id = $1`, day.ID)
	assert.Equal(t, http.StatusNotFound, w.send(priya, http.MethodPatch, path, `{"restore":true}`, nil), "after ten minutes it stays deleted")
	w.run(`UPDATE project_dates SET updated_at = NOW() WHERE id = $1`, day.ID)

	var back projectdate.Saved
	require.Equal(t, http.StatusOK, w.send(priya, http.MethodPatch, path, `{"first":"2027-03-02","base_version":1,"restore":true}`, &back))
	assert.Equal(t, []any{"Opening day", "2027-03-02"}, []any{back.Name, back.First})
	assert.Equal(t, []projectdate.Date{back.Date}, w.list(vera, "prj_harbor").Dates)
	assert.Equal(t, append(before, "date_restored 2027-03-01 > 2027-03-01", "date_changed 2027-03-01 > 2027-03-02"), w.history("prj_harbor"))
	require.ErrorIs(t, w.take(priya, gone.Undo), undo.ErrChanged, "the delete was taken back already")
	require.NoError(t, w.take(priya, back.Undo))
	assert.Equal(t, "2027-03-01", w.list(priya, "prj_harbor").Dates[0].First, "the change alone is taken back")
	assert.Equal(t, http.StatusConflict, w.send(priya, http.MethodPatch, path, `{"first":"2027-03-09","base_version":1,"restore":true}`, nil), "one that is there is held to its version")
}

// TestWhatCannotBeADateIsRefusedRealDB: each with why, and nothing is written.
func TestWhatCannotBeADateIsRefusedRealDB(t *testing.T) {
	w := newTown(t)
	for body, why := range map[string]string{
		`{"first":"2027-03-01"}`:                                                      "needs a name",
		`{"name":"  ","first":"2027-03-01"}`:                                          "needs a name",
		`{"name":"` + strings.Repeat("é", 121) + `","first":"2027-03-01"}`:            "at most 120 characters",
		`{"name":"A","first":"2027-03-01","note":"` + strings.Repeat("n", 501) + `"}`: "at most 500 characters",
		`{"name":"A"}`:                                                                "first day of a date is written as YYYY-MM-DD",
		`{"name":"A","first":"2027-02-30"}`:                                           "first day of a date is written as YYYY-MM-DD",
		`{"name":"A","first":"2027-03-01","last":"soon"}`:                             "last day of a date is written as YYYY-MM-DD",
		`{"name":"A","first":"2027-03-05","last":"2027-03-01"}`:                       "The last day, 2027-03-01, is before the first, 2027-03-05.",
		`{"name":"A","first":"2027-03-01","link":"OPS-7"}`:                            `no epic, work item or page "OPS-7"`,
		`{"name":"A","first":"2027-03-01","link":"page:far"}`:                         `no epic, work item or page "far"`,
		`{"name":"A","first":"2027-03-01","link":"epic:w1"}`:                          `no epic, work item or page "w1"`,
		`{"name":"token ghp_` + strings.Repeat("a1B2", 9) + `","first":"2027-03-01"}`: "store credentials in the project's secrets",
	} {
		var no said
		assert.Equal(t, http.StatusBadRequest, w.send(sam, http.MethodPost, harbor, body, &no), body)
		assert.Contains(t, no.Detail, why, body)
	}
	assert.Equal(t, http.StatusBadRequest, w.send(sam, http.MethodPost, harbor, `{"name":7}`, nil))
	assert.Empty(t, w.list(sam, "prj_harbor").Dates)
	assert.Empty(t, w.history("prj_harbor"))
}

// TestWhoReadsAndChangesDatesRealDB: a Viewer reads and changes nothing; a date
// of the project above is there for whoever opens that project and nobody else,
// and is changed there alone; and to somebody on neither team there is no such
// project.
func TestWhoReadsAndChangesDatesRealDB(t *testing.T) {
	w := newTown(t)
	var above, own projectdate.Saved
	require.Equal(t, http.StatusCreated, w.send(priya, http.MethodPost, "/projects/prj_open/dates", `{"name":"Yearly audit","first":"2027-05-01","link":"far"}`, &above))
	require.Equal(t, http.StatusCreated, w.send(priya, http.MethodPost, harbor, `{"name":"Opening day","first":"2027-03-01"}`, &own))
	assert.Equal(t, &projectdate.Link{Kind: "page", ID: "far", Title: "Budget", Path: "/portal/projects/prj_open/knowledge/far"}, above.Link)

	seen := w.list(priya, "prj_harbor")
	assert.Equal(t, []projectdate.Date{own.Date, above.Date}, seen.Dates)
	assert.True(t, seen.CanWrite)
	for who, writes := range map[string]bool{sam: true, vera: false} {
		theirs := w.list(who, "prj_harbor")
		assert.Equal(t, []projectdate.Date{own.Date}, theirs.Dates, "%s does not open the project above", who)
		assert.Equal(t, writes, theirs.CanWrite, who)
		assert.Equal(t, http.StatusNotFound, w.send(who, http.MethodGet, "/projects/prj_open/dates", "", nil))
	}

	for _, c := range []struct {
		who, method, path, body string
		status                  int
	}{
		{vera, http.MethodPost, harbor, `{"name":"A","first":"2027-03-01"}`, http.StatusForbidden},
		{vera, http.MethodPatch, harbor + "/" + own.ID, `{"name":"A"}`, http.StatusForbidden},
		{vera, http.MethodDelete, harbor + "/" + own.ID, "", http.StatusForbidden},
		{sam, http.MethodPatch, harbor + "/" + above.ID, `{"name":"A"}`, http.StatusNotFound},
		{priya, http.MethodDelete, harbor + "/" + above.ID, "", http.StatusNotFound},
		{olga, http.MethodGet, harbor, "", http.StatusNotFound},
		{olga, http.MethodPost, harbor, `{"name":"A","first":"2027-03-01"}`, http.StatusNotFound},
		{olga, http.MethodPatch, harbor + "/" + own.ID, `{"name":"A"}`, http.StatusNotFound},
		{olga, http.MethodDelete, harbor + "/" + own.ID, "", http.StatusNotFound},
	} {
		assert.Equal(t, c.status, w.send(c.who, c.method, c.path, c.body, nil), "%s %s %s", c.who, c.method, c.path)
	}
	assert.Equal(t, seen.Dates, w.list(priya, "prj_harbor").Dates, "nothing changed")

	// Somebody taken off the team takes nothing back.
	var gone DateRemoved
	require.Equal(t, http.StatusOK, w.send(sam, http.MethodDelete, harbor+"/"+own.ID, "", &gone))
	require.NoError(t, w.team.RemoveMember(t.Context(), project.Actor{Email: priya}, "prj_harbor", sam, ""))
	require.ErrorIs(t, w.take(sam, gone.Undo), undo.ErrNotAllowed)
	assert.Equal(t, []projectdate.Date{above.Date}, w.list(priya, "prj_harbor").Dates)
}

// TestADateStaysWhenWhatItIsAboutIsGoneRealDB: an epic, a work item and a page
// each by the forms the route takes; one that is deleted leaves the date without
// it, and its title is read where it is.
func TestADateStaysWhenWhatItIsAboutIsGoneRealDB(t *testing.T) {
	w := newTown(t)
	for link, want := range map[string]projectdate.Link{
		"OPS-90":       {Kind: "epic", ID: "ep", Reference: "OPS-90", Title: "Fit out the store", Path: "/portal/projects/prj_harbor/work/OPS-90"},
		"epic:ep":      {Kind: "epic", ID: "ep", Reference: "OPS-90", Title: "Fit out the store", Path: "/portal/projects/prj_harbor/work/OPS-90"},
		"work_item:w1": {Kind: "work_item", ID: "w1", Reference: "OPS-91", Title: "Order the tills", Path: "/portal/projects/prj_harbor/work/OPS-91"},
		"w1":           {Kind: "work_item", ID: "w1", Reference: "OPS-91", Title: "Order the tills", Path: "/portal/projects/prj_harbor/work/OPS-91"},
		"page:pg":      {Kind: "page", ID: "pg", Title: "Floor plan", Path: "/portal/projects/prj_harbor/knowledge/pg"},
	} {
		var made projectdate.Saved
		require.Equal(t, http.StatusCreated, w.send(sam, http.MethodPost, harbor, `{"name":"`+link+`","first":"2027-03-01","link":"`+link+`"}`, &made), link)
		assert.Equal(t, &want, made.Link, link)
	}
	w.run(`UPDATE portal_knowledge_pages SET title = 'Fit out' WHERE id = 'ep'`)
	w.run(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'w1'`)
	w.run(`DELETE FROM portal_knowledge_pages WHERE id = 'pg'`)
	links := map[string]string{}
	for _, d := range w.list(sam, "prj_harbor").Dates {
		links[d.Name] = "none"
		if d.Link != nil {
			links[d.Name] = d.Link.Title
		}
	}
	assert.Equal(t, map[string]string{"OPS-90": "Fit out", "epic:ep": "Fit out", "work_item:w1": "none", "w1": "none", "page:pg": "none"}, links)

	var made projectdate.Saved
	require.Equal(t, http.StatusCreated, w.send(sam, http.MethodPost, harbor, `{"name":"Inspection","first":"2027-04-01","link":"OPS-90"}`, &made))
	var cleared projectdate.Saved
	require.Equal(t, http.StatusOK, w.send(sam, http.MethodPatch, harbor+"/"+made.ID, `{"link":""}`, &cleared))
	assert.Nil(t, cleared.Link)
}

// TestAProjectHoldsManyDatesRealDB: 500 of them are listed, and one more is
// refused.
func TestAProjectHoldsManyDatesRealDB(t *testing.T) {
	w := newTown(t)
	w.run(fmt.Sprintf(`INSERT INTO project_dates (id, project_id, name, first_day) SELECT 'd' || n, 'prj_harbor', 'Date ' || n, DATE '2027-01-01' + n FROM generate_series(1, %d) n`, projectdate.MaxDates))
	assert.Len(t, w.list(vera, "prj_harbor").Dates, projectdate.MaxDates)
	var no said
	assert.Equal(t, http.StatusBadRequest, w.send(sam, http.MethodPost, harbor, `{"name":"One more","first":"2027-03-01"}`, &no))
	assert.Contains(t, no.Detail, "at most 500 dates")
	between, err := w.dates.Of(t.Context(), []string{"prj_harbor"}, "2027-01-05", "2027-01-07")
	require.NoError(t, err)
	assert.Len(t, between, 3)
	last, err := w.dates.NextDay(t.Context(), []string{"prj_harbor"}, "2027-01-01")
	require.NoError(t, err)
	assert.Equal(t, "2028-05-15", last)
}
