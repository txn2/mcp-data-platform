//go:build integration

package projectpages

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// stops gives f a database that can be stopped.
func (f *fixture) stops(t *testing.T, dsn string) *testdb.Stops {
	t.Helper()
	var s *testdb.Stops
	f.DB, s = testdb.Stopping(t, dsn)
	return s
}

// state is all that a change of the pages writes.
func (f *fixture) state(t *testing.T) string {
	t.Helper()
	var out string
	require.NoError(t, f.db.QueryRow(`SELECT concat_ws(E'\n',
		(SELECT string_agg(concat_ws('|', id, title, parent_page_id, current_version, deleted_at), E'\n' ORDER BY id) FROM portal_knowledge_pages),
		(SELECT own_page_order::text || COALESCE(brief_page_id, '') FROM projects WHERE id = $1),
		(SELECT count(*) FROM project_events), (SELECT count(*) FROM undo_steps))`, harbor).Scan(&out))
	return out
}

// TestADatabaseThatStopsLeavesNothingHalfDoneRealDB: at whichever statement of
// a change the database fails, the person is told, and unless the change was
// complete nothing of it is kept.
func TestADatabaseThatStopsLeavesNothingHalfDoneRealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	f, ctx := harborStreetOn(t, db), context.Background()
	f.caller = sam
	tills, keys := f.add(t, "Tills", ""), f.add(t, "Keys", "")
	cards := f.add(t, "Cards", tills)
	f.add(t, "Refused", cards)
	s, step := f.stops(t, dsn), ""

	for _, c := range []struct {
		name string
		do   func() error
	}{
		{"add under", func() error {
			_, err := f.Create(ctx, sam, harbor, New{Text: Text{Title: "Added", Under: &tills}})
			return err
		}},
		{"move", func() error {
			_, err := f.Move(ctx, sam, harbor, cards, Place{Under: keys})
			return err
		}},
		{"delete", func() error {
			out, err := f.Delete(ctx, sam, harbor, cards, false)
			if err == nil {
				step = out.Undo.ID
			}
			return err
		}},
		{"take back", func() error { return undotest.TakeOn(ctx, f.Steps, step, sam.Email) }},
	} {
		t.Run(c.name, func(t *testing.T) { s.EachStatement(t, func() string { return f.state(t) }, c.do) })
	}
}

// TestAListThatCannotBeReadIsNoShortListRealDB: whichever part of it fails, the
// reader is told, and not shown the rest as if it were all.
func TestAListThatCannotBeReadIsNoShortListRealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	f, ctx := harborStreetOn(t, db), context.Background()
	page := f.add(t, "When a card is refused", "")
	s := f.stops(t, dsn)
	p, err := f.Projects.Open(ctx, sam, harbor, project.RoleMember, "adding a page")
	require.NoError(t, err)
	for name, read := range map[string]func() error{
		"list":                     func() error { _, err := f.List(ctx, viewer, harbor, "refused"); return err },
		"page":                     func() error { _, err := f.Read(ctx, viewer, harbor, page); return err },
		"versions":                 func() error { _, _, err := f.Versions(ctx, viewer, harbor, page, 0); return err },
		"whether a brief is there": func() error { return f.briefless(ctx, p) },
	} {
		s.EachRead(t, name, read)
	}
}

// meanwhile is the page store when somebody else is quicker, and one whose
// references cannot be written.
type meanwhile struct {
	knowledgepage.Store
	before func(call string)
	refs   error
}

func (m meanwhile) Get(ctx context.Context, id string) (*knowledgepage.Page, error) {
	m.before("get")
	return m.Store.Get(ctx, id)
}

func (m meanwhile) Update(ctx context.Context, id string, u knowledgepage.Update) error {
	m.before("update")
	return m.Store.Update(ctx, id, u)
}

func (m meanwhile) ReplaceEntityRefsBySource(ctx context.Context, page, source string, refs []knowledgepage.EntityRef) error {
	if m.refs != nil {
		return m.refs
	}
	return m.Store.ReplaceEntityRefsBySource(ctx, page, source, refs)
}

