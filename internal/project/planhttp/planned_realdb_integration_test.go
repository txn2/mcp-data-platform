//go:build integration

package planhttp

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
)

// today is the 1st of February for what is late and what is ahead.
var today = time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)

// work adds an epic or a work item with what it holds.
func (w *town) work(id, projectID, kind, title, epic string, held map[string]string) {
	w.t.Helper()
	w.run(`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ($1, $2, $3, $4)`, id, title, projectID, kind)
	w.run(`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT $1, $2, $3, 100 + COUNT(*), NULLIF($4, '') FROM project_work WHERE project_id = $2`, id, projectID, kind, epic)
	for attr, v := range held {
		w.run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value) VALUES ($1::text || ':' || $2::text, 'knowledge_page', $1, 'atr_' || $2::text, $3)`, id, attr, v)
	}
}

// spring is Harbor Street with work around the 1st of February, a project
// Permits under it, and dates in both and in the one above.
func spring(t *testing.T) *town {
	t.Helper()
	w := newTown(t)
	w.plans.Now = func() time.Time { return today }
	w.run(`DELETE FROM project_work`)
	w.run(`DELETE FROM portal_knowledge_pages WHERE work_kind IS NOT NULL`)
	w.run(`INSERT INTO projects (id, name, created_by, parent_id, work_key) VALUES ('prj_per', 'Permits', 'test', 'prj_harbor', 'PER')`)
	w.run(`DELETE FROM project_work`)
	w.run(`DELETE FROM portal_knowledge_pages WHERE work_kind IS NOT NULL`)
	w.run(`UPDATE projects SET work_key = 'OPN' WHERE id = 'prj_open'`)
	w.work("e1", "prj_harbor", "epic", "Fit out the store", "", map[string]string{"epic_start": "2027-01-10", "epic_due": "2027-01-30", "epic_owner": priya})
	w.work("e2", "prj_harbor", "epic", "Ongoing work", "", nil)
	w.run(`UPDATE project_work SET perpetual = TRUE WHERE page_id = 'e2'`)
	w.work("e3", "prj_harbor", "epic", "First week", "", map[string]string{"epic_due": "2027-04-30", "epic_status": "ato_epic_closed"})
	w.work("paint", "prj_harbor", "work_item", "Paint and floors", "e1", map[string]string{"work_state": "ato_work_closed", "work_start": "2027-01-10", "work_due": "2027-01-20", "work_assignee": sam})
	w.work("tills", "prj_harbor", "work_item", "Order the tills", "e1", map[string]string{"work_state": "ato_work_todo", "work_start": "2027-01-28", "work_due": "2027-02-05", "work_assignee": sam})
	w.work("lamps", "prj_harbor", "work_item", "Lamps", "e1", map[string]string{"work_state": "ato_work_blocked", "work_due": "2027-01-31", "work_assignee": priya})
	w.work("old", "prj_harbor", "work_item", "Old lamps", "e1", map[string]string{"work_state": "ato_work_closed", "work_due": "2027-02-02"})
	w.run(`UPDATE project_work SET archived_at = NOW(), archived_closed = TRUE WHERE page_id = 'old'`)
	w.work("door", "prj_harbor", "work_item", "Repair the back door", "e2", map[string]string{"work_state": "ato_work_todo", "work_start": "2027-02-03", "work_assignee": sam})
	w.work("bike", "prj_harbor", "work_item", "A bike rack", "e2", nil)
	w.work("key", "prj_harbor", "work_item", "A second key", "e2", map[string]string{"work_state": "ato_work_closed"})
	w.work("park", "prj_per", "work_item", "A place to park", "", nil)
	w.work("city", "prj_per", "work_item", "Answer the city", "", map[string]string{"work_due": "2027-06-01", "work_assignee": sam})
	w.work("year", "prj_open", "work_item", "Budget of the year", "", map[string]string{"work_due": "2027-12-24", "work_assignee": sam})
	w.run(`INSERT INTO project_dates (id, project_id, name, first_day, last_day) VALUES ('d_own', 'prj_harbor', 'Supplier closed', '2027-02-10', '2027-02-20'), ('d_past', 'prj_harbor', 'Kickoff', '2027-01-05', NULL),
	       ('d_per', 'prj_per', 'City council', '2027-02-15', NULL), ('d_up', 'prj_open', 'Yearly audit', '2027-02-16', NULL), ('d_gone', 'prj_harbor', 'Never', '2027-02-17', NULL)`)
	w.run(`UPDATE project_dates SET deleted_at = NOW() WHERE id = 'd_gone'`)
	return w
}

func (w *town) planned(who, path string) planned.Planned {
	w.t.Helper()
	var out planned.Planned
	require.Equal(w.t, http.StatusOK, w.send(who, http.MethodGet, path, "", &out), path)
	return out
}

func idsOf(p planned.Planned) (lines, dates []string) {
	lines, dates = []string{}, []string{}
	for _, l := range p.Lines {
		lines = append(lines, l.ID)
	}
	for _, d := range p.Dates {
		dates = append(dates, d.ID)
	}
	return lines, dates
}

const plan = "/projects/prj_harbor/timeline/planned"

// TestWhatIsPlannedInATimeRealDB (#3594): what has a day in the time, epics
// first, with the dates of the project and of the one above for whoever opens it.
func TestWhatIsPlannedInATimeRealDB(t *testing.T) {
	w := spring(t)
	const month = "?from=2027-01-25&to=2027-02-28"
	for query, want := range map[string]struct {
		lines, dates []string
		undated      int
	}{
		month:                                {[]string{"e1", "e2", "tills", "lamps", "door"}, []string{"d_own", "d_up"}, 1},
		"?from=2027-02-06&to=2027-02-28":     {[]string{"e2", "door"}, []string{"d_own", "d_up"}, 1},
		"?from=2027-01-01&to=2027-01-09":     {[]string{}, []string{"d_past"}, 1},
		"?to=2027-01-15":                     {[]string{"e1", "paint"}, []string{"d_past"}, 1},
		"?from=2027-04-30&to=2027-04-30":     {[]string{"e3", "e2", "door"}, []string{}, 1},
		month + "&include_sub_projects=true": {[]string{"e1", "e2", "tills", "lamps", "door"}, []string{"d_own", "d_per", "d_up"}, 2},
		"?from=2027-05-25&to=2027-06-28&include_sub_projects=true": {[]string{"e2", "door", "city"}, []string{}, 2},
		month + "&who=" + priya:    {[]string{"e1", "lamps"}, []string{}, 0},
		month + "&q=OPS+order":     {[]string{"e1", "tills"}, []string{}, 0},
		month + "&q=audit":         {[]string{}, []string{"d_up"}, 0},
		month + "&q=%25":           {[]string{}, []string{}, 0},
		month + "&kind=work":       {[]string{"e1", "e2", "tills", "lamps", "door"}, []string{}, 0},
		month + "&kind=site":       {[]string{}, []string{}, 0},
		month + "&what=work:close": {[]string{}, []string{}, 0},
		month + "&wrong=true":      {[]string{}, []string{}, 0},
		"?from=2027-02-05T23:30:00Z&to=2027-02-06T06:00:00Z&tz=Europe/Berlin": {[]string{"e2", "door"}, []string{}, 1},
	} {
		got := w.planned(priya, plan+query)
		lines, dates := idsOf(got)
		assert.Equal(t, want.lines, lines, query)
		assert.Equal(t, want.dates, dates, query)
		assert.Equal(t, want.undated, got.Undated, query)
		in := map[int][]string{1: {"prj_harbor"}, 2: {"prj_harbor", "prj_per"}}[want.undated]
		assert.Equal(t, in, got.UndatedIn, "where the link to them goes: %s", query)
	}

	got := w.planned(priya, plan+"?from=2027-01-01&to=2027-02-28")
	byID := map[string]planned.Line{}
	late := map[string]bool{}
	for _, l := range got.Lines {
		byID[l.ID], late[l.ID] = l, l.Late
	}
	assert.Equal(t, planned.Line{
		ID: "e1", Kind: "epic", Reference: "OPS-100", Title: "Fit out the store", Path: "/portal/projects/prj_harbor/work/OPS-100", Start: "2027-01-10", Due: "2027-01-30", Assignee: priya,
		Counts: &planned.Counts{Closed: 2, Total: 4}, Late: true, Project: "prj_harbor", ProjectName: "Harbor Street",
	}, byID["e1"], "what was archived when it was closed is counted")
	assert.Equal(t, planned.Line{
		ID: "tills", Kind: "work_item", Reference: "OPS-104", Title: "Order the tills", Path: "/portal/projects/prj_harbor/work/OPS-104", Start: "2027-01-28", Due: "2027-02-05",
		State: "todo", Assignee: sam, Epic: "e1", Project: "prj_harbor", ProjectName: "Harbor Street",
	}, byID["tills"])
	assert.Equal(t, &planned.Counts{Closed: 1, Total: 3}, byID["e2"].Counts)
	assert.True(t, byID["e2"].Ongoing)
	assert.Equal(t, map[string]bool{"e1": true, "e2": false, "paint": false, "tills": false, "lamps": true, "door": false}, late, "overdue is the due date alone")

	var no said
	assert.Equal(t, http.StatusBadRequest, w.send(priya, http.MethodGet, plan+"?from=2027-03-01&to=2027-02-01", "", &no))
	assert.Equal(t, "The end date is before the start date.", no.Detail)
	assert.Equal(t, http.StatusBadRequest, w.send(priya, http.MethodGet, plan+"?from=soon", "", &no))
	assert.Contains(t, no.Detail, "from is a date")
	assert.Equal(t, http.StatusBadRequest, w.send(priya, http.MethodGet, plan+"?tz=Mars/Base", "", nil))
}

// TestNothingPlannedIsToldToWhoDoesNotOpenItRealDB: a reader of the sub-project
// alone gets no date of the project above, in the list or in how far is planned;
// somebody on no team gets nothing; and a person's own is what they open now.
func TestNothingPlannedIsToldToWhoDoesNotOpenItRealDB(t *testing.T) {
	w := spring(t)
	const all = plan + "?to=2028-01-01&include_sub_projects=true"
	for who, want := range map[string][]string{priya: {"d_past", "d_own", "d_per", "d_up"}, sam: {"d_past", "d_own", "d_per"}, vera: {"d_past", "d_own", "d_per"}} {
		lines, dates := idsOf(w.planned(who, all))
		assert.Equal(t, want, dates, who)
		assert.ElementsMatch(t, []string{"e1", "e2", "e3", "paint", "tills", "lamps", "door", "city"}, lines, "%s sees the same work", who)
	}
	assert.Equal(t, http.StatusNotFound, w.send(olga, http.MethodGet, plan, "", nil))

	next := func(who, projectID string, sub bool, today string) string {
		day, err := w.plans.NextDay(t.Context(), project.Actor{Email: who}, projectID, sub, today)
		require.NoError(t, err)
		return day
	}
	w.run(`UPDATE project_dates SET first_day = '2027-09-09' WHERE id = 'd_up'`)
	assert.Equal(t, "2027-09-09", next(priya, "prj_harbor", false, "2027-02-01"))
	assert.Equal(t, "2027-02-20", next(sam, "prj_harbor", false, "2027-02-01"), "a closed epic is not planned, nor is the date above theirs")
	assert.Equal(t, "2027-06-01", next(sam, "prj_harbor", true, "2027-02-01"))
	assert.Empty(t, next(sam, "prj_harbor", false, "2027-02-20"), "a day is ahead until it has come")
	_, err := w.plans.NextDay(t.Context(), project.Actor{Email: olga}, "prj_harbor", false, "2027-02-01")
	require.ErrorIs(t, err, project.ErrNotFound)

	const mine = "/my-timeline/planned?to=2028-01-01"
	none := planned.Planned{Lines: []planned.Line{}, Dates: []projectdate.Date{}}
	lines, dates := idsOf(w.planned(sam, mine))
	assert.Equal(t, []string{"paint", "tills", "door", "city"}, lines, "what is assigned in a project they do not open is left out")
	assert.Equal(t, []string{"d_past", "d_own", "d_per"}, dates)
	lines, _ = idsOf(w.planned(priya, mine))
	assert.Equal(t, []string{"e1", "lamps"}, lines, "the epic they own and the item they do")
	assert.Equal(t, "2027-06-01", next(sam, "", false, "2027-02-01"))
	assert.Equal(t, none, w.planned(olga, mine))
	assert.Equal(t, none, w.planned("", mine), "nobody is not everybody")
	assert.Equal(t, none, w.planned(sam, mine+"&kind=comment"))
	got, err := w.plans.Of(t.Context(), project.Actor{Email: olga, Admin: true}, planned.Ask{Last: "2028-01-01"})
	require.NoError(t, err)
	assert.Equal(t, none, *got, "a project an administrator is not on is not theirs, though they open it")
	outside := project.Actor{Email: sam, External: true}
	got, err = w.plans.Of(t.Context(), outside, planned.Ask{Last: "2028-01-01"})
	require.NoError(t, err)
	assert.Equal(t, none, *got, "a person from outside is on no team, whatever a team names")
	day, err := w.plans.NextDay(t.Context(), outside, "", false, "2027-02-01")
	require.NoError(t, err)
	assert.Empty(t, day)

	require.NoError(t, w.team.RemoveMember(t.Context(), project.Actor{Email: priya}, "prj_harbor", sam, ""))
	assert.Equal(t, none, w.planned(sam, mine), "taken off the team")
	assert.Empty(t, next(sam, "", false, "2027-02-01"))
}

// TestAnAgentReadsWhatIsPlannedRealDB: a time that ends after today has the open
// work and the dates ahead before the history, on pages that neither repeat nor
// leave out one; any other call is the history alone.
func TestAnAgentReadsWhatIsPlannedRealDB(t *testing.T) {
	w := spring(t)
	w.run(`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, from_value, to_value, created_at) SELECT 'prj_harbor', 'work_created', $1, 'work_item', 'tills', '', '', TIMESTAMPTZ '2027-01-20 00:00Z' + n * INTERVAL '1 hour' FROM generate_series(1, 3) n`, sam)
	h := &planned.History{Past: &timeline.Service{Projects: w.team, DB: w.db}, Planned: w.plans}
	read := func(who string, q timeline.Query) ([]string, *timeline.Page) {
		q.Project = "prj_harbor"
		page, err := h.List(t.Context(), project.Actor{Email: who}, q)
		require.NoError(t, err)
		ids := []string{}
		for _, e := range page.Entries {
			if e.Planned {
				ids = append(ids, e.ID)
			} else {
				ids = append(ids, e.Action)
			}
		}
		return ids, page
	}
	until := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -20)
	whole := []string{"planned:d_up", "planned:d_own", "planned:tills", "planned:door", "work_created", "work_created", "work_created"}

	ids, page := read(priya, timeline.Query{To: until, From: from})
	require.Equal(t, whole, ids)
	assert.Equal(t, timeline.Entry{
		ID: "planned:tills", At: time.Date(2027, 2, 5, 0, 0, 0, 0, time.UTC), Kind: "project", Action: "planned", Planned: true, Name: "OPS-104 Order the tills",
		Summary: "OPS-104 Order the tills, starts 2027-01-28, due 2027-02-05, for " + sam, Path: "/portal/projects/prj_harbor/work/OPS-104", Project: "prj_harbor", ProjectName: "Harbor Street",
	}, page.Entries[2])
	assert.Equal(t, "Supplier closed, 2027-02-10 to 2027-02-20", page.Entries[1].Summary)

	for limit := 1; limit <= 8; limit++ {
		all, cursor := []string{}, ""
		for range whole {
			ids, page := read(priya, timeline.Query{To: until, From: from, Limit: limit, Cursor: cursor})
			require.LessOrEqual(t, len(ids), limit)
			all = append(all, ids...)
			if cursor = page.NextCursor; cursor == "" {
				break
			}
		}
		assert.Equal(t, whole, all, "%d a page", limit)
	}

	ids, _ = read(sam, timeline.Query{To: until, From: today})
	assert.Equal(t, []string{"planned:d_own", "planned:tills", "planned:door"}, ids, "no word of the project above")
	ids, _ = read(priya, timeline.Query{To: until, From: today.AddDate(0, 0, 5)})
	assert.Equal(t, []string{"planned:d_up", "planned:d_own"}, ids, "from a day ahead")
	ids, _ = read(priya, timeline.Query{To: until, From: today, Actor: sam})
	assert.Equal(t, []string{"planned:tills", "planned:door"}, ids)
	for name, q := range map[string]timeline.Query{
		"no end": {}, "an end yesterday": {To: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)}, "an action": {To: until, Actions: []string{"work_created"}}, "another kind": {To: until, Kinds: []string{"site"}},
	} {
		_, page := read(priya, q)
		for _, e := range page.Entries {
			assert.False(t, e.Planned, name)
		}
	}
	_, err := h.List(t.Context(), project.Actor{Email: olga}, timeline.Query{Project: "prj_harbor", To: until})
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = h.List(t.Context(), project.Actor{Email: priya}, timeline.Query{Project: "prj_harbor", To: until, Kinds: []string{"project", "bogus"}, Limit: 1})
	require.ErrorContains(t, err, "bogus")
}

// TestAnEntryStandsInTheTimeAskedForRealDB: what is planned stands at the first of
// its days in the time, and what only goes on through it has none and is left out,
// on every page.
func TestAnEntryStandsInTheTimeAskedForRealDB(t *testing.T) {
	w := spring(t)
	w.work("long", "prj_harbor", "work_item", "Rent the hall", "e2", map[string]string{"work_state": "ato_work_todo", "work_start": "2027-01-20", "work_due": "2027-03-01"})
	w.work("turned", "prj_harbor", "work_item", "Its dates are turned around", "e2", map[string]string{"work_state": "ato_work_todo", "work_start": "2027-02-12", "work_due": "2027-02-04"})
	w.run(`INSERT INTO project_dates (id, project_id, name, first_day, last_day) VALUES ('d_long', 'prj_harbor', 'Street closed', '2027-01-20', '2027-03-01'), ('d_ends', 'prj_harbor', 'Holidays', '2027-01-20', '2027-02-09')`)
	h := &planned.History{Past: &timeline.Service{Projects: w.team, DB: w.db}, Planned: w.plans}
	want := []string{"2027-02-10 planned:d_own", "2027-02-09 planned:d_ends", "2027-02-05 planned:tills", "2027-02-04 planned:turned", "2027-02-03 planned:door"}
	until := time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC)
	for limit := 1; limit <= 6; limit++ {
		got, cursor := []string{}, ""
		for range len(want) + 1 {
			page, err := h.List(t.Context(), project.Actor{Email: sam}, timeline.Query{Project: "prj_harbor", From: today, To: until, Limit: limit, Cursor: cursor})
			require.NoError(t, err)
			for _, e := range page.Entries {
				got = append(got, e.At.Format(time.DateOnly)+" "+e.ID)
			}
			if cursor = page.NextCursor; cursor == "" {
				break
			}
		}
		assert.Equal(t, want, got, "%d a page", limit)
	}
	lines, dates := idsOf(w.planned(sam, plan+"?from=2027-02-06&to=2027-02-07"))
	assert.Equal(t, []string{"e2", "long", "door", "turned"}, lines, "the drawing has what goes on through the time")
	assert.Equal(t, []string{"d_ends", "d_long"}, dates)
}

// TestClosedWorkWithoutADueDateHasItsStartAloneRealDB: only open work goes on
// without an end. What is closed is in the time it started, and in none after it.
func TestClosedWorkWithoutADueDateHasItsStartAloneRealDB(t *testing.T) {
	w := spring(t)
	w.work("e4", "prj_harbor", "epic", "Find the place", "", map[string]string{"epic_start": "2027-01-12", "epic_status": "ato_epic_closed"})
	w.work("e5", "prj_harbor", "epic", "Old habits", "", map[string]string{"epic_start": "2027-01-12", "epic_status": "ato_epic_archived"})
	w.work("visit", "prj_harbor", "work_item", "Visit the hall", "e4", map[string]string{"work_state": "ato_work_closed", "work_start": "2027-01-12"})
	for query, there := range map[string]bool{"?from=2027-01-12&to=2027-01-12": true, "?from=2027-01-01&to=2027-02-28": true, "?from=2027-01-13&to=2027-02-28": false, "?from=2027-02-01&to=2027-02-28": false, "?to=2027-01-11": false} {
		lines, _ := idsOf(w.planned(priya, plan+query))
		for _, id := range []string{"e4", "e5", "visit"} {
			assert.Equal(t, there, slices.Contains(lines, id), "%s %s", id, query)
		}
	}
	lines, _ := idsOf(w.planned(priya, plan+"?from=2027-06-01&to=2027-06-30"))
	assert.Equal(t, []string{"e2", "door"}, lines, "open work goes on")
}

// TestAThousandItemsAreReadInASecondRealDB (#3594): 60 epics with 1,000 items and
// 10,000 changes, for a project and for the person who does all of them, before
// the tables are analyzed and after.
func TestAThousandItemsAreReadInASecondRealDB(t *testing.T) {
	w := newTown(t)
	for _, q := range []string{
		`DELETE FROM project_work`,
		`DELETE FROM portal_knowledge_pages WHERE work_kind IS NOT NULL`,
		`INSERT INTO portal_knowledge_pages (id, title, body, project_id, work_kind) SELECT 'e' || i, 'Epic ' || i, repeat('Text of it. ', 50), 'prj_harbor', 'epic' FROM generate_series(1, 60) i`,
		`INSERT INTO portal_knowledge_pages (id, title, body, project_id, work_kind) SELECT 'i' || i, 'Work item ' || i, repeat('Text of it. ', 50), 'prj_harbor', 'work_item' FROM generate_series(1, 1000) i`,
		`INSERT INTO project_work (page_id, project_id, kind, number) SELECT 'e' || i, 'prj_harbor', 'epic', i FROM generate_series(1, 60) i`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT 'i' || i, 'prj_harbor', 'work_item', 100 + i, 'e' || i % 60 + 1 FROM generate_series(1, 1000) i`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
		 SELECT p.id || ':' || a.attr, 'knowledge_page', p.id, 'atr_' || CASE p.work_kind WHEN 'epic' THEN 'epic_' || replace(a.attr, 'assignee', 'owner') ELSE 'work_' || a.attr END, a.v
		   FROM (SELECT id, work_kind, (row_number() OVER (ORDER BY id))::int AS n FROM portal_knowledge_pages WHERE work_kind IS NOT NULL) p
		  CROSS JOIN LATERAL (VALUES ('start', to_char(DATE '2027-01-01' + p.n % 90, 'YYYY-MM-DD')), ('due', to_char(DATE '2027-01-05' + p.n % 90, 'YYYY-MM-DD')), ('assignee', 'sam@example.com')) a (attr, v)`,
		`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, from_value, to_value, created_at) SELECT 'prj_harbor', 'work_due', 'sam@example.com', 'work_item', 'i' || i % 1000 + 1, '', '2027-01-05', NOW() - i * INTERVAL '10 minutes' FROM generate_series(1, 10000) i`,
	} {
		w.run(q)
	}
	past := &timeline.Service{Projects: w.team, DB: w.db, NextDay: w.plans.NextDay}
	for _, analyzed := range []bool{false, true} {
		if analyzed {
			w.run("ANALYZE")
		}
		for name, read := range map[string]func(){
			"a project": func() {
				assert.Len(t, w.planned(sam, plan+"?from=2027-01-01&to=2027-06-30&include_sub_projects=true").Lines, 1060)
			},
			"a person": func() {
				assert.Len(t, w.planned(sam, "/my-timeline/planned?from=2027-01-01&to=2027-06-30").Lines, 1060)
			},
			"the filters": func() {
				got, err := past.Offer(t.Context(), project.Actor{Email: sam}, timeline.Ask{Project: "prj_harbor", To: time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)})
				require.NoError(t, err)
				assert.Equal(t, "2027-04-04", got.PlannedTo)
			},
		} {
			began := time.Now()
			read()
			took := time.Since(began)
			t.Logf("%s, analyzed %t: %v", name, analyzed, took)
			assert.Less(t, took, time.Second, "%s, analyzed %t", name, analyzed)
		}
	}
}
