package workitem

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workpage"
)

const qNear = `SELECT (MAX|MIN)\(w\.rank\)`

// TestAnItemTakesItsPlaceInItsColumn (#3259): a change places an item at a
// rank, between the item it goes before or after and that item's neighbor,
// or at the end of the column it moves to; nothing else moves it.
func TestAnItemTakesItsPlaceInItsColumn(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	r, err := s.readable(ctx, dana)
	require.NoError(t, err)
	cur := &Item{ID: "kp_a", Project: "prj_1", State: StateTodo}
	at := 2.5

	got, err := s.rankFor(ctx, r, cur, StateTodo, ItemChange{Rank: &at})
	require.NoError(t, err)
	assert.InDelta(t, 2.5, *got, 0)

	got, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{})
	require.NoError(t, err)
	assert.Nil(t, got, "a change that names no place keeps the item where it is")

	var refusal *RefusedError
	_, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{Before: "WEB-2", After: "WEB-3"})
	require.ErrorAs(t, err, &refusal)

	for _, tc := range []struct {
		name   string
		change ItemChange
		near   *float64
		want   float64
	}{
		{"before, with a neighbor", ItemChange{Before: "WEB-2"}, new(float64(1)), 1.5},
		{"before, first in its column", ItemChange{Before: "WEB-2"}, nil, 1},
		{"after, with a neighbor", ItemChange{After: "WEB-2"}, new(float64(4)), 3},
		{"after, last in its column", ItemChange{After: "WEB-2"}, nil, 3},
	} {
		mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_b", KindItem, "prj_1"}))
		mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_b", project: "prj_1", title: "B", state: StateBlocked, number: 2}))
		near := sqlmock.NewRows([]string{"r"}).AddRow(nil)
		if tc.near != nil {
			near = sqlmock.NewRows([]string{"r"}).AddRow(*tc.near)
		}
		mock.ExpectQuery(qNear).WithArgs("prj_1", "kp_a", "ato_work_blocked", 2.0).WillReturnRows(near)
		got, err := s.rankFor(ctx, r, cur, StateTodo, tc.change)
		require.NoError(t, err, tc.name)
		assert.InDelta(t, tc.want, *got, 0, tc.name)
	}

	mock.ExpectQuery(qEnd).WithArgs("prj_1").WillReturnRows(sqlmock.NewRows([]string{"r"}).AddRow(12.0))
	got, err = s.rankFor(ctx, r, cur, StateBlocked, ItemChange{})
	require.NoError(t, err)
	assert.InDelta(t, 12.0, *got, 0, "a new column puts it at the end")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	_, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{After: "WEB-1"})
	require.ErrorAs(t, err, &refusal, "an item is not placed beside itself")
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e", KindEpic, "prj_1"}))
	_, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{After: "WEB-1"})
	require.ErrorAs(t, err, &refusal, "nor beside an epic")

	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{After: "WEB-9"})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_b", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{After: "WEB-2"})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_b", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_b", project: "prj_1", title: "B", state: StateBlocked, number: 2}))
	mock.ExpectQuery(qNear).WillReturnError(errDB)
	_, err = s.rankFor(ctx, r, cur, StateTodo, ItemChange{After: "WEB-2"})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEnd).WillReturnError(errDB)
	_, err = s.rankFor(ctx, r, cur, StateBlocked, ItemChange{})
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAFailedPlaceFailsTheWhole: the epic move and the rank each fail the
// change they are part of.
func TestAFailedPlaceFailsTheWhole(t *testing.T) {
	s, mock := mocked(t)
	cur := &Item{ID: "kp_a", Epic: "kp_e"}
	for _, tc := range []struct {
		save itemSave
		fail string
	}{
		{itemSave{epic: "kp_e2"}, "UPDATE project_work SET epic_id"},
		{itemSave{rank: new(float64(2))}, "UPDATE project_work SET rank"},
	} {
		mock.ExpectBegin()
		if tc.save.epic != "" {
			lockedEpic(mock, tc.save.epic, "ato_epic_open")
		}
		mock.ExpectExec(tc.fail).WillReturnError(errDB)
		mock.ExpectRollback()
		tx, err := s.DB.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.ErrorIs(t, tc.save.place(ctx, tx, cur), errDB, tc.fail)
		require.NoError(t, tx.Rollback())
	}
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, "changed", (&ConflictError{Msg: "changed"}).Error())
}

