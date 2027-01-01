//go:build integration

package projectdate_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

const (
	north = "prj_north"
	pier  = "prj_pier"
)

var (
	ines = project.Actor{Email: "ines@example.com"} // leads both
	theo = project.Actor{Email: "theo@example.com"} // a Member of Pier alone
	vik  = project.Actor{Email: "vik@example.com"}  // a Viewer of Pier alone
	out  = project.Actor{Email: "out@example.com"}
)

type callerKey struct{}

// harbour is the project North and Pier under it, which has an epic, a work
// item and a page.
type harbour struct {
	*projectdate.Service
	t     *testing.T
	db    *sql.DB
	steps *undo.Steps
}

func newHarbour(t *testing.T) *harbour {
	t.Helper()
	db, ctx := testdb.New(t), t.Context()
	store := projectstore.New(db)
	team := &project.Service{Repo: store}
	lead := project.Member{Email: ines.Email, Role: project.RoleLead, AddedBy: ines.Email}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: north, Name: "North", Status: project.StatusActive}, lead))
	require.NoError(t, store.Insert(ctx, &project.Project{ID: pier, Name: "Pier", Status: project.StatusActive, ParentID: north}, lead))
	for _, in := range []project.MemberInput{{Email: theo.Email, Role: project.RoleMember}, {Email: vik.Email, Role: project.RoleViewer}} {
		_, err := team.SetMember(ctx, ines, pier, in, nil)
		require.NoError(t, err)
	}
	for _, q := range []string{
		`UPDATE projects SET work_key = 'PIE' WHERE id = 'prj_pier'`,
		`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ('ep', 'Build the pier', 'prj_pier', 'epic'), ('it', 'Order the piles', 'prj_pier', 'work_item'),
		        ('pg', 'Tides', 'prj_pier', NULL), ('far', 'Budget', 'prj_north', NULL)`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) VALUES ('ep', 'prj_pier', 'epic', 90, NULL), ('it', 'prj_pier', 'work_item', 91, 'ep')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	h := &harbour{t: t, db: db, steps: undo.New(db)}
	h.Service = &projectdate.Service{DB: db, Projects: team, Steps: h.steps}
	h.Register(func(ctx context.Context) (project.Actor, bool) {
		who, ok := ctx.Value(callerKey{}).(project.Actor)
		return who, ok
	})
	return h
}

func (h *harbour) add(who project.Actor, in projectdate.Input) *projectdate.Saved {
	h.t.Helper()
	got, err := h.Add(h.t.Context(), who, pier, in)
	require.NoError(h.t, err)
	return got
}

func (h *harbour) back(who project.Actor, t *undo.Ticket) error {
	h.t.Helper()
	require.NotNil(h.t, t)
	return undotest.TakeOn(context.WithValue(h.t.Context(), callerKey{}, who), h.steps, t.ID, who.Email)
}

// seen is each date a person sees of Pier, as "name first last vN".
func (h *harbour) seen(who project.Actor) []string {
	h.t.Helper()
	list, err := h.List(h.t.Context(), who, pier)
	require.NoError(h.t, err)
	lines := []string{}
	for _, d := range list.Dates {
		lines = append(lines, strings.Join(strings.Fields(d.Name+" "+d.First+" "+d.Last), " "))
	}
	return lines
}

func day(name, first string) projectdate.Input {
	return projectdate.Input{Name: &name, First: &first}
}

