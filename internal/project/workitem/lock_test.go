package workitem

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// A status or a count read before a change's transaction can be stale by the
// time it commits. Each decision is made again under the epic's row lock
// (#3259): an item added to an epic another change just archived is refused,
// and so is closing an epic an item was just added to. Neither writes.
func TestEpicDecisionsHoldUnderItsLock(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	var r *RefusedError

	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectBegin()
	lockedEpic(mock, ongoingEpic.id, "ato_epic_archived")
	mock.ExpectRollback()
	_, err := s.CreateItem(ctx, dana, ItemInput{Project: "prj_1", Title: "Late arrival"})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "the epic is archived")

	dated := epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, number: 3}
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
	mock.ExpectBegin()
	mock.ExpectQuery(qBump).WillReturnRows(bumped())
	mock.ExpectExec(qLockEpic).WithArgs(arr("kp_s")).WillReturnResult(ok())
	mock.ExpectQuery(qEpicOpen).WithArgs("kp_s").WillReturnRows(counted(1))
	mock.ExpectRollback()
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Status: new(EpicClosed)})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "Survey has 1 open work item; close it or move it")
	require.NoError(t, mock.ExpectationsWereMet(), "nothing was written")

	for _, step := range []string{"lock", "count"} {
		mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
		mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
		mock.ExpectBegin()
		mock.ExpectQuery(qBump).WillReturnRows(bumped())
		if step == "lock" {
			mock.ExpectExec(qLockEpic).WillReturnError(errDB)
		} else {
			mock.ExpectExec(qLockEpic).WillReturnResult(ok())
			mock.ExpectQuery(qEpicOpen).WillReturnError(errDB)
		}
		mock.ExpectRollback()
		_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Status: new(EpicClosed)})
		require.ErrorIs(t, err, errDB, step)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

// A change that names only the title writes only the title, so text another
// change saved in between is kept (#3259); the text is nil to retext.
func TestGivenNamesOnlyTheFieldsAChangeNames(t *testing.T) {
	assert.Nil(t, given(nil, "old text"))
	got := given(new("New title"), "New title")
	require.NotNil(t, got)
	assert.Equal(t, "New title", *got)
}

func TestUpdateItemWhenProjectsCannotBeRead(t *testing.T) {
	s, _ := mocked(t)
	fakes(s).err = errDB
	_, err := s.UpdateItem(ctx, dana, "WEB-1", "", ItemChange{Title: new("New title")})
	require.ErrorIs(t, err, errDB)

	s.NewID = nil
	assert.NotEqual(t, s.newID(), s.newID(), "an id of its own each time")
}
