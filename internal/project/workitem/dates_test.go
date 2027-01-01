package workitem

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// TestDatesAreCheckedTogether (#3591): each date is optional, a start is on or
// before the due date, and a refusal names both.
func TestDatesAreCheckedTogether(t *testing.T) {
	for _, tc := range []struct {
		in, want dates
		refusal  string
	}{
		{in: dates{}},
		{in: dates{start: " 2027-01-04 "}, want: dates{start: "2027-01-04"}},
		{in: dates{due: "2027-01-15T23:30:00-05:00"}, want: dates{due: "2027-01-16"}},
		{in: dates{start: "2027-01-15", due: "2027-01-15"}, want: dates{start: "2027-01-15", due: "2027-01-15"}},
		{in: dates{start: "2027-01-16", due: "2027-01-15"}, refusal: "The start date, 2027-01-16, is after the due date, 2027-01-15."},
		{in: dates{start: "soon"}, refusal: "a start date is written as YYYY-MM-DD"},
		{in: dates{due: "2027-02-30"}, refusal: "a due date is written as YYYY-MM-DD"},
	} {
		d := tc.in
		err := d.check()
		if tc.refusal != "" {
			var r *RefusedError
			require.ErrorAs(t, err, &r, "%+v", tc.in)
			assert.Equal(t, tc.refusal, r.Msg)
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, tc.want, d)
	}
}

// TestAChangeOfDatesIsOneEntry (#3591): both dates changed are one entry of the
// history with the two before and after, and one alone is an entry of its own.
func TestAChangeOfDatesIsOneEntry(t *testing.T) {
	base := projectevent.Event{Project: "prj_1", SubjectKind: projectevent.SubjectWorkItem, SubjectID: "kp_1"}
	for _, tc := range []struct {
		was, now         dates
		action, from, to string
	}{
		{was: dates{}, now: dates{start: "2027-01-04"}, action: "work_start", to: "2027-01-04"},
		{was: dates{start: "2027-01-04", due: "2027-01-15"}, now: dates{start: "2027-01-04"}, action: "work_due", from: "2027-01-15"},
		{was: dates{}, now: dates{start: "2027-01-04", due: "2027-01-15"}, action: "work_dates", to: "2027-01-04/2027-01-15"},
		{was: dates{due: "2027-01-10"}, now: dates{start: "2027-01-04", due: "2027-01-15"}, action: "work_dates", from: "/2027-01-10", to: "2027-01-04/2027-01-15"},
		{was: dates{start: "2027-01-04", due: "2027-01-15"}, now: dates{}, action: "work_dates", from: "2027-01-04/2027-01-15"},
		{was: dates{start: "2027-01-04", due: "2027-01-15"}, now: dates{start: "2027-01-04", due: "2027-01-15"}},
	} {
		events := values{state: StateTodo, dates: tc.now}.events(base, values{state: StateTodo, dates: tc.was})
		if tc.action == "" {
			assert.Empty(t, events)
			continue
		}
		require.Len(t, events, 1)
		assert.Equal(t, []string{tc.action, tc.from, tc.to}, []string{events[0].Action, events[0].From, events[0].To})
	}
	ofEpic := epicValues{status: EpicOpen, start: "2027-01-04", due: "2027-01-15"}.events(base, epicValues{status: EpicOpen})
	require.Len(t, ofEpic, 1)
	assert.Equal(t, projectevent.EpicDates, ofEpic[0].Action)
}

// TestAStartDateIsHeldToTheDueDateUnderTheLock: a start is checked against the due
// date the item has once its row is locked, not the one it had when it was read,
// also when it is all the change sends, and a refusal writes nothing. An ongoing
// epic has a start and no due date.
func TestAStartDateIsHeldToTheDueDateUnderTheLock(t *testing.T) {
	ctx := context.Background()
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, due: "2027-02-15", number: 2}))
	mock.ExpectBegin()
	mock.ExpectExec(qLockEpic).WithArgs(arr("kp_a")).WillReturnResult(ok())
	mock.ExpectQuery(`FROM item_attribute_values WHERE item_kind`).WithArgs("kp_a", worksql.Start, worksql.Due).WillReturnRows(sqlmock.NewRows([]string{"start", "due"}).AddRow("", "2027-01-15"))
	mock.ExpectQuery(qBump).WillReturnRows(bumped())
	mock.ExpectRollback()
	_, err := s.UpdateItem(ctx, dana, "kp_a", "", ItemChange{Start: new("2027-01-16")})
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	assert.Equal(t, "The start date, 2027-01-16, is after the due date, 2027-01-15.", r.Msg)
	require.NoError(t, mock.ExpectationsWereMet())

	v := epicValues{status: EpicActive, start: "2027-01-04"}
	require.NoError(t, s.checkPerpetual(ctx, nil, &Epic{Title: OngoingTitle, Perpetual: true, Status: EpicActive}, &v))
}
