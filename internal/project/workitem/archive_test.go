package workitem

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// asked is a list's conditions and what they were given.
func asked(f ItemFilter) (cond string, given []any) {
	st := &worksql.Statement{Args: []any{pq.Array([]string{"prj_1"})}}
	f.conditions(st, "2026-12-22")
	return st.And(), st.Args[1:]
}

// TestAListLeavesArchivedItemsOut: only a list that asks for archived items
// holds them, and a read by id holds an item wherever it is.
func TestAListLeavesArchivedItemsOut(t *testing.T) {
	cond, _ := asked(ItemFilter{Query: "survey"})
	assert.Contains(t, cond, "w.archived_at IS NULL")
	cond, _ = asked(ItemFilter{Archived: ArchivedOnly})
	assert.Contains(t, cond, "w.archived_at IS NOT NULL")
	cond, _ = asked(ItemFilter{Archived: ArchivedToo})
	assert.NotContains(t, cond, "archived_at")
	cond, _ = asked(ItemFilter{IDs: []string{"kp_a"}})
	assert.NotContains(t, cond, "archived_at")
}

func TestArchiveFilter(t *testing.T) {
	f, err := ArchiveFilter{
		Outcome: " Done ", ClosedFrom: "2026-11-01", ClosedTo: "2026-11-30", ArchivedFrom: "2026-12-01", ArchivedTo: "2026-12-31",
		Sort: "Closed", Offset: -3,
	}.checked()
	require.NoError(t, err)
	assert.Equal(t, 0, f.Offset)
	list := ItemFilter{Archived: ArchivedOnly, Archive: f}
	cond, args := asked(list)
	assert.Contains(t, cond, "oc.text_value = $2")
	assert.Equal(t, []any{
		"ato_work_done", "2026-11-01T00:00:00Z", "2026-12-01T00:00:00Z", "2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z",
	}, args, "both ends of a range are in it")
	assert.Equal(t, " ORDER BY CASE WHEN st.text_value = 'ato_work_closed' THEN st.set_at END DESC NULLS LAST, w.page_id", list.order())
	list.Archive.Sort, list.Archive.Ascending = SortTitle, true
	assert.Equal(t, " ORDER BY LOWER(pg.title) ASC NULLS LAST, w.page_id", list.order())
	list.Archived = ArchivedOut
	assert.Equal(t, itemOrder, list.order(), "the board keeps its own order")

	f, err = ArchiveFilter{Outcome: "backlog"}.checked()
	require.NoError(t, err)
	assert.Equal(t, SortArchived, f.Sort)
	cond, _ = asked(ItemFilter{Archived: ArchivedOnly, Archive: f})
	assert.Contains(t, cond, "NOT w.archived_closed")

	for name, bad := range map[string]ArchiveFilter{
		"sort": {Sort: "rank; DROP TABLE x"}, "outcome": {Outcome: "won"}, "date": {ClosedTo: "last week"},
	} {
		_, err := bad.checked()
		refusal := new(RefusedError)
		require.ErrorAs(t, err, &refusal, name)
		assert.NotContains(t, refusal.Msg, "DROP")
	}
}