// TestEachChangeOfADateIsTakenBackRealDB (#3592): an added date goes, a changed
// one is what it was, and a deleted one is there again; what somebody else
// changed since stays as they left it.
func TestEachChangeOfADateIsTakenBackRealDB(t *testing.T) {
	h, ctx := newHarbour(t), t.Context()
	added := h.add(theo, day(" Launch ", "2027-05-03"))
	assert.Equal(t, 1, added.Version)
	assert.Equal(t, []string{"Launch 2027-05-03"}, h.seen(vik))

	changed, err := h.Change(ctx, theo, pier, added.ID, projectdate.Input{Last: new("2027-05-07"), Note: new("Everybody is there."), BaseVersion: 1})
	require.NoError(t, err)
	assert.Equal(t, []string{"Launch 2027-05-03 2027-05-07"}, h.seen(vik))
	require.ErrorIs(t, h.back(theo, added.Undo), undo.ErrChanged, "it was changed since it was added")
	require.NoError(t, h.back(theo, changed.Undo))
	assert.Equal(t, []string{"Launch 2027-05-03"}, h.seen(vik))

	same, err := h.Change(ctx, theo, pier, added.ID, day("Launch", "2027-05-03"))
	require.NoError(t, err)
	assert.Nil(t, same.Undo, "nothing changed")
	assert.Equal(t, 3, same.Version)

	gone, err := h.Remove(ctx, theo, pier, added.ID)
	require.NoError(t, err)
	assert.Empty(t, h.seen(vik))
	_, err = h.Remove(ctx, theo, pier, added.ID)
	require.ErrorIs(t, err, projectdate.ErrDeleted)
	_, err = h.Change(ctx, ines, pier, added.ID, projectdate.Input{Name: new("Start"), Restore: true})
	require.ErrorIs(t, err, projectdate.ErrDeleted, "only who deleted it puts it back with a change")
	require.NoError(t, h.back(theo, gone))
	assert.Equal(t, []string{"Launch 2027-05-03"}, h.seen(vik))

	_, err = h.Remove(ctx, theo, pier, added.ID)
	require.NoError(t, err)
	kept, err := h.Change(ctx, theo, pier, added.ID, projectdate.Input{Name: new("Start"), Restore: true, BaseVersion: 1})
	require.NoError(t, err)
	assert.NotNil(t, kept.Undo)
	assert.Equal(t, []string{"Start 2027-05-03"}, h.seen(vik))

	other := h.add(theo, day("Audit", "2027-06-01"))
	require.NoError(t, h.back(theo, other.Undo))
	assert.Equal(t, []string{"Start 2027-05-03"}, h.seen(vik))
}

// TestWhoReadsAndChangesDatesRealDB (#3592): a Viewer reads and changes nothing, a
// date of the project above is there for who opens that one, and nobody else
// learns that there are any.
func TestWhoReadsAndChangesDatesRealDB(t *testing.T) {
	h, ctx := newHarbour(t), t.Context()
	d := h.add(theo, day("Launch", "2027-05-03"))
	_, err := h.Add(ctx, ines, north, day("Audit", "2027-04-01"))
	require.NoError(t, err)

	assert.Equal(t, []string{"Audit 2027-04-01", "Launch 2027-05-03"}, h.seen(ines))
	assert.Equal(t, []string{"Launch 2027-05-03"}, h.seen(theo))
	for _, who := range []project.Actor{ines, theo, vik} {
		list, err := h.List(ctx, who, pier)
		require.NoError(t, err)
		assert.Equal(t, who.Email != vik.Email, list.CanWrite, who.Email)
	}
	above, err := h.Above(ctx, ines, pier)
	require.NoError(t, err)
	assert.Equal(t, []string{north}, above)
	above, err = h.Above(ctx, theo, pier)
	require.NoError(t, err)
	assert.Empty(t, above)

	for _, who := range []project.Actor{vik, out} {
		_, err := h.Add(ctx, who, pier, day("Mine", "2027-05-04"))
		require.Error(t, err, who.Email)
		_, err = h.Change(ctx, who, pier, d.ID, projectdate.Input{Name: new("Mine")})
		require.Error(t, err, who.Email)
		_, err = h.Remove(ctx, who, pier, d.ID)
		require.Error(t, err, who.Email)
	}
	_, err = h.List(ctx, out, pier)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = h.Above(ctx, out, pier)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = h.Change(ctx, ines, north, d.ID, projectdate.Input{Name: new("Mine")})
	require.ErrorIs(t, err, projectdate.ErrNotThere, "it is not of that project")
}