// TestAPageDeletedMeanwhileIsNotThereRealDB: somebody who opens or saves a page
// that another person deletes at that moment is told so, and it stays deleted.
func TestAPageDeletedMeanwhileIsNotThereRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	pages := f.Store
	for _, at := range []string{"get", "update"} {
		f.Store = pages
		page := f.add(t, "Keys", "")
		f.Store = meanwhile{Store: pages, before: func(call string) {
			if call == at {
				_, err := f.db.Exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = $1`, page)
				require.NoError(t, err)
			}
		}}
		_, err := f.Save(ctx, sam, harbor, page, Text{Title: "Keys", Body: "In the safe."})
		require.ErrorIs(t, err, project.ErrNotFound, at)
		assert.Empty(t, f.titles(t, ""), at)
	}
}

// TestATextIsSavedWithoutItsReferencesRealDB: what a text refers to is brought
// up to it, and a text whose references cannot be written is saved all the same.
func TestATextIsSavedWithoutItsReferencesRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	page := f.add(t, "Cards", "")
	refs := func() []string {
		all, err := f.Store.ListEntityRefs(ctx, page)
		require.NoError(t, err)
		out := []string{}
		for _, r := range all {
			out = append(out, r.RefPageID)
		}
		return out
	}
	_, err := f.Save(ctx, sam, harbor, page, Text{Title: "Cards", Body: "As in [Tills](mcp:knowledge_page:kp_shared)."})
	require.NoError(t, err)
	assert.Equal(t, []string{"kp_shared"}, refs())

	pages := f.Store
	f.Store = meanwhile{Store: pages, before: func(string) {}, refs: testdb.ErrStopped}
	saved, err := f.Save(ctx, sam, harbor, page, Text{Title: "Cards", Body: "Ask for another."})
	require.NoError(t, err)
	assert.Equal(t, "Ask for another.", saved.Body)
	assert.Equal(t, []string{"kp_shared"}, refs(), "until the next save")
	f.Store = pages
	_, err = f.Save(ctx, sam, harbor, page, Text{Title: "Cards", Body: "Ask for cash."})
	require.NoError(t, err)
	assert.Empty(t, refs())
}

// TestARefusedPageIsNotWrittenRealDB: what a page may not be, or where it may
// not stand, is said before anything of it is stored.
func TestARefusedPageIsNotWrittenRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	brief, err := f.Create(ctx, sam, harbor, New{Text: Text{Title: "The brief", Under: new("kp_shared")}, Brief: true})
	require.NoError(t, err)
	assert.Empty(t, brief.ParentPageID, "a brief stands under nothing")
	tills := f.add(t, "Tills", "")
	cards := f.add(t, "Cards", tills)
	was := f.state(t)
	for name, c := range map[string]struct {
		page, says string
		in         Text
	}{
		"no title":              {tills, "Give the page a title", Text{Title: " ", Body: "New"}},
		"under itself":          {tills, "under itself", Text{Title: "Tills", Body: "New", Under: &tills}},
		"under one under it":    {tills, "under itself", Text{Title: "Tills", Body: "New", Under: &cards}},
		"under one elsewhere":   {tills, "another page of this project", Text{Title: "Tills", Body: "New", Under: new("kp_shared")}},
		"a brief under another": {brief.ID, "stands first", Text{Title: "The brief", Body: "New", Under: &tills}},
	} {
		_, err := f.Save(ctx, sam, harbor, c.page, c.in)
		require.ErrorContains(t, err, c.says, name)
		assert.Equal(t, was, f.state(t), name)
	}
	_, err = f.Create(ctx, sam, harbor, New{Text: Text{Title: ""}})
	require.ErrorContains(t, err, "Give the page a title")
	_, err = f.Create(ctx, sam, harbor, New{Text: Text{Title: "Signs", Under: new("kp_shared")}})
	require.ErrorContains(t, err, "another page of this project")
	_, err = f.Create(ctx, viewer, harbor, New{Text: Text{Title: "Signs"}})
	require.ErrorIs(t, err, project.ErrNotAllowed)
	assert.Equal(t, was, f.state(t))

	_, err = f.Version(ctx, viewer, harbor, "kp_closed", 1)
	require.ErrorIs(t, err, project.ErrNotFound, "a page kept elsewhere is not read through the project")
	_, err = f.Version(ctx, other, harbor, tills, 1)
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestADeleteComesBackWholeOrNotRealDB: once a page of it is gone from Trash
// none of the others comes back, and one whose address was taken comes back
// without it.
func TestADeleteComesBackWholeOrNotRealDB(t *testing.T) {
	f, ctx := harborStreet(t), context.Background()
	f.caller = sam
	tills := f.add(t, "Tills", "")
	cards := f.add(t, "Cards", tills)
	slug := func(id string) (out sql.NullString) {
		require.NoError(t, f.db.QueryRow(`SELECT slug FROM portal_knowledge_pages WHERE id = $1`, id).Scan(&out))
		return out
	}
	_, err := f.db.Exec(`UPDATE portal_knowledge_pages SET slug = 'tills' WHERE id = $1`, tills)
	require.NoError(t, err)
	gone, err := f.Delete(ctx, sam, harbor, tills, true)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE portal_knowledge_pages SET slug = 'tills' WHERE id = 'kp_shared'`)
	require.NoError(t, err)
	require.NoError(t, undotest.TakeOn(ctx, f.Steps, gone.Undo.ID, sam.Email))
	assert.Equal(t, []string{"Tills", "  Cards"}, f.titles(t, ""))
	assert.False(t, slug(tills).Valid)
	assert.Equal(t, "tills", slug("kp_shared").String)

	gone, err = f.Delete(ctx, sam, harbor, tills, true)
	require.NoError(t, err)
	_, err = f.db.Exec(`DELETE FROM portal_knowledge_pages WHERE id = $1`, cards)
	require.NoError(t, err)
	require.ErrorIs(t, undotest.TakeOn(ctx, f.Steps, gone.Undo.ID, sam.Email), undo.ErrChanged)
	assert.Empty(t, f.titles(t, ""))
}