// TestDoingIsGone: the word is refused wherever a state is given, naming the
// states there are, and a value an older replica wrote reads as To Do.
func TestDoingIsGone(t *testing.T) {
	const want = "a state is one of backlog, todo, blocked, closed"
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead))
	for name, call := range map[string]func() error{
		"list": func() error { _, err := s.List(ctx, dana, ItemFilter{States: []string{"todo", "doing"}}); return err },
		"board": func() error {
			_, err := s.BoardOf(ctx, dana, "prj_1", ItemFilter{States: []string{"doing"}})
			return err
		},
		"archive": func() error {
			_, err := s.ArchiveOf(ctx, dana, "prj_1", ItemFilter{States: []string{"doing"}})
			return err
		},
		"values": func() error { return s.checkValues(ctx, &reader{}, itemAt{}, &values{state: "doing"}, values{}) },
	} {
		require.EqualError(t, call(), want, name)
	}

	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: "doing", number: 2}))
	list, err := s.List(ctx, dana, ItemFilter{})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, StateTodo, list[0].State)
	assert.Equal(t, "Doing", workversion.State("doing"), "past history keeps the word")
	assert.Equal(t, "To Do", workversion.State(StateTodo))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestArchiveOf(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleViewer))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateBacklog, due: "2026-01-01", number: 2, archived: true}))
	mock.ExpectQuery(qCounted).WillReturnRows(counted(120))
	page, err := s.ArchiveOf(ctx, dana, "prj_1", ItemFilter{Limit: 5000, Archive: ArchiveFilter{Offset: 50}})
	require.NoError(t, err)
	assert.Equal(t, 120, page.Total)
	assert.Equal(t, maxArchivePage, page.Limit)
	assert.Equal(t, 50, page.Offset)
	assert.False(t, page.CanArchive, "a Viewer reads it and restores nothing")
	require.Len(t, page.Items, 1)
	assert.False(t, page.Items[0].Late, "an archived item is not late")

	fakes(s).list = []project.Summary{summary("prj_1", "Acme website", project.RoleLead)}
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	mock.ExpectQuery(qCounted).WillReturnRows(counted(0))
	page, err = s.ArchiveOf(ctx, dana, "prj_1", ItemFilter{})
	require.NoError(t, err)
	assert.Equal(t, archivePage, page.Limit)
	assert.NotNil(t, page.Items, "no items is [], never null")
	assert.True(t, page.CanArchive)

	_, err = s.ArchiveOf(ctx, dana, "prj_other", ItemFilter{})
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = s.ArchiveOf(ctx, dana, "prj_1", ItemFilter{Archive: ArchiveFilter{Sort: "rank"}})
	require.Error(t, err)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	_, err = s.ArchiveOf(ctx, dana, "prj_1", ItemFilter{Epic: "WEB-99"})
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = s.ArchiveOf(ctx, dana, "", ItemFilter{})
	require.ErrorIs(t, err, errDB)
	fakes(s).err = errDB
	_, err = s.ArchiveOf(ctx, dana, "", ItemFilter{})
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestLed: a change only a Lead makes is refused item by item, and a reference
// the caller does not open answers as one that does not exist.
func TestLed(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead), summary("prj_m", "Mobile app", project.RoleMember))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e", KindEpic, "prj_1"}))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_m", KindItem, "prj_m"}))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_gone", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateClosed, number: 1}))
	got := w.Led(ctx, []string{"WEB-1", "WEB-2", "MOB-1", "WEB-9", "WEB-5"}, "", "archiving")
	require.NoError(t, got[0].Err)
	assert.Equal(t, "kp_a", got[0].Item.ID)
	assert.EqualError(t, got[1].Err, `"WEB-2" is an epic; archiving is for work items`)
	require.ErrorIs(t, got[2].Err, ErrNotAllowed)
	assert.EqualError(t, got[2].Err, "refused: archiving work items needs Lead on project Mobile app: not allowed")
	require.ErrorIs(t, got[3].Err, ErrNotFound)
	require.ErrorIs(t, got[4].Err, ErrNotFound)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	assert.Error(t, w.Led(ctx, []string{"WEB-9"}, "", "archiving")[0].Err)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	require.ErrorIs(t, w.Led(ctx, []string{"WEB-1"}, "", "archiving")[0].Err, errDB)

	require.NoError(t, w.LeadOf("prj_1", "archiving"))
	require.ErrorIs(t, w.LeadOf("prj_other", "archiving"), project.ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAnArchivedItemRefusesEveryChange: before it is restored, and also when it
// is archived between the read and the write.
func TestAnArchivedItemRefusesEveryChange(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateClosed, number: 4, archived: true}))
	_, err := s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{Title: new("B")})
	refusal := new(RefusedError)
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, "WEB-4 is archived: a Lead restores it before it can be changed", refusal.Msg)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateBacklog, number: 4}))
	mock.ExpectBegin()
	mock.ExpectQuery(qBump + `[\s\S]*archived_at IS NULL`).WillReturnRows(sqlmock.NewRows([]string{"v"}))
	mock.ExpectQuery(qStale).WillReturnRows(sqlmock.NewRows([]string{"by", "a", "to", "at", "archived"}).AddRow("lead@example.com", "work_archived", "", time.Now(), true))
	mock.ExpectRollback()
	_, err = s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{Title: new("B")})
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Msg, "is archived: a Lead restores it")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestABlockerInTheArchiveIsMarked(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateBlocked, blockedBy: "kp_b", number: 1}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_b", project: "prj_1", title: "B", state: StateClosed, number: 2, archived: true}))
	list, err := s.List(ctx, dana, ItemFilter{})
	require.NoError(t, err)
	require.NotNil(t, list[0].BlockedBy)
	assert.Equal(t, "WEB-2", list[0].BlockedBy.Reference)
	assert.True(t, list[0].BlockedBy.Archived)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_b", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_b", project: "prj_1", title: "B", state: StateClosed, number: 2, archived: true}))
	r, err := s.readable(ctx, dana)
	require.NoError(t, err)
	_, err = s.beside(ctx, r, &Item{ID: "kp_a", Project: "prj_1"}, "WEB-2", true)
	require.EqualError(t, err, "WEB-2 is archived; place it beside an item on the board")
	require.NoError(t, mock.ExpectationsWereMet())
}
