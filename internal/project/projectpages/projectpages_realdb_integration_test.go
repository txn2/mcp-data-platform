//go:build integration

package projectpages

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const harbor = "prj_harbor"

var (
	priya  = project.Actor{Email: "priya@example.com"}
	sam    = project.Actor{Email: "sam@example.com"}
	viewer = project.Actor{Email: "vera@example.com"}
	other  = project.Actor{Email: "olga@example.com"}
)

// open is the linked pages anyone here opens.
type open map[string]bool

func (o open) Resolve(_ context.Context, _ project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if o[id] {
			out[id] = project.Item{Kind: kind, ID: id, Name: id, Path: "/portal/knowledge/" + id}
		}
	}
	return out, nil
}

type fixture struct {
	*Service
	db     *sql.DB
	caller project.Actor
}

// harborStreet is a project with a Lead, a Member and a Viewer, a brief, and
// one page kept elsewhere that they open and one they do not.
func harborStreet(t *testing.T) *fixture {
	t.Helper()
	return harborStreetOn(t, testdb.New(t))
}

func harborStreetOn(t *testing.T, db *sql.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	store, pages := projectstore.New(db), knowledgepage.NewPostgresStore(db)
	f := &fixture{db: db}
	f.Service = &Service{
		DB: db, Projects: &project.Service{Repo: store, Items: open{"kp_shared": true}}, Store: pages, Steps: undo.New(db),
		Actor:  func(context.Context) (project.Actor, bool) { return f.caller, true },
		Within: func(ctx context.Context, _ string) context.Context { return ctx },
		Revisions: func(ctx context.Context, page string, limit, skip int) ([]Revision, int, error) {
			all, total, err := pages.ListVersions(ctx, page, limit, skip)
			out := []Revision{}
			for _, v := range all {
				out = append(out, Revision{Version: v.Version, Note: v.ChangeSummary})
			}
			return out, total, err
		},
	}
	f.Register()
	require.NoError(t, store.Insert(ctx, &project.Project{ID: harbor, Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	for who, role := range map[string]string{sam.Email: project.RoleMember, viewer.Email: project.RoleViewer} {
		_, err := f.Projects.SetMember(ctx, priya, harbor, project.MemberInput{Email: who, Role: role}, nil)
		require.NoError(t, err)
	}
	for id, title := range map[string]string{"kp_shared": "Tills", "kp_closed": "The salary bands"} {
		require.NoError(t, pages.Insert(ctx, knowledgepage.Page{ID: id, Title: title, Body: "a refused card", Tags: []string{}, CreatedBy: "lena@example.com", UpdatedBy: "lena@example.com"}))
		require.NoError(t, store.AddLink(ctx, project.Link{ProjectID: harbor, Kind: project.KindKnowledgePage, ItemID: id, LinkedBy: priya.Email}))
	}
	return f
}

func (f *fixture) add(t *testing.T, title, under string) string {
	t.Helper()
	p, err := f.Create(context.Background(), sam, harbor, New{Text: Text{Title: title, Under: &under}})
	require.NoError(t, err)
	return p.ID
}

// titles is the list as a reader sees it, a page under another indented.
func (f *fixture) titles(t *testing.T, search string) []string {
	t.Helper()
	l, err := f.List(context.Background(), viewer, harbor, search)
	require.NoError(t, err)
	out := []string{}
	for _, r := range l.Own {
		out = append(out, strings.Repeat("  ", r.Depth)+r.Title)
	}
	return out
}

func (f *fixture) events(t *testing.T) []string {
	t.Helper()
	rows, err := f.db.Query(`SELECT action || ' ' || actor FROM project_events WHERE subject_kind = 'project_page' ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

// TestAPageGoesWhereItIsPutRealDB (#3323): under another and in the order given,
// with the pages under it, and without a new version or another day.
func TestAPageGoesWhereItIsPutRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	brief, err := f.Create(ctx, sam, harbor, New{Text: Text{Title: "Zero: the brief"}, Brief: true})
	require.NoError(t, err)
	_, err = f.Create(ctx, sam, harbor, New{Text: Text{Title: "Another brief"}, Brief: true})
	require.ErrorContains(t, err, "already has a main page")
	tills, cards, keys := f.add(t, "Tills", ""), f.add(t, "Cards", ""), f.add(t, "Keys", "")
	refused := f.add(t, "When a card is refused", cards)
	assert.Equal(t, []string{"Zero: the brief", "Cards", "  When a card is refused", "Keys", "Tills"}, f.titles(t, ""), "by title until somebody orders them")

	was, err := f.Read(ctx, sam, harbor, cards)
	require.NoError(t, err)
	moved, err := f.Move(ctx, sam, harbor, cards, Place{Under: tills})
	require.NoError(t, err)
	assert.Equal(t, tills, moved.ParentPageID)
	assert.Equal(t, was.Version, moved.Version)
	assert.Equal(t, was.UpdatedAt, moved.UpdatedAt)
	assert.Equal(t, []string{"Zero: the brief", "Keys", "Tills", "  Cards", "    When a card is refused"}, f.titles(t, ""))
	_, err = f.Move(ctx, sam, harbor, tills, Place{Before: keys})
	require.NoError(t, err)
	assert.Equal(t, []string{"Zero: the brief", "Tills", "  Cards", "    When a card is refused", "Keys"}, f.titles(t, ""))
	assert.Equal(t, []string{"page_moved sam@example.com"}, f.events(t), "another order is no event")

	for name, c := range map[string]struct {
		page string
		to   Place
		says string
	}{
		"under a page under it": {tills, Place{Under: refused}, "under itself"},
		"under itself":          {tills, Place{Under: tills}, "under itself"},
		"under another's page":  {tills, Place{Under: "kp_shared"}, "must be in the same project"},
		"under no page":         {tills, Place{Under: "kp_none"}, "must be in the same project"},
		"before one elsewhere":  {keys, Place{Before: cards}, "The page order has changed"},
		"the brief":             {brief.ID, Place{Under: tills}, "The main page is always first"},
	} {
		_, err := f.Move(ctx, sam, harbor, c.page, c.to)
		require.ErrorContains(t, err, c.says, name)
	}
	_, err = f.Move(ctx, viewer, harbor, keys, Place{})
	require.ErrorIs(t, err, project.ErrNotAllowed)
	_, err = f.Move(ctx, other, harbor, keys, Place{})
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = f.Move(ctx, sam, harbor, "kp_shared", Place{})
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestASearchReadsTheTextRealDB (#3323): of the project's pages and of the ones
// kept elsewhere that the reader opens; the others are a number.
func TestASearchReadsTheTextRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	_, err := f.Create(ctx, sam, harbor, New{Text: Text{Title: "Cards", Body: "When a card is REFUSED, ask for another."}})
	require.NoError(t, err)
	f.add(t, "Keys", "")
	l, err := f.List(ctx, viewer, harbor, "refused card")
	require.NoError(t, err)
	require.Len(t, l.Own, 1)
	assert.Contains(t, l.Own[0].Passage, "REFUSED")
	require.Len(t, l.Linked, 1)
	assert.Equal(t, "/portal/knowledge/kp_shared", l.Linked[0].Path)
	assert.Equal(t, 1, l.Hidden)
	assert.False(t, l.CanWrite)
	assert.Empty(t, f.titles(t, "100%"), "a percent sign stands for itself")
	l, err = f.List(ctx, sam, harbor, "")
	require.NoError(t, err)
	assert.True(t, l.CanWrite)
	assert.False(t, l.CanArrange)
	_, err = f.List(ctx, other, harbor, "")
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestTheSecondOfTwoPeopleIsToldRealDB (#3324): and nothing of theirs is kept,
// the new place included.
func TestTheSecondOfTwoPeopleIsToldRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	keys, tills := f.add(t, "Keys", ""), f.add(t, "Tills", "")
	first := basedon.With(ctx, "1")
	saved, err := f.Save(first, sam, harbor, keys, Text{Title: "Keys", Body: "In the safe.", Tags: []string{"stores", " stores "}, Under: &tills, ChangeSummary: "Where they are"})
	require.NoError(t, err)
	assert.Equal(t, 2, saved.Version)
	assert.Equal(t, tills, saved.ParentPageID)
	assert.Equal(t, []string{"stores"}, saved.Tags)
	top := ""
	_, err = f.Save(first, priya, harbor, keys, Text{Title: "Keys", Body: "With the manager.", Under: &top})
	stale := &basedon.StaleError{}
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, sam.Email, stale.By)
	now, err := f.Read(ctx, viewer, harbor, keys)
	require.NoError(t, err)
	assert.Equal(t, "In the safe.", now.Body)
	assert.Equal(t, tills, now.ParentPageID)

	same, err := f.Save(ctx, sam, harbor, keys, Text{Title: "Keys", Body: "In the safe.", Tags: []string{"stores"}})
	require.NoError(t, err)
	assert.Equal(t, 2, same.Version, "nothing was changed")
	assert.Equal(t, tills, same.ParentPageID, "a save without a place leaves it")

	list, total, err := f.Versions(ctx, viewer, harbor, keys, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Equal(t, "Where they are", list[0].Note)
	v, err := f.Version(ctx, viewer, harbor, keys, 1)
	require.NoError(t, err)
	assert.Empty(t, v.Body)
	_, err = f.Version(ctx, viewer, harbor, keys, 9)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, _, err = f.Versions(ctx, other, harbor, keys, 0)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, _, err = f.Versions(ctx, viewer, harbor, "kp_closed", 0)
	require.ErrorIs(t, err, project.ErrNotFound, "a page kept elsewhere is not read through the project")
	_, err = f.Save(ctx, viewer, harbor, keys, Text{Title: "Keys"})
	require.ErrorIs(t, err, project.ErrNotAllowed)
}

// TestAWorkItemIsNoPageRealDB (#3324): its text is changed on its own page,
// with its own checks.
func TestAWorkItemIsNoPageRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	var epic string
	require.NoError(t, f.db.QueryRow(`SELECT page_id FROM project_work WHERE project_id = $1`, harbor).Scan(&epic))
	_, err := f.Read(ctx, priya, harbor, epic)
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = f.Save(ctx, priya, harbor, epic, Text{Title: "Mine"})
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = f.Delete(ctx, priya, harbor, epic, false)
	require.ErrorIs(t, err, project.ErrNotFound)
	assert.Empty(t, f.titles(t, ""))
}

// TestADeletedPageComesBackRealDB (#3323): the pages under it go one level up,
// or with it, and are where they were after an undo, unless moved since.
func TestADeletedPageComesBackRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	f.caller = sam
	tills := f.add(t, "Tills", "")
	cards := f.add(t, "Cards", tills)
	f.add(t, "Refused", cards)
	f.add(t, "Tapped", cards)
	before := f.titles(t, "")

	gone, err := f.Delete(ctx, sam, harbor, cards, false)
	require.NoError(t, err)
	assert.Equal(t, 1, gone.Pages)
	assert.Len(t, gone.Moved, 2)
	assert.Equal(t, []string{"Tills", "  Refused", "  Tapped"}, f.titles(t, ""))
	require.ErrorIs(t, undotest.TakeOn(ctx, f.Steps, gone.Undo.ID, priya.Email), undo.ErrNotThere)
	require.NoError(t, undotest.TakeOn(ctx, f.Steps, gone.Undo.ID, sam.Email))
	assert.Equal(t, before, f.titles(t, ""))

	gone, err = f.Delete(ctx, sam, harbor, tills, true)
	require.NoError(t, err)
	assert.Equal(t, 4, gone.Pages)
	assert.Empty(t, f.titles(t, ""))
	f.caller = viewer
	require.ErrorIs(t, undotest.TakeOn(ctx, f.Steps, gone.Undo.ID, sam.Email), undo.ErrNotAllowed, "no longer a Member")
	assert.Empty(t, f.titles(t, ""))
	_, err = f.Delete(ctx, viewer, harbor, tills, false)
	require.ErrorIs(t, err, project.ErrNotAllowed)
	assert.Equal(t, []string{
		"page_deleted sam@example.com", "page_restored sam@example.com", "page_deleted sam@example.com",
		"page_deleted sam@example.com", "page_deleted sam@example.com", "page_deleted sam@example.com",
	}, f.events(t))
}

// TestTextHasLimits (#3324): each said with its field, and what was longer
// before them can be saved as it is.
func TestTextHasLimits_RealDB(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	tags := make([]string, 21)
	for i := range tags {
		tags[i] = long(i + 1)
	}
	for says, in := range map[string]Text{
		"Enter a title":                         {Title: "  "},
		"title can have up to 200":              {Title: long(201)},
		"summary can have up to 300":            {Title: "A", Summary: long(301)},
		"longer than 1 MB":                      {Title: "A", Body: strings.Repeat("a", project.MaxPageBody+1)},
		"up to 20 tags":                         {Title: "A", Tags: tags},
		"tag can have up to 50":                 {Title: "A", Tags: []string{long(51)}},
		"The change summary can have up to 200": {Title: "A", ChangeSummary: long(201)},
	} {
		require.ErrorContains(t, in.check(&knowledgepage.Page{}), says)
	}
	old := Text{Title: long(250), Summary: long(400), Tags: []string{long(60)}}
	require.NoError(t, old.check(&knowledgepage.Page{Title: long(250), Summary: long(400), Tags: []string{long(60)}}))
	most := Text{Title: long(200), Summary: long(300), Tags: tags[:20]}
	require.NoError(t, most.check(&knowledgepage.Page{}))
}

// TestALinkedPageSaysWhereItStandsRealDB (#3323): under which pages of
// Knowledge, the top one first, and by which project it is kept. A page above
// it that the reader may not read is neither named nor counted.
func TestALinkedPageSaysWhereItStandsRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	_, err := f.db.Exec(`INSERT INTO projects (id, name, created_by) VALUES ('prj_pay', 'Payroll', 'olga@example.com')`)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id, parent_page_id) VALUES
		('kp_top', 'top', 'How we work', '', NULL, NULL), ('kp_pay', 'pay', 'Salaries', '', 'prj_pay', 'kp_top'), ('kp_mid', 'mid', 'In the store', '', NULL, 'kp_pay')`)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE portal_knowledge_pages SET parent_page_id = 'kp_mid' WHERE id = 'kp_shared'`)
	require.NoError(t, err)

	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: []string{harbor}}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	l, err := f.List(ctx, viewer, harbor, "")
	require.NoError(t, err)
	require.Len(t, l.Linked, 1)
	assert.Equal(t, []Above{{"kp_top", "How we work"}, {"kp_mid", "In the store"}}, l.Linked[0].Section)
	assert.Empty(t, l.Linked[0].KeptBy)
	assert.Equal(t, 1, l.Hidden)

	// A page put under itself by a faulty write ends the walk all the same.
	_, err = f.db.Exec(`UPDATE portal_knowledge_pages SET parent_page_id = 'kp_mid' WHERE id = 'kp_top'`)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE portal_knowledge_pages SET project_id = 'prj_pay' WHERE id = 'kp_shared'`)
	require.NoError(t, err)
	knowledgepage.SetProjectScope(nil)
	l, err = f.List(ctx, priya, harbor, "")
	require.NoError(t, err)
	assert.Equal(t, "Payroll", l.Linked[0].KeptBy)
	for _, own := range l.Own {
		assert.Empty(t, own.KeptBy, "the project's own pages do not name it")
	}
}

// TestAPageNamesTheWorkThatUsesItRealDB (#3323): the work items of the project
// whose text names it, not those of another project.
func TestAPageNamesTheWorkThatUsesItRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	page := f.add(t, "When a card is refused", "")
	got, err := f.Read(ctx, viewer, harbor, page)
	require.NoError(t, err)
	assert.Equal(t, []User{}, got.UsedBy)

	run := func(query string, args ...any) {
		_, err := f.db.Exec(query, args...)
		require.NoError(t, err)
	}
	run(`INSERT INTO projects (id, name, work_key, created_by) VALUES ('prj_pay', 'Payroll', 'PAY', 'olga@example.com')`)
	run(`UPDATE projects SET work_key = 'OPS' WHERE id = $1`, harbor)
	for i, w := range []struct{ id, project, title, body string }{
		{"w1", harbor, "Order the tills", "As in [the page](mcp:knowledge_page:" + page + ")."},
		{"w2", harbor, "Print the signs", "Nothing"},
		{"w3", "prj_pay", "Pay the till", page},
		{"w4", harbor, "Taken away", page},
	} {
		run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id, work_kind) VALUES ($1, $1, $2, $3, $4, 'work_item')`, w.id, w.title, w.body, w.project)
		run(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ($1, $2, 'work_item', $3)`, w.id, w.project, 41+i)
	}
	run(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'w4'`)
	got, err = f.Read(ctx, viewer, harbor, page)
	require.NoError(t, err)
	assert.Equal(t, []User{{ID: "w1", Reference: "OPS-41", Title: "Order the tills"}}, got.UsedBy)
	_, err = f.Read(ctx, other, harbor, page)
	require.ErrorIs(t, err, project.ErrNotFound)
}