// TestAStaleChangeSaysWhoChangedItAndHow (#3259): every change raises the
// version, and one made against an older version is refused saying who
// changed it since and what they did.
func TestAStaleChangeSaysWhoChangedItAndHow(t *testing.T) {
	for _, tc := range []struct{ action, to, want string }{
		{projectevent.WorkState, "doing", "moved it to Doing"},
		{projectevent.EpicStatus, "closed", "marked it Closed"},
		{projectevent.WorkAssigned, "sam@example.com", "assigned it to sam@example.com"},
		{projectevent.WorkAssigned, "", "unassigned it"},
		{projectevent.EpicOwner, "sam@example.com", "made the owner sam@example.com"},
		{projectevent.EpicOwner, "", "removed its owner"},
		{projectevent.WorkDue, "2027-01-02", "set its due date to 2027-01-02"},
		{projectevent.EpicDue, "", "cleared its due date"},
		{projectevent.WorkMoved, "kp_e", "moved it to another epic"},
		{changedRank, "", "moved it in its column"},
		{changedText, "", "edited it"},
		{"", "", "changed it"},
	} {
		assert.Equal(t, tc.want, changedWords(tc.action, tc.to), tc.action)
	}
	assert.Equal(t, "none", stateWords(""))

	_, ok := lastOf("dana@example.com", nil, false, false)
	assert.False(t, ok, "a change that changes nothing records nothing")
	last, ok := lastOf("dana@example.com", nil, true, true)
	assert.True(t, ok)
	assert.Equal(t, changedRank, last.action)
	last, _ = lastOf("dana@example.com", nil, false, true)
	assert.Equal(t, changedText, last.action)
	last, _ = lastOf("dana@example.com", []projectevent.Event{{Action: projectevent.WorkState, To: "doing"}}, true, true)
	assert.Equal(t, lastChange{by: "dana@example.com", action: projectevent.WorkState, to: "doing"}, last)

	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	stale := func(rows *sqlmock.Rows, err error) error {
		mock.ExpectBegin()
		mock.ExpectQuery(qBump).WillReturnRows(sqlmock.NewRows([]string{"v"}))
		q := mock.ExpectQuery(qStale)
		if err != nil {
			q.WillReturnError(err)
		} else {
			q.WillReturnRows(rows)
		}
		mock.ExpectRollback()
		tx, txErr := s.DB.BeginTx(ctx, nil)
		require.NoError(t, txErr)
		defer func() { _ = tx.Rollback() }()
		return bump(ctx, tx, "kp_a", 4, lastChange{by: "dana@example.com", action: changedText})
	}
	var conflict *ConflictError
	require.ErrorAs(t, stale(sqlmock.NewRows([]string{"b", "a", "t", "archived"}).AddRow("", changedRank, "", false), nil), &conflict)
	assert.Equal(t, "It changed since you opened the board: someone moved it in its column.", conflict.Msg)
	require.ErrorIs(t, stale(sqlmock.NewRows([]string{"b", "a", "t", "archived"}), nil), ErrNotFound, "an item deleted since is not found")
	require.ErrorIs(t, stale(nil, errDB), errDB)

	mock.ExpectBegin()
	mock.ExpectQuery(qBump).WillReturnError(errDB)
	mock.ExpectRollback()
	tx, err := s.DB.BeginTx(ctx, nil)
	require.NoError(t, err)
	require.ErrorIs(t, bump(ctx, tx, "kp_a", 0, lastChange{}), errDB)
	require.NoError(t, tx.Rollback())

	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE portal_knowledge_pages SET title").WillReturnRows(sqlmock.NewRows([]string{"v", "title", "body"}))
	mock.ExpectRollback()
	tx, err = s.DB.BeginTx(ctx, nil)
	require.NoError(t, err)
	require.ErrorIs(t, retext(ctx, tx, workpage.Edit{Page: "kp_a", By: "dana@example.com"}, new("t"), new("b")), ErrNotFound)
	require.NoError(t, tx.Rollback())
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAnOngoingEpicCanBeAdded (#3259): a new epic can be ongoing, active
// with no due date; one given a due date is refused.
func TestAnOngoingEpicCanBeAdded(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	var refusal *RefusedError
	_, err := s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "Support", Ongoing: true, Due: "2027-01-01"})
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Msg, "no due date")

	mock.ExpectBegin()
	mock.ExpectQuery(qNext).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(4))
	mock.ExpectExec("INSERT INTO portal_knowledge_pages").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO project_work").WithArgs(arr("kp_new"), arr("prj_1"), "{4}", arr(""), KindEpic, true, "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO item_attribute_groups").WillReturnResult(ok())
	mock.ExpectExec(qValue).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), attrEpicStatus, "ato_epic_active", "ato_epic_active", "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec(qValue).WillReturnResult(ok())
	mock.ExpectExec(qClear).WillReturnResult(ok())
	mock.ExpectExec(qEvent).WithArgs(arr("prj_1", "prj_1"), arr("epic_created", "epic_owner"), sqlmock.AnyArg(), false, arr("epic", "epic"), sqlmock.AnyArg(),
		arr("", ""), arr("active", "dana@example.com"), "{f,f}").WillReturnResult(ok())
	mock.ExpectCommit()
	support := epicRow{id: "kp_sup", project: "prj_1", title: "Support", status: EpicActive, number: 4, perpetual: true}
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(support))
	e, err := s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "Support", Ongoing: true})
	require.NoError(t, err)
	assert.True(t, e.Perpetual)
	assert.Equal(t, EpicActive, e.Status)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestMyWorkIsInDueOrder(t *testing.T) {
	assert.Equal(t, 0, byDue(Item{Due: "2027-01-01"}, Item{Due: "2027-01-01"}))
	assert.Equal(t, 1, byDue(Item{}, Item{Due: "2027-01-01"}), "the undated last")
	assert.Equal(t, -1, byDue(Item{Due: "2027-01-01"}, Item{}))
	assert.Equal(t, -1, byDue(Item{Due: "2027-01-01"}, Item{Due: "2027-02-01"}))

	s, _ := mocked(t)
	r, err := s.readable(ctx, dana)
	require.NoError(t, err)
	n, err := s.countItems(ctx, r, ItemFilter{})
	require.NoError(t, err)
	assert.Zero(t, n, "a reader on no project counts nothing")
}