// TestWhatCannotBeADateRealDB (#3592): each refusal says what is wrong, and leaves
// nothing behind.
func TestWhatCannotBeADateRealDB(t *testing.T) {
	h, ctx := newHarbour(t), t.Context()
	with := func(in projectdate.Input, change func(*projectdate.Input)) projectdate.Input {
		change(&in)
		return in
	}
	ok := day("Launch", "2027-05-03")
	for name, c := range map[string]struct {
		in   projectdate.Input
		says string
	}{
		"no name":               {day("  ", "2027-05-03"), "needs a name"},
		"a long name":           {day(strings.Repeat("é", projectdate.MaxName+1), "2027-05-03"), "at most 120 characters"},
		"a long note":           {with(ok, func(in *projectdate.Input) { in.Note = new(strings.Repeat("n", projectdate.MaxNote+1)) }), "at most 500 characters"},
		"no such day":           {day("Launch", "2027-02-30"), "first day of a date is written as YYYY-MM-DD"},
		"a last day in words":   {with(ok, func(in *projectdate.Input) { in.Last = new("Friday") }), "last day of a date is written as YYYY-MM-DD"},
		"the last before first": {with(ok, func(in *projectdate.Input) { in.Last = new("2027-05-02") }), "is before the first"},
		"a page elsewhere":      {with(ok, func(in *projectdate.Input) { in.Link = new("far") }), "no epic, work item or page"},
		"an epic by a page":     {with(ok, func(in *projectdate.Input) { in.Link = new("epic:pg") }), "no epic, work item or page"},
	} {
		_, err := h.Add(ctx, theo, pier, c.in)
		var refused *project.RefusedError
		require.ErrorAs(t, err, &refused, name)
		assert.Contains(t, refused.Msg, c.says, name)
	}
	assert.Empty(t, h.seen(theo))

	d := h.add(theo, with(ok, func(in *projectdate.Input) { in.Last = new("2027-05-03") }))
	assert.Empty(t, d.Last, "a range of one day is that day")
	_, err := h.Change(ctx, theo, pier, d.ID, projectdate.Input{Name: new("Start"), BaseVersion: 7})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)

	_, err = h.db.ExecContext(ctx, `INSERT INTO project_dates (id, project_id, name, first_day) SELECT 'd' || n, 'prj_pier', 'Day', '2027-01-01'::date + n FROM generate_series(2, $1) n`, projectdate.MaxDates)
	require.NoError(t, err)
	_, err = h.Add(ctx, theo, pier, ok)
	require.ErrorContains(t, err, "at most 500 dates")
}

// TestWhatADateIsAboutRealDB (#3592): an epic, a work item or a page, by its
// reference or its id, and a page that is deleted leaves the date without a link.
func TestWhatADateIsAboutRealDB(t *testing.T) {
	h, ctx := newHarbour(t), t.Context()
	for link, want := range map[string]projectdate.Link{
		"PIE-90":       {Kind: "epic", ID: "ep", Reference: "PIE-90", Title: "Build the pier", Path: "/portal/projects/prj_pier/work/PIE-90"},
		"work_item:it": {Kind: "work_item", ID: "it", Reference: "PIE-91", Title: "Order the piles", Path: "/portal/projects/prj_pier/work/PIE-91"},
		"pg":           {Kind: "page", ID: "pg", Title: "Tides", Path: "/portal/projects/prj_pier/knowledge/pg"},
	} {
		in := day("Launch", "2027-05-03")
		in.Link = &link
		got := h.add(theo, in)
		require.NotNil(t, got.Link, link)
		assert.Equal(t, want, *got.Link, link)
		cleared, err := h.Change(ctx, theo, pier, got.ID, projectdate.Input{Link: new("")})
		require.NoError(t, err)
		assert.Nil(t, cleared.Link, link)
	}
	in := day("Low tide", "2027-05-04")
	in.Link = new("pg")
	h.add(theo, in)
	_, err := h.db.ExecContext(ctx, `UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'pg'`)
	require.NoError(t, err)
	of, err := h.Of(ctx, []string{pier}, "2027-05-04", "")
	require.NoError(t, err)
	require.Len(t, of, 1)
	assert.Nil(t, of[0].Link)
}

// TestTheDatesOfATimeRealDB (#3594): a range is in each time it reaches into, and
// the last day after a day is the end of the last range.
func TestTheDatesOfATimeRealDB(t *testing.T) {
	h, ctx := newHarbour(t), t.Context()
	h.add(theo, day("Launch", "2027-05-03"))
	closed := day("Closed", "2027-04-28")
	closed.Last = new("2027-05-02")
	h.add(theo, closed)
	for _, c := range []struct {
		first, last string
		want        []string
	}{
		{"", "", []string{"Closed", "Launch"}},
		{"2027-05-02", "2027-05-02", []string{"Closed"}},
		{"2027-05-03", "", []string{"Launch"}},
		{"", "2027-04-27", []string{}},
	} {
		found, err := h.Of(ctx, []string{pier}, c.first, c.last)
		require.NoError(t, err)
		names := []string{}
		for _, d := range found {
			names = append(names, d.Name)
		}
		assert.Equal(t, c.want, names, c.first+" to "+c.last)
	}
	for after, want := range map[string]string{"2027-04-01": "2027-05-03", "2027-05-03": ""} {
		next, err := h.NextDay(ctx, []string{pier}, after)
		require.NoError(t, err)
		assert.Equal(t, want, next, after)
	}
	require.NoError(t, h.db.Close())
	_, err := h.Of(ctx, []string{pier}, "", "")
	require.Error(t, err)
	_, err = h.NextDay(ctx, []string{pier}, "2027-05-03")
	require.Error(t, err)
}
