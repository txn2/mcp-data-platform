package workitem

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

const (
	qLockItems = `SELECT 1 FROM project_work WHERE epic_id`
	qMoveOpen  = `UPDATE project_work w`
	qOngoing   = `SELECT EXISTS .* w.perpetual`
)

var survey = epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, number: 3, open: 2}

// read expects one epic named by its reference.
func read(mock sqlmock.Sqlmock, e epicRow) {
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{e.id, KindEpic, e.project}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(e))
}

// moved expects the open work of Survey moved to the ongoing epic.
func moved(mock sqlmock.Sqlmock, ids ...string) {
	mock.ExpectExec(qLockEpic).WithArgs(arr("kp_s", "kp_epic")).WillReturnResult(ok())
	mock.ExpectExec(qLockItems).WithArgs("kp_s").WillReturnResult(ok())
	rows := sqlmock.NewRows([]string{"id"})
	for _, id := range ids {
		rows.AddRow(id)
	}
	mock.ExpectQuery(qMoveOpen).WithArgs("kp_s", "kp_epic", "dana@example.com").WillReturnRows(rows)
}

func TestAnEpicClosesAndItsOpenWorkMoves(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	closing := EpicChange{Status: new(EpicClosed), MoveOpenTo: "WEB-1", Open: 2}
	read(mock, survey)
	read(mock, ongoingEpic)
	mock.ExpectBegin()
	moved(mock, "kp_a", "kp_b")
	lockedEpic(mock, "kp_epic", "ato_epic_active")
	mock.ExpectQuery(qBump).WillReturnRows(bumped())
	mock.ExpectExec(qLockEpic).WithArgs(arr("kp_s")).WillReturnResult(ok())
	mock.ExpectQuery(qEpicOpen).WithArgs("kp_s").WillReturnRows(counted(0))
	mock.ExpectExec(qValue).WillReturnResult(ok())
	mock.ExpectExec(qEvent).WithArgs(arr("prj_1", "prj_1", "prj_1"), arr("epic_status", "work_moved", "work_moved"), sqlmock.AnyArg(), false,
		arr("epic", "work_item", "work_item"), arr("kp_s", "kp_a", "kp_b"), arr("open", "kp_s", "kp_s"), arr("closed", "kp_epic", "kp_epic"), "{f,f,f}", sqlmock.AnyArg(), sqlmock.AnyArg(), arr("state", "moved", "moved"), "", "").WillReturnResult(ok())
	mock.ExpectCommit()
	closed := survey
	closed.status, closed.open = EpicClosed, 0
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(closed))
	e, err := s.UpdateEpic(ctx, dana, "WEB-3", "", closing)
	require.NoError(t, err)
	assert.Equal(t, EpicClosed, e.Status)
	assert.Equal(t, []string{"kp_a", "kp_b"}, e.Moved)
	require.NoError(t, mock.ExpectationsWereMet())

	// A work item was added since the person saw how many there are.
	read(mock, survey)
	read(mock, ongoingEpic)
	mock.ExpectBegin()
	moved(mock, "kp_a", "kp_b", "kp_c")
	mock.ExpectRollback()
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", closing)
	var changed *ConflictError
	require.ErrorAs(t, err, &changed)
	assert.Equal(t, "Survey now has 3 open work items, not 2. Nothing was changed.", changed.Msg)

	// The epic they move to was closed meanwhile.
	read(mock, survey)
	read(mock, ongoingEpic)
	mock.ExpectBegin()
	moved(mock, "kp_a", "kp_b")
	lockedEpic(mock, "kp_epic", "ato_epic_archived")
	mock.ExpectRollback()
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", closing)
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "the epic is archived")

	read(mock, survey)
	read(mock, ongoingEpic)
	mock.ExpectBegin()
	mock.ExpectExec(qLockEpic).WillReturnError(errDB)
	mock.ExpectRollback()
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", closing)
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestWhereOpenWorkCannotMove(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	var r *RefusedError
	read(mock, survey)
	_, err := s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Owner: new("sam@example.com"), MoveOpenTo: "WEB-1"})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "being closed or archived")
	read(mock, survey)
	read(mock, survey)
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Status: new(EpicClosed), MoveOpenTo: "WEB-3"})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "another epic than the one that is closed")
	read(mock, survey)
	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Status: new(EpicClosed), MoveOpenTo: "WEB-1"})
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

// Two people each archive one of two ongoing epics: the second is refused under
// the lock, though the other was still there when they looked.
func TestTheLastOngoingEpicStaysThoughAnotherWasThere(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	second := epicRow{id: "kp_more", project: "prj_1", title: "Support", status: EpicActive, number: 5, perpetual: true}
	read(mock, ongoingEpic)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic, second))
	mock.ExpectBegin()
	mock.ExpectQuery(qBump).WillReturnRows(bumped())
	mock.ExpectExec("SELECT 1 FROM projects").WillReturnResult(ok())
	mock.ExpectQuery(qOngoing).WillReturnRows(sqlmock.NewRows([]string{"is"}).AddRow(false))
	mock.ExpectRollback()
	_, err := s.UpdateEpic(ctx, dana, "WEB-1", "", EpicChange{Status: new(EpicArchived)})
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "keeps one active ongoing epic")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAnItemDoesNotMoveToAnEpicClosedMeanwhile(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, number: 4}))
	read(mock, survey)
	mock.ExpectBegin()
	lockedEpic(mock, "kp_s", "ato_epic_closed")
	mock.ExpectRollback()
	_, err := s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{Epic: new("WEB-3")})
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "the epic is closed")
	require.NoError(t, mock.ExpectationsWereMet(), "the item was not changed")
}

func TestWhatAListReadsThroughAWriter(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead), summary("prj_2", "Beta", project.RoleMember), summary("prj_3", "Gamma", project.RoleViewer))
	w, err := s.Writing(ctx, dana)
	require.NoError(t, err)
	assert.Len(t, w.Projects(), 3)
	for id, want := range map[string][2]bool{"prj_1": {true, true}, "prj_2": {true, false}, "prj_3": {false, false}, "not theirs": {false, false}} {
		write, archive := w.May(id)
		assert.Equal(t, want, [2]bool{write, archive}, id)
	}

	none, err := w.Page(ctx, nil)
	require.NoError(t, err)
	assert.NotNil(t, none, "an empty page reads nothing")
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(
		row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, number: 1, assignee: "sam@example.com"},
		row{id: "kp_b", project: "prj_1", title: "B", state: StateTodo, number: 2, assignee: "left@example.com"},
	))
	page, err := w.Page(ctx, []string{"kp_b", "kp_gone", "kp_a"})
	require.NoError(t, err)
	require.Len(t, page, 2)
	assert.Equal(t, []string{"kp_b", "kp_a"}, []string{page[0].ID, page[1].ID}, "in the order asked, without one that is not there")
	assert.Equal(t, []bool{true, false}, []bool{page[0].AssigneeOffTeam, page[1].AssigneeOffTeam})
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = w.Page(ctx, []string{"kp_a"})
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}
