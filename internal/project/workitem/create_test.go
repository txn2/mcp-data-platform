package workitem

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// batching is a mocked service whose new pages are kp_1, kp_2, ...
func batching(t *testing.T, list ...project.Summary) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	s, mock := mocked(t, list...)
	n := 0
	s.NewID = func() string { n++; return fmt.Sprintf("kp_%d", n) }
	return s, mock
}

// written expects one transaction adding ids to the ongoing epic from number
// first, and the reading of them.
func written(mock sqlmock.Sqlmock, first int, ids ...string) {
	mock.ExpectBegin()
	lockedEpic(mock, ongoingEpic.id, "ato_epic_active")
	mock.ExpectQuery(qNext).WithArgs("prj_1", len(ids)).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(first))
	mock.ExpectExec("INSERT INTO portal_knowledge_pages").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO project_work").WithArgs(arr(ids...), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), KindItem, false, dana.Email).WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO item_attribute_groups").WillReturnResult(ok())
	mock.ExpectExec(qValue).WillReturnResult(ok())
	mock.ExpectExec(qEvent).WillReturnResult(ok())
	mock.ExpectCommit()
	rows := make([]row, len(ids))
	for i, id := range ids {
		// The board's order, which is not the order they were asked for in.
		rows[len(ids)-1-i] = row{id: id, project: "prj_1", title: id, number: first + i}
	}
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(rows...))
}

// TestCreateItemsWritesThemTogether: the items that may be added are written
// in one transaction, each answered in its own place, and one refused leaves
// the others.
func TestCreateItemsWritesThemTogether(t *testing.T) {
	s, mock := batching(t, summary("prj_1", "Acme website", project.RoleMember))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	written(mock, 7, "kp_1", "kp_2")
	out := w.CreateItems(ctx, []ItemInput{{Project: "prj_1", Title: "A"}, {Project: "prj_1"}, {Project: "prj_hidden", Title: "x"}, {Project: "prj_1", Title: "B"}})
	require.Len(t, out, 4)
	require.NoError(t, out[0].Err)
	assert.Equal(t, "WEB-7", out[0].Item.Reference)
	var r *RefusedError
	require.ErrorAs(t, out[1].Err, &r)
	require.ErrorIs(t, out[2].Err, project.ErrNotFound)
	require.NoError(t, out[3].Err)
	assert.Equal(t, "WEB-8", out[3].Item.Reference)
	assert.Empty(t, w.CreateItems(ctx, nil))
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAnItemMayWaitOnAnEarlierOneOfItsBatch: what comes before an item that
// names a blocker is written first, so it has a number to be named by.
func TestAnItemMayWaitOnAnEarlierOneOfItsBatch(t *testing.T) {
	s, mock := batching(t, summary("prj_1", "Acme website", project.RoleMember))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	written(mock, 7, "kp_1")
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_1", KindItem, "prj_1"}))
	written(mock, 8, "kp_2")
	out := w.CreateItems(ctx, []ItemInput{{Project: "prj_1", Title: "A"}, {Project: "prj_1", Title: "B", State: StateBlocked, BlockedBy: "WEB-7"}})
	require.NoError(t, out[0].Err)
	require.NoError(t, out[1].Err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestARefusedBatchIsWrittenOneByOne: when writing them together is refused,
// each is written alone and only the ones refused alone are.
func TestARefusedBatchIsWrittenOneByOne(t *testing.T) {
	s, mock := batching(t, summary("prj_1", "Acme website", project.RoleMember))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectBegin()
	mock.ExpectExec(qLockEpic).WillReturnError(errDB)
	mock.ExpectRollback()
	written(mock, 7, "kp_1")
	mock.ExpectBegin()
	lockedEpic(mock, ongoingEpic.id, "ato_epic_archived")
	mock.ExpectRollback()
	out := w.CreateItems(ctx, []ItemInput{{Project: "prj_1", Title: "A"}, {Project: "prj_1", Title: "B"}})
	require.NoError(t, out[0].Err)
	var r *RefusedError
	require.ErrorAs(t, out[1].Err, &r)
	assert.Contains(t, r.Msg, "archived")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAnItemThatCannotBeReadBackSaysSo: written, then gone or unreadable.
func TestAnItemThatCannotBeReadBackSaysSo(t *testing.T) {
	s, mock := batching(t, summary("prj_1", "Acme website", project.RoleMember))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectBegin()
	for _, step := range createSteps[1:] {
		expectStep(mock, step, nil)
	}
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	out := w.CreateItems(ctx, []ItemInput{{Project: "prj_1", Title: "A"}})
	require.ErrorIs(t, out[0].Err, ErrNotFound)

	mock.ExpectBegin()
	for _, step := range createSteps[1:] {
		expectStep(mock, step, nil)
	}
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	out = w.CreateItems(ctx, []ItemInput{{Project: "prj_1", Title: "A"}})
	require.ErrorIs(t, out[0].Err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestATeamIsJudgedOncePerPerson: one answer per project and person in a call.
func TestATeamIsJudgedOncePerPerson(t *testing.T) {
	s, _ := batching(t, summary("prj_1", "Acme website", project.RoleMember))
	r, err := s.readable(ctx, dana)
	require.NoError(t, err)
	for range 3 {
		require.NoError(t, s.canHold(ctx, r, "prj_1", "sam@example.com"))
		require.Error(t, s.canHold(ctx, r, "prj_1", "eve@example.com"))
	}
	assert.Equal(t, map[[2]string]bool{{"prj_1", "sam@example.com"}: true, {"prj_1", "eve@example.com"}: false}, r.team)
}

// TestWorkIsNotAssignedUntold (#3756): who is assigned is told in the transaction
// of the change, last in it. When they cannot be told, nothing is changed.
func TestWorkIsNotAssignedUntold(t *testing.T) {
	s, mock := batching(t, summary("prj_1", "Acme website", project.RoleMember))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	broken := errors.New("the queue cannot be written")
	mine := []ItemInput{{Project: "prj_1", Title: "A", Assignee: dana.Email}}

	var seen []projectevent.Event
	s.Assigned = func(_ context.Context, by string, people []string) (Told, error) {
		assert.Equal(t, dana.Email, by)
		assert.Equal(t, []string{dana.Email}, people)
		return func(_ context.Context, _ *sql.Tx, events []projectevent.Event) error { seen = events; return broken }, nil
	}
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectBegin()
	lockedEpic(mock, ongoingEpic.id, "ato_epic_active")
	mock.ExpectQuery(qNext).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(7))
	for _, statement := range []string{"INSERT INTO portal_knowledge_pages", "INSERT INTO portal_knowledge_page_versions", "INSERT INTO project_work", "INSERT INTO item_attribute_groups", qValue, qEvent} {
		mock.ExpectExec(statement).WillReturnResult(ok())
	}
	mock.ExpectRollback()
	require.ErrorIs(t, w.CreateItems(ctx, mine)[0].Err, broken)
	assert.True(t, slices.ContainsFunc(seen, func(e projectevent.Event) bool { return e.Action == projectevent.WorkAssigned && e.To == dana.Email }))

	// What cannot be prepared begins no change.
	s.Assigned = func(context.Context, string, []string) (Told, error) { return nil, broken }
	require.ErrorIs(t, w.CreateItems(ctx, mine)[0].Err, broken)

	// Work for nobody asks nothing of it.
	written(mock, 8, "kp_3")
	require.NoError(t, w.CreateItems(ctx, []ItemInput{{Project: "prj_1", Title: "B"}})[0].Err)
	require.NoError(t, mock.ExpectationsWereMet())
}
