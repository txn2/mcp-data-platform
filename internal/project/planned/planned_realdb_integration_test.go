//go:build integration

package planned_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

var (
	ines  = project.Actor{Email: "ines@example.com"} // leads North and Pier
	theo  = project.Actor{Email: "theo@example.com"} // a Member of Pier alone
	out   = project.Actor{Email: "out@example.com"}
	today = time.Date(2027, 5, 1, 9, 0, 0, 0, time.UTC)
)

func on(month time.Month, day int) time.Time {
	return time.Date(2027, month, day, 0, 0, 0, 0, time.UTC)
}

// plan is the project North and Pier under it, with work around the 1st of May.
func plan(t *testing.T) (*planned.Service, *sql.DB) {
	t.Helper()
	db, ctx := testdb.New(t), t.Context()
	store := projectstore.New(db)
	team := &project.Service{Repo: store}
	lead := project.Member{Email: ines.Email, Role: project.RoleLead, AddedBy: ines.Email}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_north", Name: "North", Status: project.StatusActive}, lead))
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_pier", Name: "Pier", Status: project.StatusActive, ParentID: "prj_north"}, lead))
	_, err := team.SetMember(ctx, ines, "prj_pier", project.MemberInput{Email: theo.Email, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	run := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err, q)
	}
	run(`DELETE FROM project_work`)
	run(`DELETE FROM portal_knowledge_pages WHERE work_kind IS NOT NULL`)
	run(`UPDATE projects SET work_key = CASE id WHEN 'prj_pier' THEN 'PIE' ELSE 'NOR' END WHERE id IN ('prj_pier', 'prj_north')`)
	for i, w := range []struct {
		id, in, kind, title, epic string
		held                      map[string]string
	}{
		{"build", "prj_pier", "epic", "Build the pier", "", map[string]string{"epic_start": "2027-04-01", "epic_due": "2027-04-20", "epic_owner": ines.Email}},
		{"piles", "prj_pier", "work_item", "Order the piles", "build", map[string]string{"work_state": "ato_work_todo", "work_start": "2027-05-03", "work_due": "2027-05-10", "work_assignee": theo.Email}},
		{"drill", "prj_pier", "work_item", "Drill", "build", map[string]string{"work_state": "ato_work_closed", "work_due": "2027-04-10", "work_assignee": theo.Email}},
		{"late", "prj_pier", "work_item", "Permit for the crane", "build", map[string]string{"work_state": "ato_work_blocked", "work_due": "2027-04-30", "work_assignee": ines.Email}},
		{"open", "prj_pier", "work_item", "Watch the tides", "", map[string]string{"work_state": "ato_work_todo", "work_start": "2027-04-02"}},
		{"none", "prj_pier", "work_item", "Paint", "", nil},
		{"far", "prj_north", "work_item", "Budget", "", map[string]string{"work_due": "2027-11-30", "work_assignee": theo.Email}},
	} {
		run(`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ($1, $2, $3, $4)`, w.id, w.title, w.in, w.kind)
		run(`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) VALUES ($1, $2, $3, $4, NULLIF($5, ''))`, w.id, w.in, w.kind, i+1, w.epic)
		for attr, v := range w.held {
			run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value) VALUES ($1::text || ':' || $2::text, 'knowledge_page', $1, 'atr_' || $2::text, $3)`, w.id, attr, v)
		}
	}
	run(`INSERT INTO project_dates (id, project_id, name, first_day, last_day, note) VALUES ('d_open', 'prj_pier', 'Opening', '2027-06-01', NULL, 'Bring the ribbon.'),
	       ('d_shut', 'prj_north', 'Closed', '2027-04-29', '2027-05-02', '')`)
	dates := &projectdate.Service{DB: db, Projects: team, Steps: undo.New(db)}
	return &planned.Service{DB: db, Projects: team, Dates: dates, Now: func() time.Time { return today }}, db
}

func ids(p *planned.Planned) (lines, dates []string) {
	lines, dates = []string{}, []string{}
	for _, l := range p.Lines {
		lines = append(lines, l.ID)
	}
	for _, d := range p.Dates {
		dates = append(dates, d.ID)
	}
	return lines, dates
}

// TestWhatIsPlannedInATimeRealDB (#3594): the epics and the work items with a day
// in the time, an epic also for a work item of its own, what a reader opens and
// nothing else, and what each filter leaves.
func TestWhatIsPlannedInATimeRealDB(t *testing.T) {
	s, _ := plan(t)
	may := planned.Ask{Project: "prj_pier", First: "2027-05-01", Last: "2027-05-31"}
	with := func(change func(*planned.Ask)) planned.Ask {
		a := may
		change(&a)
		return a
	}
	for name, c := range map[string]struct {
		who          project.Actor
		ask          planned.Ask
		lines, dates []string
	}{
		"May":                       {ines, may, []string{"build", "open", "piles"}, []string{"d_shut"}},
		"May, by who opens Pier":    {theo, may, []string{"build", "open", "piles"}, []string{}},
		"April":                     {theo, with(func(a *planned.Ask) { a.First, a.Last = "2027-04-01", "2027-04-30" }), []string{"build", "open", "drill", "late"}, []string{}},
		"with the projects below":   {ines, planned.Ask{Project: "prj_north", IncludeSubProjects: true, First: "2027-05-01", Last: "2027-12-31"}, []string{"build", "open", "piles", "far"}, []string{"d_shut", "d_open"}},
		"a person":                  {ines, with(func(a *planned.Ask) { a.People = []string{"THEO@example.com"} }), []string{"build", "piles"}, []string{}},
		"words":                     {ines, with(func(a *planned.Ask) { a.Text = "piles ORDER" }), []string{"build", "piles"}, []string{}},
		"what happened only":        {ines, with(func(a *planned.Ask) { a.Kinds = []string{"comment"} }), []string{}, []string{}},
		"what went wrong only":      {ines, with(func(a *planned.Ask) { a.Wrong = true }), []string{}, []string{}},
		"their own, everywhere":     {theo, planned.Ask{First: "2027-05-01", Last: "2027-12-31"}, []string{"piles"}, []string{"d_open"}},
		"somebody without an email": {project.Actor{}, planned.Ask{First: "2027-05-01", Last: "2027-12-31"}, []string{}, []string{}},
	} {
		got, err := s.Of(t.Context(), c.who, c.ask)
		require.NoError(t, err, name)
		lines, dates := ids(got)
		assert.ElementsMatch(t, c.lines, lines, name)
		assert.ElementsMatch(t, c.dates, dates, name)
	}

	got, err := s.Of(t.Context(), ines, with(func(a *planned.Ask) { a.First = "2027-04-01" }))
	require.NoError(t, err)
	late := map[string]bool{}
	for _, l := range got.Lines {
		late[l.ID] = l.Late
	}
	assert.Equal(t, map[string]bool{"build": true, "late": true, "drill": false, "open": false, "piles": false}, late)
	assert.Equal(t, planned.Counts{Closed: 1, Total: 3}, *got.Lines[0].Counts)
	assert.Equal(t, 1, got.Undated)
	assert.Equal(t, []string{"prj_pier"}, got.UndatedIn)

	_, err = s.Of(t.Context(), out, may)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = s.NextDay(t.Context(), out, "prj_pier", false, "2027-05-01")
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestHowFarIsPlannedRealDB (#3594): the last day of open work or of a date.
func TestHowFarIsPlannedRealDB(t *testing.T) {
	s, db := plan(t)
	for _, c := range []struct {
		who     project.Actor
		project string
		sub     bool
		after   string
		want    string
	}{
		{ines, "prj_pier", false, "2027-05-01", "2027-06-01"},
		{ines, "prj_north", true, "2027-05-01", "2027-11-30"},
		{ines, "prj_north", true, "2027-12-01", ""},
		{theo, "", false, "2027-06-01", ""},
	} {
		day, err := s.NextDay(t.Context(), c.who, c.project, c.sub, c.after)
		require.NoError(t, err)
		assert.Equal(t, c.want, day, "%s %s after %s", c.who.Email, c.project, c.after)
	}
	_, err := db.ExecContext(t.Context(), `DROP TABLE project_dates`)
	require.NoError(t, err)
	_, err = s.Of(t.Context(), theo, planned.Ask{Project: "prj_pier", First: "2027-05-01", Last: "2027-05-31"})
	require.ErrorContains(t, err, "read what is planned")
	_, err = s.NextDay(t.Context(), theo, "prj_pier", false, "2027-05-01")
	require.ErrorContains(t, err, "read how far is planned")
}

// past is a history with one entry, which keeps what it was asked for.
type past struct {
	asked timeline.Query
	err   error
}

func (p *past) List(_ context.Context, _ project.Actor, q timeline.Query) (*timeline.Page, error) {
	p.asked = q
	return &timeline.Page{Entries: []timeline.Entry{{ID: "evt_1", At: today.AddDate(0, 0, -1), Name: "Pier"}}}, p.err
}

// TestThePlannedPartOfAHistoryRealDB (#3594): what is ahead stands before what
// happened, the furthest first, a page at a time, and only for a time that ends
// after today and asks for no other kind.
func TestThePlannedPartOfAHistoryRealDB(t *testing.T) {
	s, _ := plan(t)
	behind := &past{}
	h := &planned.History{Past: behind, Planned: s}
	read := func(q timeline.Query) (names []string, next string) {
		t.Helper()
		page, err := h.List(t.Context(), ines, q)
		require.NoError(t, err)
		for _, e := range page.Entries {
			names = append(names, e.Name)
		}
		return names, page.NextCursor
	}
	all := timeline.Query{Project: "prj_pier", To: on(7, 1)}
	names, next := read(all)
	assert.Equal(t, []string{"Opening", "PIE-2 Order the piles", "Closed", "Pier"}, names)
	assert.Empty(t, next)

	paged := all
	paged.Limit = 2
	names, next = read(paged)
	assert.Equal(t, []string{"Opening", "PIE-2 Order the piles"}, names)
	paged.Cursor = next
	names, _ = read(paged)
	assert.Equal(t, []string{"Closed", "Pier"}, names)
	assert.Empty(t, behind.asked.Cursor, "the history itself starts at its first page")

	for name, q := range map[string]timeline.Query{
		"a time that is over": {Project: "prj_pier", To: on(4, 20)},
		"no end":              {Project: "prj_pier"},
		"other kinds":         {Project: "prj_pier", To: on(7, 1), Kinds: []string{"comment"}},
		"an action":           {Project: "prj_pier", To: on(7, 1), Actions: []string{"moved"}},
		"a later page":        {Project: "prj_pier", To: on(7, 1), Cursor: "evt_0"},
	} {
		names, _ := read(q)
		assert.Equal(t, []string{"Pier"}, names, name)
	}
	own := all
	own.Actor, own.From = " "+theo.Email+" ", on(5, 2)
	names, _ = read(own)
	assert.Equal(t, []string{"PIE-2 Order the piles", "Pier"}, names)

	page, err := h.List(t.Context(), ines, all)
	require.NoError(t, err)
	assert.Equal(t, "PIE-2 Order the piles, starts 2027-05-03, due 2027-05-10, for theo@example.com", page.Entries[1].Summary)
	assert.Equal(t, "Closed, 2027-04-29 to 2027-05-02", page.Entries[2].Summary)
	assert.Equal(t, "Bring the ribbon.", page.Entries[0].Note)

	behind.err = errors.New("the history is away")
	_, err = h.List(t.Context(), ines, all)
	require.ErrorIs(t, err, behind.err)
	_, err = h.List(t.Context(), out, all)
	require.ErrorIs(t, err, project.ErrNotFound)
}
