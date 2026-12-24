//go:build integration

package workarchive

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// realProject is a project Dana leads, over a migrated database.
func realProject(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db := testdb.New(t)
	p := &project.Project{ID: "prj_1", Name: "Acme website", Status: project.StatusActive}
	require.NoError(t, projectstore.New(db).Insert(context.Background(), p, project.Member{Email: lead.Email, Role: project.RoleLead, AddedBy: lead.Email}))
	return &Service{DB: db, Work: &workitem.Service{DB: db, Projects: opens{role: project.RoleLead}}}, db
}

// add creates work items in one epic, or in Ongoing work when epic is "".
func add(t *testing.T, s *Service, epic, state string, titles ...string) []string {
	t.Helper()
	w, err := s.Work.Writing(context.Background(), lead)
	require.NoError(t, err)
	list := make([]workitem.ItemInput, len(titles))
	for i, title := range titles {
		list[i] = workitem.ItemInput{Project: "prj_1", Epic: epic, Title: title, State: state}
		if state == workitem.StateClosed {
			list[i].Outcome = workitem.OutcomeDone
		}
	}
	refs := []string{}
	for _, c := range w.CreateItems(context.Background(), list) {
		require.NoError(t, c.Err)
		refs = append(refs, c.Item.Reference)
	}
	return refs
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err)
}

func column(t *testing.T, s *Service, state string) []string {
	t.Helper()
	list, err := s.Work.List(context.Background(), lead, workitem.ItemFilter{States: []string{state}})
	require.NoError(t, err)
	out := []string{}
	for _, it := range list {
		out = append(out, it.Title)
	}
	return out
}

// TestUpgradeMovesDoingToToDoRealDB: migration 341 puts every Doing item in To
// Do ahead of the ones there, in the order it had, with its set_at kept and no
// history entry. A Doing an older replica writes afterwards reads as To Do.
func TestUpgradeMovesDoingToToDoRealDB(t *testing.T) {
	s, db := realProject(t)
	add(t, s, "", "todo", "t1", "t2")
	doing := add(t, s, "", "todo", "d1", "d2", "d3")
	const asDoing = `UPDATE item_attribute_values v SET text_value = 'ato_work_doing', match_text = 'ato_work_doing', set_at = '2026-11-01'
		FROM project_work w WHERE w.page_id = v.item_id AND v.attribute_id = 'atr_work_state' AND w.number >= $1`
	n, err := countOf(db, `SELECT number FROM project_work WHERE kind = 'work_item' ORDER BY number OFFSET 2 LIMIT 1`)
	require.NoError(t, err)
	exec(t, db, asDoing, n)
	before, err := countOf(db, `SELECT COUNT(*) FROM project_events`)
	require.NoError(t, err)

	up, err := os.ReadFile("../../../pkg/database/migrate/migrations/000341_work_archive.up.sql")
	require.NoError(t, err)
	exec(t, db, string(up))
	assert.Equal(t, []string{"d1", "d2", "d3", "t1", "t2"}, column(t, s, "todo"))
	left, err := countOf(db, `SELECT COUNT(*) FROM item_attribute_values WHERE text_value = 'ato_work_doing' OR match_text = 'ato_work_doing'`)
	require.NoError(t, err)
	assert.Zero(t, left)
	kept, err := countOf(db, `SELECT COUNT(*) FROM item_attribute_values WHERE attribute_id = 'atr_work_state' AND set_at = '2026-11-01'`)
	require.NoError(t, err)
	assert.Equal(t, len(doing), kept)
	after, err := countOf(db, `SELECT COUNT(*) FROM project_events`)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	exec(t, db, asDoing, n+2)
	assert.Len(t, column(t, s, "todo"), 5)
}

func countOf(db *sql.DB, q string, args ...any) (int, error) {
	var n int
	err := db.QueryRowContext(context.Background(), q, args...).Scan(&n)
	return n, err
}

