package workitem

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

var ctx = context.Background()

func TestNoProjectsReadsNothing(t *testing.T) {
	s, mock := mocked(t)
	items, err := s.List(ctx, dana, ItemFilter{})
	require.NoError(t, err)
	assert.Empty(t, items)
	epics, err := s.Epics(ctx, dana, "", false)
	require.NoError(t, err)
	assert.Empty(t, epics)
	_, _, err = s.Get(ctx, dana, "WEB-1", "")
	require.ErrorIs(t, err, ErrNotFound)
	c, err := s.CountOf(ctx, dana)
	require.NoError(t, err)
	assert.Equal(t, Count{}, *c)
	require.NoError(t, mock.ExpectationsWereMet(), "no statement runs for a reader who opens no project")
}

func TestHiddenAndMissingAnswerAlike(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	_, _, missing := s.Get(ctx, dana, "WEB-9", "")
	_, _, hidden := s.Get(ctx, dana, "WEB-9", "prj_hidden")
	require.ErrorIs(t, missing, ErrNotFound)
	require.ErrorIs(t, hidden, ErrNotFound)
	assert.Equal(t, missing.Error(), hidden.Error())
	_, _, err := s.Get(ctx, dana, " ", "")
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetAndAmbiguous(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleViewer), summary("prj_2", "Beta", project.RoleViewer))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}, [3]string{"kp_b", KindItem, "prj_2"}))
	_, _, err := s.Get(ctx, dana, "WEB-1", "")
	var amb *AmbiguousError
	require.ErrorAs(t, err, &amb)
	assert.Len(t, amb.Matches, 2)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qHistory).WithArgs("prj_1", "kp_a", false).WillReturnRows(history([3]string{"work_assigned", "", "sam@example.com"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "Fix the form", state: StateBlocked, reason: "Waiting", blockedBy: "kp_b", number: 4, due: "2026-12-01", assignee: "gone@example.com"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_b", project: "prj_1", title: "The API", state: StateTodo, number: 3}))
	mock.ExpectQuery(qItems).WithArgs(arr("prj_1", "prj_2"), "kp_a").WillReturnRows(itemRows(row{id: "kp_c", project: "prj_1", title: "The page", state: StateBlocked, number: 5, assignee: "sam@example.com"}))
	e, it, err := s.Get(ctx, dana, "WEB-4", "prj_1")
	require.NoError(t, err)
	assert.Nil(t, e)
	assert.Equal(t, []Ref{{ID: "kp_c", Reference: "WEB-5", Title: "The page", State: StateBlocked, Assignee: "sam@example.com"}}, it.Waiting)
	assert.Equal(t, "WEB-4", it.Reference)
	assert.Equal(t, "WEB-1", it.EpicRef)
	assert.True(t, it.Late)
	require.NotNil(t, it.BlockedBy)
	assert.Equal(t, "WEB-3", it.BlockedBy.Reference)
	require.Len(t, it.History, 1)
	assert.Equal(t, Change{Action: "work_assigned", Actor: "dana@example.com", Agent: true, To: "sam@example.com", At: now}, it.History[0])
	assert.True(t, it.AssigneeOffTeam, "an assignee who left the team is marked")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e", KindEpic, "prj_1"}))
	mock.ExpectQuery(qHistory).WillReturnRows(history())
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_e", project: "prj_1", title: "Survey", status: EpicOpen, due: "2026-12-20", number: 2, open: 1}))
	mock.ExpectQuery(qRisk).WillReturnRows(sqlmock.NewRows([]string{"epic", "id", "key", "n", "title", "due"}).AddRow("kp_e", "kp_x", "WEB", 9, "Late one", "2027-01-05"))
	e, it, err = s.Get(ctx, dana, "kp_e", "")
	require.NoError(t, err)
	assert.Nil(t, it)
	assert.True(t, e.Late)
	require.Len(t, e.AtRisk, 1)
	assert.Equal(t, "WEB-9", e.AtRisk[0].Reference)

	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, _, err = s.Get(ctx, dana, "WEB-4", "")
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestBlockerTheReaderCannotOpenIsLeftOut(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateBlocked, blockedBy: "kp_gone", reason: "r", number: 4}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	items, err := s.List(ctx, dana, ItemFilter{Assignee: "me", States: []string{StateBlocked}, Late: true, DueBy: "2027-01-01", Query: "A", Projects: []string{"prj_1"}, Limit: 5})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Nil(t, items[0].BlockedBy)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestBoard(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleViewer))
	_, err := s.BoardOf(ctx, dana, "prj_2", ItemFilter{})
	require.ErrorIs(t, err, project.ErrNotFound)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_epic", KindEpic, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, number: 2}))
	mock.ExpectQuery(qCounted).WillReturnRows(counted(4))
	mock.ExpectQuery(qCounted).WillReturnRows(counted(3))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	b, err := s.BoardOf(ctx, dana, "prj_1", ItemFilter{Epic: "WEB-1", Assignee: "none"})
	require.NoError(t, err)
	assert.False(t, b.CanWrite, "a Viewer reads the board")
	assert.Equal(t, PollSeconds, b.PollSeconds)
	assert.Len(t, b.Items, 1)
	assert.Equal(t, EpicActive, b.Epics[0].Status)
	assert.Equal(t, 3, b.Hidden, "the filters leave three of the board's four out")
	assert.Equal(t, 2, b.ClosedHidden, "two older closed items fit the filters")

	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateClosed, outcome: OutcomeDone, number: 2}))
	mock.ExpectQuery(qCounted).WillReturnRows(counted(1))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	b, err = s.BoardOf(ctx, dana, "prj_1", ItemFilter{AllClosed: true})
	require.NoError(t, err)
	assert.Equal(t, [2]int{0, 0}, [2]int{b.Hidden, b.ClosedHidden}, "every closed item is shown")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCreateItem(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectBegin()
	lockedEpic(mock, ongoingEpic.id, "ato_epic_active")
	mock.ExpectQuery(qNext).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(7))
	mock.ExpectExec("INSERT INTO portal_knowledge_pages").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO project_work").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO item_attribute_groups").WillReturnResult(ok())
	mock.ExpectExec(qValue).WithArgs(sqlmock.AnyArg(), arr("kp_new", "kp_new", "kp_new"), arr(worksql.State, worksql.Assignee, worksql.Due),
		arr("ato_work_todo", "sam@example.com", "2026-12-30"), arr("ato_work_todo", "sam@example.com", "2026-12-30"), "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec(qEvent).WithArgs(arr("prj_1", "prj_1", "prj_1"), arr("work_created", "work_assigned", "work_due"), sqlmock.AnyArg(), false,
		arr("work_item", "work_item", "work_item"), arr("kp_new", "kp_new", "kp_new"), arr("", "", ""), arr("todo", "sam@example.com", "2026-12-30"), "{f,f,f}", sqlmock.AnyArg(), sqlmock.AnyArg(), arr("created", "assigned", "due"), "", "").WillReturnResult(ok())
	mock.ExpectCommit()
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_new", project: "prj_1", title: "Send the survey", state: StateTodo, assignee: "sam@example.com", number: 7}))
	it, err := s.CreateItem(ctx, dana, ItemInput{Project: "prj_1", Title: " Send the survey ", State: "todo", Assignee: "Sam@Example.com", Due: "2026-12-30"})
	require.NoError(t, err)
	assert.Equal(t, "WEB-7", it.Reference)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCreateItemRefusals(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember), summary("prj_v", "Viewed", project.RoleViewer))
	var r *RefusedError
	_, err := s.CreateItem(ctx, dana, ItemInput{Title: "x"})
	require.ErrorAs(t, err, &r)
	_, err = s.CreateItem(ctx, dana, ItemInput{Project: "prj_hidden", Title: "x"})
	require.ErrorIs(t, err, project.ErrNotFound)

	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_v", project: "prj_v", title: OngoingTitle, status: EpicActive, perpetual: true}))
	_, err = s.CreateItem(ctx, dana, ItemInput{Project: "prj_v", Title: "x"})
	require.ErrorIs(t, err, ErrNotAllowed, "a Viewer is refused")

	for _, tc := range []struct {
		name string
		in   ItemInput
		want string
	}{
		{"no title", ItemInput{Project: "prj_1"}, "a title is needed"},
		{"credential", ItemInput{Project: "prj_1", Title: "key ghp_0123456789abcdefghij0123"}, "the title contains"},
		{"two lines", ItemInput{Project: "prj_1", Title: "a\nb"}, "a title is one line"},
		{"blocked without reason", ItemInput{Project: "prj_1", Title: "t", State: StateBlocked}, "Blocked needs a reason"},
		{"closed without outcome", ItemInput{Project: "prj_1", Title: "t", State: StateClosed}, "Closed needs an outcome"},
		{"bad state", ItemInput{Project: "prj_1", Title: "t", State: "waiting"}, "a state is one of"},
		{"off-team assignee", ItemInput{Project: "prj_1", Title: "t", Assignee: "eve@example.com"}, "is not on this project's team"},
		{"bad due", ItemInput{Project: "prj_1", Title: "t", Due: "soon"}, "YYYY-MM-DD"},
		{"credential reason", ItemInput{Project: "prj_1", Title: "t", State: StateBlocked, BlockedReason: "ghp_0123456789abcdefghij0123"}, "the reason contains"},
	} {
		mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
		_, err := s.CreateItem(ctx, dana, tc.in)
		require.ErrorAs(t, err, &r, tc.name)
		assert.Contains(t, r.Msg, tc.want, tc.name)
		assert.NotContains(t, r.Msg, "ghp_", "a refusal never repeats the credential")
	}

	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_old", project: "prj_1", title: OngoingTitle, status: EpicArchived, perpetual: true}))
	_, err = s.CreateItem(ctx, dana, ItemInput{Project: "prj_1", Title: "t"})
	require.ErrorAs(t, err, &r)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_i", KindItem, "prj_1"}))
	_, err = s.CreateItem(ctx, dana, ItemInput{Epic: "WEB-2", Title: "t"})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "is a work item")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdateItem(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	cur := row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, assignee: "sam@example.com", number: 4}
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e2", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_e2", project: "prj_1", title: "Survey", status: EpicOpen, number: 2}))
	mock.ExpectQuery(qEnd).WithArgs("prj_1").WillReturnRows(sqlmock.NewRows([]string{"r"}).AddRow(9.0))
	mock.ExpectBegin()
	lockedEpic(mock, "kp_e2", "ato_epic_open")
	mock.ExpectQuery(qBump).WithArgs("kp_a", 2, "dana@example.com", "work_state", "closed").WillReturnRows(bumped())
	mock.ExpectQuery("UPDATE portal_knowledge_pages SET title").WillReturnRows(sqlmock.NewRows([]string{"v", "title", "body"}).AddRow(3, "t", "b"))
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
	mock.ExpectExec(qValue).WithArgs(sqlmock.AnyArg(), "kp_a", worksql.State, "ato_work_closed", "ato_work_closed", "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec(qValue).WithArgs(sqlmock.AnyArg(), "kp_a", worksql.Outcome, "ato_work_done", "ato_work_done", "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec("UPDATE project_work SET epic_id").WillReturnResult(ok())
	mock.ExpectExec("UPDATE project_work SET rank").WithArgs("kp_a", 9.0).WillReturnResult(ok())
	mock.ExpectExec(qEvent).WithArgs(arr("prj_1", "prj_1", "prj_1"), arr("work_state", "work_moved", "work_renamed"), sqlmock.AnyArg(), false, arr("work_item", "work_item", "work_item"),
		arr("kp_a", "kp_a", "kp_a"), arr("todo", "kp_epic", "2"), arr("closed", "kp_e2", "3"), "{f,f,f}", sqlmock.AnyArg(), sqlmock.AnyArg(), arr("state", "moved", ""), "", "").WillReturnResult(ok())
	mock.ExpectCommit()
	closedRow := cur
	closedRow.state, closedRow.outcome = StateClosed, OutcomeDone
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(closedRow))
	it, err := s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{State: new("closed"), Outcome: new("done"), Epic: new("WEB-2"), Title: new("A, done"), BaseVersion: 2})
	require.NoError(t, err)
	assert.Equal(t, StateClosed, it.State)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdateItemRefusals(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember), summary("prj_v", "Viewed", project.RoleViewer))
	var r *RefusedError

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_v", KindItem, "prj_v"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_v", project: "prj_v", title: "V", state: StateTodo, number: 1}))
	_, err := s.UpdateItem(ctx, dana, "WEB-1", "", ItemChange{State: new(StateBlocked)})
	require.ErrorIs(t, err, ErrNotAllowed, "a Viewer's state change is refused on the server")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e", KindEpic, "prj_1"}))
	_, err = s.UpdateItem(ctx, dana, "WEB-1", "", ItemChange{})
	require.ErrorAs(t, err, &r)

	cur := row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, number: 4}
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_other", KindEpic, "prj_2"}))
	_, err = s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{Epic: new("BET-1")})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "its own project")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	_, err = s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{State: new(StateBlocked), BlockedBy: new("WEB-4")})
	require.ErrorAs(t, err, &r, "an item does not block itself")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_e", project: "prj_1", title: "Done epic", status: EpicClosed}))
	_, err = s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{Epic: new("WEB-2")})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "reopen it first")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	mock.ExpectBegin()
	mock.ExpectQuery(qBump).WillReturnRows(sqlmock.NewRows([]string{"v"}))
	mock.ExpectQuery(qStale).WithArgs("kp_a").WillReturnRows(sqlmock.NewRows([]string{"by", "a", "to", "at", "archived"}).AddRow("sam@example.com", "work_state", "blocked", time.Now(), false))
	mock.ExpectRollback()
	_, err = s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{Text: new("new"), BaseVersion: 1})
	var stale *ConflictError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, "The item has changed since you opened the board: sam@example.com moved it to Blocked.", stale.Msg)

	// A change that changes nothing writes nothing, and checks no version.
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(cur))
	_, err = s.UpdateItem(ctx, dana, "WEB-4", "", ItemChange{State: new(StateTodo), BaseVersion: 1})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEpics(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember), summary("prj_sub", "Sub", project.RoleMember))
	fakes(s).list[1].ParentID = "prj_1"
	mock.ExpectBegin()
	mock.ExpectQuery(qNext).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
	mock.ExpectExec("INSERT INTO portal_knowledge_pages").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO project_work").WillReturnResult(ok())
	mock.ExpectExec("INSERT INTO item_attribute_groups").WillReturnResult(ok())
	mock.ExpectExec(qValue).WillReturnResult(ok())
	mock.ExpectExec(qValue).WillReturnResult(ok())
	mock.ExpectExec(qValue).WillReturnResult(ok())
	mock.ExpectExec(qEvent).WillReturnResult(ok())
	mock.ExpectCommit()
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, due: "2027-01-15", number: 3}))
	mock.ExpectQuery(qRisk).WillReturnRows(sqlmock.NewRows([]string{"epic", "id", "key", "n", "title", "due"}))
	e, err := s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "Survey", Due: "2027-01-15"})
	require.NoError(t, err)
	assert.Equal(t, "WEB-3", e.Reference)

	_, err = s.CreateEpic(ctx, dana, EpicInput{Project: "prj_x", Title: "Survey"})
	require.ErrorIs(t, err, project.ErrNotFound)

	var r *RefusedError
	dated := epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, number: 3, open: 2}
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Status: new(EpicClosed)})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "has 2 open work items; close them or move them")

	for _, tc := range []struct {
		change EpicChange
		want   string
	}{
		{EpicChange{Due: new("2027-01-01")}, "has no due date"},
		{EpicChange{Status: new(EpicClosed)}, "never closed"},
		{EpicChange{Status: new(EpicOpen)}, "active or archived"},
	} {
		mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_epic", KindEpic, "prj_1"}))
		mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
		_, err = s.UpdateEpic(ctx, dana, "WEB-1", "", tc.change)
		require.ErrorAs(t, err, &r)
		assert.Contains(t, r.Msg, tc.want)
	}

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_epic", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	_, err = s.UpdateEpic(ctx, dana, "WEB-1", "", EpicChange{Status: new(EpicArchived)})
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "keeps one active ongoing epic")

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
	_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{SubProject: new("prj_x")})
	require.ErrorAs(t, err, &r)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
	mock.ExpectBegin()
	mock.ExpectQuery(qBump).WillReturnRows(bumped())
	mock.ExpectExec(qValue).WithArgs(sqlmock.AnyArg(), "kp_s", worksql.EpicOwner, "sam@example.com", "sam@example.com", "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec("UPDATE project_work SET sub_project_id").WithArgs("kp_s", "prj_sub").WillReturnResult(ok())
	mock.ExpectExec(qEvent).WillReturnResult(ok())
	mock.ExpectCommit()
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, sub: "prj_sub", number: 3}))
	e, err = s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Owner: new("sam@example.com"), SubProject: new("prj_sub")})
	require.NoError(t, err)
	require.NotNil(t, e.SubProject)
	assert.Equal(t, "Sub", e.SubProject.Name)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	_, err = s.UpdateEpic(ctx, dana, "WEB-4", "", EpicChange{})
	require.ErrorAs(t, err, &r)

	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	list, err := s.Epics(ctx, dana, "prj_1", true)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	_, err = s.Epics(ctx, dana, "prj_x", true)
	require.ErrorIs(t, err, project.ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSetKey(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead), summary("prj_m", "Member", project.RoleMember))
	_, err := s.SetKey(ctx, dana, "prj_m", "MEM")
	require.ErrorIs(t, err, ErrNotAllowed, "a Member does not change the key")
	_, err = s.SetKey(ctx, dana, "prj_x", "MEM")
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = s.SetKey(ctx, dana, "prj_1", "we b")
	var r *RefusedError
	require.ErrorAs(t, err, &r)

	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("AW"))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE projects SET work_key").WithArgs("prj_1", "WEB").WillReturnResult(ok())
	mock.ExpectExec(qEvent).WithArgs(arr("prj_1"), arr("key_changed"), arr("dana@example.com"), false, arr("project"), arr("prj_1"), arr("AW"), arr("WEB"), "{f}", sqlmock.AnyArg(), sqlmock.AnyArg(), arr(""), "", "").WillReturnResult(ok())
	mock.ExpectCommit()
	k, err := s.SetKey(ctx, dana, "prj_1", " web ")
	require.NoError(t, err)
	assert.Equal(t, "WEB", k)

	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}))
	_, err = s.SetKey(ctx, dana, "prj_1", "WEB")
	require.ErrorIs(t, err, project.ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStandingAndMyWork(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(
		row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, number: 2},
		row{id: "kp_b", project: "prj_1", title: "B", state: StateTodo, due: "2026-12-01", number: 3},
	))
	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	st, err := s.StandingOf(ctx, dana, "prj_1", "")
	require.NoError(t, err)
	assert.Equal(t, 1, st.Totals.Late)
	assert.Contains(t, st.Summary, "Acme website: 2 open")

	_, err = s.StandingOf(ctx, dana, "prj_x", "")
	require.ErrorIs(t, err, project.ErrNotFound)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_epic", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	st, err = s.StandingOf(ctx, dana, "", "WEB-1")
	require.NoError(t, err)
	assert.Equal(t, OngoingTitle, st.Epic.Title)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	_, err = s.StandingOf(ctx, dana, "", "WEB-2")
	var r *RefusedError
	require.ErrorAs(t, err, &r)

	mock.ExpectQuery(qItems).WillReturnRows(itemRows(
		row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, assignee: "dana@example.com", number: 2},
		row{id: "kp_b", project: "prj_1", title: "B", state: StateTodo, assignee: "dana@example.com", due: "2026-12-01", number: 3},
		row{id: "kp_c", project: "prj_1", title: "C", state: StateBacklog, assignee: "dana@example.com", due: "2026-12-22", number: 4},
		row{id: "kp_d", project: "prj_1", title: "D", state: StateBlocked, reason: "r", assignee: "dana@example.com", due: "2027-02-01", number: 5},
		row{id: "kp_e", project: "prj_1", title: "E", state: StateTodo, assignee: "dana@example.com", number: 6},
	))
	mine, err := s.MyWorkOf(ctx, dana)
	require.NoError(t, err)
	assert.Equal(t, 5, mine.Count)
	assert.Equal(t, 1, mine.Late)
	assert.Equal(t, 2, mine.Due, "late or due today")
	got := map[string]int{}
	for _, g := range mine.Groups {
		got[g.Key] = len(g.Items)
	}
	assert.Equal(t, map[string]int{"late": 1, "due_this_week": 1, "blocked": 1, "todo": 2, "backlog": 0}, got)

	empty, err := s.MyWorkOf(ctx, project.Actor{})
	require.NoError(t, err)
	assert.Len(t, empty.Groups, 5)

	mock.ExpectQuery(qCount).WithArgs(sqlmock.AnyArg(), "dana@example.com", "2026-12-22").WillReturnRows(sqlmock.NewRows([]string{"o", "l", "d"}).AddRow(2, 1, 1))
	c, err := s.CountOf(ctx, dana)
	require.NoError(t, err)
	assert.Equal(t, Count{Open: 2, Late: 1, Due: 1}, *c)
	mock.ExpectQuery(qCount).WillReturnError(errDB)
	_, err = s.CountOf(ctx, dana)
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestFind: a search leaves archived items out unless it asks for them, and a
// row of a project the reader does not open is dropped on the recheck.
func TestFind(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleViewer))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(
		epicRow{id: "kp_s", project: "prj_1", title: "Survey launch", status: EpicOpen, number: 1},
		epicRow{id: "kp_h", project: "prj_hidden", title: "Hidden", status: EpicOpen, number: 1},
	))
	mock.ExpectQuery(qItems + `[\s\S]*AND w\.archived_at IS NULL`).WillReturnRows(itemRows(
		row{id: "kp_a", project: "prj_1", title: "Send the survey", state: StateTodo, number: 2},
		row{id: "kp_z", project: "prj_hidden", title: "Hidden survey", state: StateTodo, number: 9},
	))
	epics, items, err := s.Find(ctx, dana, Search{Query: "survey", Limit: 10})
	require.NoError(t, err)
	require.Len(t, epics, 1)
	require.Len(t, items, 1)
	assert.Equal(t, "kp_a", items[0].ID)

	mock.ExpectQuery(qEpics).WillReturnRows(epicRows())
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(row{id: "kp_a", project: "prj_1", title: "A", state: StateClosed, number: 2, archived: true}))
	_, items, err = s.Find(ctx, dana, Search{Query: "survey", Archived: true, Limit: 10})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.NotNil(t, items[0].ArchivedAt)
	assert.Equal(t, "lead@example.com", items[0].ArchivedBy)

	mock.ExpectQuery(qEpics).WillReturnRows(epicRows())
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, _, err = s.Find(ctx, dana, Search{Query: "survey"})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEpics).WillReturnError(errDB)
	_, _, err = s.Find(ctx, dana, Search{Query: "survey"})
	require.ErrorIs(t, err, errDB)
	fakes(s).err = errDB
	_, _, err = s.Find(ctx, dana, Search{Query: "survey"})
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestReadErrors(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err := s.List(ctx, dana, ItemFilter{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEpics).WillReturnError(errDB)
	_, err = s.Epics(ctx, dana, "", false)
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_s", project: "prj_1", title: "S", status: EpicOpen, due: "2027-01-01"}))
	mock.ExpectQuery(qRisk).WillReturnError(errDB)
	_, err = s.Epics(ctx, dana, "", false)
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qKey).WillReturnError(errDB)
	_, err = s.key(ctx, "prj_1")
	require.ErrorIs(t, err, errDB)
	s.Projects = &fakeProjects{err: errDB}
	_, err = s.List(ctx, dana, ItemFilter{})
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStandingListsWorkAssignedOffTheTeamForLeads(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleLead))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows(
		row{id: "kp_a", project: "prj_1", title: "A", state: StateTodo, assignee: "gone@example.com", number: 2},
		row{id: "kp_b", project: "prj_1", title: "B", state: StateTodo, assignee: "sam@example.com", number: 3},
		row{id: "kp_c", project: "prj_1", title: "C", state: StateTodo, assignee: "gone@example.com", number: 4},
	))
	mock.ExpectQuery(qKey).WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	st, err := s.StandingOf(ctx, dana, "prj_1", "")
	require.NoError(t, err)
	require.Len(t, st.OffTeam, 2)
	assert.Equal(t, "WEB-2", st.OffTeam[0].Reference)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestKeys(t *testing.T) {
	s, mock := mocked(t)
	mock.ExpectQuery(`SELECT id, work_key FROM projects WHERE id = ANY`).WithArgs(arr("prj_1", "prj_2")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "work_key"}).AddRow("prj_1", "WEB").AddRow("prj_2", ""))
	keys, err := s.Keys(ctx, []string{"prj_1", "prj_2"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"prj_1": "WEB", "prj_2": ""}, keys)

	mock.ExpectQuery(`SELECT id, work_key FROM projects`).WillReturnError(errDB)
	_, err = s.Keys(ctx, []string{"prj_1"})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(`SELECT id, work_key FROM projects`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("prj_1"))
	_, err = s.Keys(ctx, []string{"prj_1"})
	require.ErrorContains(t, err, "read work keys")
}