// TestArchiveAndRestoreRealDB: an epic's progress stays as its closed items are
// archived, an archived Backlog item counts nowhere and does not hold the epic
// open, and each restored item is last in its column.
func TestArchiveAndRestoreRealDB(t *testing.T) {
	ctx := context.Background()
	s, db := realProject(t)
	epic, err := s.Work.CreateEpic(ctx, lead, workitem.EpicInput{Project: "prj_1", Title: "Launch", Due: "2027-03-01"})
	require.NoError(t, err)
	closed := add(t, s, epic.Reference, "closed", "c1", "c2", "c3", "c4")
	open := add(t, s, epic.Reference, "backlog", "b1")
	got, err := s.Archive(ctx, lead, []string{closed[0], closed[2]}, "prj_1")
	require.NoError(t, err)
	for _, c := range got {
		require.NoError(t, c.Err)
		assert.Equal(t, lead.Email, c.Item.ArchivedBy)
	}
	e, _, err := s.Work.Get(ctx, lead, epic.Reference, "")
	require.NoError(t, err)
	assert.Equal(t, 4, e.Counts.Closed)
	assert.Equal(t, 5, e.Counts.Total)
	assert.Equal(t, []string{"c2", "c4"}, column(t, s, "closed"))
	_, it, err := s.Work.Get(ctx, lead, closed[0], "")
	require.NoError(t, err)
	assert.NotNil(t, it.ArchivedAt)

	got, err = s.Archive(ctx, lead, open, "")
	require.NoError(t, err)
	require.NoError(t, got[0].Err)
	e, err = s.Work.UpdateEpic(ctx, lead, epic.Reference, "", workitem.EpicChange{Status: new("closed")})
	require.NoError(t, err, "an archived Backlog item does not hold the epic open")
	assert.Equal(t, 4, e.Counts.Total)

	got, err = s.Restore(ctx, lead, []string{closed[2], closed[0], open[0]}, "")
	require.NoError(t, err)
	require.NoError(t, got[0].Err)
	require.NoError(t, got[1].Err)
	require.ErrorContains(t, got[2].Err, "is closed or archived: reopen the epic first")
	assert.Equal(t, []string{"c2", "c4", "c1", "c3"}, column(t, s, "closed"), "restored at the end, in the order they had")
	n, err := countOf(db, `SELECT COUNT(*) FROM project_events WHERE action IN ('work_archived', 'work_restored')`)
	require.NoError(t, err)
	assert.Equal(t, 5, n)
}

// TestArchiveListRealDB runs every filter and order of the archive, and archives
// the 2,000 items closed before a date in one change.
func TestArchiveListRealDB(t *testing.T) {
	ctx := context.Background()
	s, db := realProject(t)
	titles := make([]string, 2003)
	for i := range titles {
		titles[i] = fmt.Sprintf("Item %04d", i)
	}
	add(t, s, "", "closed", titles...)
	exec(t, db, `UPDATE item_attribute_values v SET set_at = CASE WHEN w.number <= 4 THEN '2026-12-01T00:00:00Z'::timestamptz ELSE '2026-11-30T23:59:59Z'::timestamptz END
		FROM project_work w WHERE w.page_id = v.item_id AND v.attribute_id = 'atr_work_state'`)
	c, err := s.ClosedBefore(ctx, lead, "prj_1", "2026-12-01")
	require.NoError(t, err)
	assert.Equal(t, 2000, c.Count, "three closed on the day itself stay")
	_, err = s.ArchiveClosedBefore(ctx, lead, "prj_1", "2026-12-01", 1999)
	require.ErrorContains(t, err, "is now 2000, not 1999")
	c, err = s.ArchiveClosedBefore(ctx, lead, "prj_1", "2026-12-01", 2000)
	require.NoError(t, err)
	assert.Equal(t, 2000, c.Count)
	assert.Len(t, column(t, s, "closed"), 3)

	page := func(f workitem.ItemFilter) *workitem.ArchivePage {
		p, err := s.Work.ArchiveOf(ctx, lead, "prj_1", f)
		require.NoError(t, err)
		return p
	}
	assert.Equal(t, 2000, page(workitem.ItemFilter{}).Total)
	for _, sort := range workitem.Sorts {
		p := page(workitem.ItemFilter{Archive: workitem.ArchiveFilter{Sort: sort, Ascending: true, Offset: 1990}})
		assert.Len(t, p.Items, 10, sort)
	}
	last := page(workitem.ItemFilter{Archive: workitem.ArchiveFilter{Sort: workitem.SortTitle}}).Items[0]
	assert.Equal(t, "Item 2002", last.Title)
	assert.Equal(t, 1, page(workitem.ItemFilter{Query: last.Reference}).Total)
	assert.Equal(t, 1, page(workitem.ItemFilter{Query: "item 2002"}).Total)
	assert.Equal(t, 2000, page(workitem.ItemFilter{Archive: workitem.ArchiveFilter{ClosedFrom: "2026-11-30", ClosedTo: "2026-11-30", Outcome: "done"}}).Total)
	assert.Zero(t, page(workitem.ItemFilter{Archive: workitem.ArchiveFilter{ClosedTo: "2026-11-29"}}).Total)
	assert.Zero(t, page(workitem.ItemFilter{Archive: workitem.ArchiveFilter{ArchivedTo: "2026-01-01", ArchivedFrom: "2025-01-01"}}).Total)
	assert.Zero(t, page(workitem.ItemFilter{Archive: workitem.ArchiveFilter{Outcome: "backlog"}}).Total)
	b, err := s.Work.BoardOf(ctx, lead, "prj_1", workitem.ItemFilter{})
	require.NoError(t, err)
	assert.Len(t, b.Items, 0)
	assert.Equal(t, 3, b.ClosedHidden)
	require.True(t, b.CanArchive)
}
