package workitem

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

// createSteps is each statement a new work item makes, in order.
var createSteps = []string{
	"BEGIN", qLockEpic, qEpicState, qNext, "INSERT INTO portal_knowledge_pages", "INSERT INTO portal_knowledge_page_versions", "INSERT INTO project_work",
	"INSERT INTO item_attribute_groups", qValue, qEvent, "COMMIT",
}

// expectUntil expects createSteps up to the one at fail, which fails.
func expectUntil(mock sqlmock.Sqlmock, fail int, err error) {
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	for i, step := range createSteps[:fail+1] {
		var failWith error
		if i == fail {
			failWith = err
		}
		expectStep(mock, step, failWith)
	}
	if fail > 0 && createSteps[fail] != "COMMIT" {
		mock.ExpectRollback()
	}
}

// expectStep expects one step, failing with err when it is not nil.
func expectStep(mock sqlmock.Sqlmock, step string, err error) {
	switch step {
	case "BEGIN":
		mock.ExpectBegin().WillReturnError(err)
	case "COMMIT":
		mock.ExpectCommit().WillReturnError(err)
	case qEpicState:
		e := mock.ExpectQuery(qEpicState)
		if err != nil {
			e.WillReturnError(err)
			return
		}
		e.WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("ato_epic_active"))
	case qNext:
		e := mock.ExpectQuery(qNext)
		if err != nil {
			e.WillReturnError(err)
			return
		}
		e.WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(1))
	default:
		e := mock.ExpectExec(step)
		if err != nil {
			e.WillReturnError(err)
			return
		}
		e.WillReturnResult(ok())
	}
}

func TestEveryWriteStepFailsWhole(t *testing.T) {
	for fail := range createSteps {
		s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
		expectUntil(mock, fail, errDB)
		_, err := s.CreateItem(ctx, dana, ItemInput{Project: "prj_1", Title: "t"})
		require.ErrorIs(t, err, errDB, createSteps[fail])
		require.NoError(t, mock.ExpectationsWereMet(), createSteps[fail])
	}
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	expectUntil(mock, 3, sql.ErrNoRows)
	_, err := s.CreateItem(ctx, dana, ItemInput{Project: "prj_1", Title: "t"})
	require.ErrorIs(t, err, project.ErrNotFound, "a project gone in the meantime")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestTextLimitsAndScanner(t *testing.T) {
	s := &Service{}
	_, _, err := s.checkText(ctx, strings.Repeat("a", maxTitle+1), "", true)
	assert.Error(t, err)
	_, _, err = s.checkText(ctx, "t", strings.Repeat("a", maxText+1), true)
	assert.Error(t, err)
	_, _, err = s.checkText(ctx, "", "", false)
	require.NoError(t, err, "no scanner checks nothing")
	s.Secrets = failingScanner{}
	_, _, err = s.checkText(ctx, "t", "", true)
	require.ErrorIs(t, err, errDB)
	assert.False(t, (&Service{}).now().IsZero())
}

type failingScanner struct{}

func (failingScanner) Scan(context.Context, []secretscan.Field) ([]secretscan.Finding, error) {
	return nil, errDB
}

func TestBlockedRules(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	r, err := s.readable(ctx, dana)
	require.NoError(t, err)
	v := &values{state: StateBlocked, reason: strings.Repeat("r", maxReason+1)}
	assert.Error(t, s.blocked(ctx, r, "prj_1", "kp_a", v))
	v = &values{state: StateBlocked, reason: "a\nb"}
	assert.Error(t, s.blocked(ctx, r, "prj_1", "kp_a", v))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	v = &values{state: StateBlocked, blockedBy: "WEB-77"}
	require.ErrorIs(t, s.blocked(ctx, r, "prj_1", "kp_a", v), ErrNotFound)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_b", KindItem, "prj_1"}))
	v = &values{state: StateBlocked, blockedBy: "WEB-3"}
	require.NoError(t, s.blocked(ctx, r, "prj_1", "kp_a", v))
	assert.Equal(t, "kp_b", v.blockedBy, "the item waited on is kept by its id")
	v = &values{state: StateTodo, reason: "left over", blockedBy: "kp_b"}
	require.NoError(t, s.blocked(ctx, r, "prj_1", "kp_a", v))
	assert.Empty(t, v.reason+v.blockedBy, "leaving Blocked clears its reason")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPlaceInANamedEpic(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	r, err := s.readable(ctx, dana)
	require.NoError(t, err)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, due: "2027-01-01"}))
	mock.ExpectQuery(qRisk).WillReturnRows(sqlmock.NewRows([]string{"epic", "id", "key", "n", "title", "due"}))
	e, err := s.placeFor(ctx, r, "", "WEB-3")
	require.NoError(t, err)
	assert.Equal(t, "kp_s", e.ID)
	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err = s.placeFor(ctx, r, "", "WEB-3")
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEpics).WillReturnError(errDB)
	_, err = s.placeFor(ctx, r, "prj_1", "")
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	_, err = s.item(ctx, r, "kp_gone", false)
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows())
	_, err = s.epic(ctx, r, "kp_gone", false)
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	_, err = s.List(ctx, dana, ItemFilter{Epic: "WEB-3"})
	require.NoError(t, err)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	_, err = s.List(ctx, dana, ItemFilter{Epic: "WEB-99"})
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEpicRulesMore(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember), summary("prj_v", "Viewed", project.RoleViewer))
	var r *RefusedError
	_, err := s.CreateEpic(ctx, dana, EpicInput{Project: "prj_v", Title: "x"})
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1"})
	require.ErrorAs(t, err, &r)
	_, err = s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "x", Owner: "eve@example.com"})
	require.ErrorAs(t, err, &r)
	_, err = s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "x", Due: "soon"})
	require.ErrorAs(t, err, &r)
	mock.ExpectBegin().WillReturnError(errDB)
	_, err = s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "x"})
	require.ErrorIs(t, err, errDB)

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_v", KindEpic, "prj_v"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(epicRow{id: "kp_v", project: "prj_v", title: "V", status: EpicOpen}))
	_, err = s.UpdateEpic(ctx, dana, "VIE-1", "", EpicChange{})
	require.ErrorIs(t, err, ErrNotAllowed)
	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err = s.UpdateEpic(ctx, dana, "WEB-1", "", EpicChange{})
	require.ErrorIs(t, err, errDB)

	dated := epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, number: 3}
	for _, c := range []EpicChange{{Due: new("soon")}, {Owner: new("eve@example.com")}, {Status: new(EpicArchived)}, {Title: new("a\nb")}} {
		mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
		mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
		_, err = s.UpdateEpic(ctx, dana, "WEB-3", "", c)
		require.ErrorAs(t, err, &r)
	}

	second := epicRow{id: "kp_more", project: "prj_1", title: "Support", status: EpicActive, number: 5, perpetual: true}
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_epic", KindEpic, "prj_1"}))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic, second))
	mock.ExpectBegin()
	mock.ExpectQuery(qBump).WillReturnRows(bumped())
	mock.ExpectExec("SELECT 1 FROM projects").WithArgs("prj_1").WillReturnResult(ok())
	mock.ExpectQuery("SELECT EXISTS .* w.perpetual").WithArgs("prj_1", "kp_epic").WillReturnRows(sqlmock.NewRows([]string{"is"}).AddRow(true))
	mock.ExpectQuery("UPDATE portal_knowledge_pages SET title").WillReturnRows(sqlmock.NewRows([]string{"v", "title", "body"}).AddRow(2, "t", "b"))
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
	mock.ExpectExec(qValue).WithArgs(sqlmock.AnyArg(), "kp_epic", worksql.EpicStatus, "ato_epic_archived", "ato_epic_archived", "dana@example.com").WillReturnResult(ok())
	mock.ExpectExec(qEvent).WillReturnResult(ok())
	mock.ExpectCommit()
	archived := ongoingEpic
	archived.status = EpicArchived
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(archived))
	e, err := s.UpdateEpic(ctx, dana, "WEB-1", "", EpicChange{Status: new(EpicArchived), Text: new("Kept for history")})
	require.NoError(t, err)
	assert.Equal(t, EpicArchived, e.Status)

	r2, err := s.readable(ctx, dana)
	require.NoError(t, err)
	v := &epicValues{status: EpicArchived}
	require.NoError(t, s.checkPerpetual(ctx, r2, &Epic{Perpetual: true, Status: EpicArchived}, v), "an archived epic stays archived")
	mock.ExpectQuery(qEpics).WillReturnError(errDB)
	require.ErrorIs(t, s.checkPerpetual(ctx, r2, &Epic{Perpetual: true, Status: EpicActive, Project: "prj_1"}, v), errDB)
	got, err := subProjectFor(r2, &Epic{Project: "prj_1"}, " ")
	require.NoError(t, err)
	assert.Empty(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestBoardAndStandingErrors(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err := s.BoardOf(ctx, dana, "prj_1", ItemFilter{Epic: "WEB-1"})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = s.BoardOf(ctx, dana, "prj_1", ItemFilter{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	mock.ExpectQuery(qCounted).WillReturnError(errDB)
	_, err = s.BoardOf(ctx, dana, "prj_1", ItemFilter{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	mock.ExpectQuery(qCounted).WillReturnRows(counted(0))
	mock.ExpectQuery(qCounted).WillReturnError(errDB)
	_, err = s.BoardOf(ctx, dana, "prj_1", ItemFilter{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	mock.ExpectQuery(qCounted).WillReturnRows(counted(0))
	mock.ExpectQuery(qCounted).WillReturnRows(counted(0))
	mock.ExpectQuery(qEpics).WillReturnError(errDB)
	_, err = s.BoardOf(ctx, dana, "prj_1", ItemFilter{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnRows(itemRows())
	mock.ExpectQuery(qCounted).WillReturnRows(counted(0))
	mock.ExpectQuery(qCounted).WillReturnRows(counted(0))
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qKey).WillReturnError(errDB)
	_, err = s.BoardOf(ctx, dana, "prj_1", ItemFilter{})
	require.ErrorIs(t, err, errDB)

	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err = s.StandingOf(ctx, dana, "", "WEB-1")
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEpics).WillReturnError(errDB)
	_, err = s.StandingOf(ctx, dana, "prj_1", "")
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qEpics).WillReturnRows(epicRows(ongoingEpic))
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = s.StandingOf(ctx, dana, "prj_1", "")
	require.ErrorIs(t, err, errDB)

	mock.ExpectQuery(qLocate).WillReturnError(errDB)
	_, err = s.UpdateItem(ctx, dana, "WEB-1", "", ItemChange{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = s.UpdateItem(ctx, dana, "WEB-1", "", ItemChange{})
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qItems).WillReturnError(errDB)
	_, err = s.MyWorkOf(ctx, dana)
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHistoryReadErrors(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qHistory).WillReturnError(errDB)
	_, _, err := s.Get(ctx, dana, "WEB-1", "")
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_a", KindItem, "prj_1"}))
	mock.ExpectQuery(qHistory).WillReturnRows(sqlmock.NewRows([]string{"action"}).AddRow("x"))
	_, _, err = s.Get(ctx, dana, "WEB-1", "")
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEpicWritesFailWhole(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleMember), summary("prj_sub", "Sub", project.RoleMember))
	fakes(s).list[1].ParentID = "prj_1"
	dated := epicRow{id: "kp_s", project: "prj_1", title: "Survey", status: EpicOpen, number: 3}

	// A new epic: the number, the page and the values each fail the whole.
	for _, fail := range []string{qNext, "INSERT INTO portal_knowledge_pages", qValue} {
		mock.ExpectBegin()
		if fail == qNext {
			mock.ExpectQuery(qNext).WillReturnError(errDB)
		} else {
			mock.ExpectQuery(qNext).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
			if fail == qValue {
				mock.ExpectExec("INSERT INTO portal_knowledge_pages").WillReturnResult(ok())
				mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
				mock.ExpectExec("INSERT INTO project_work").WillReturnResult(ok())
				mock.ExpectExec("INSERT INTO item_attribute_groups").WillReturnResult(ok())
			}
			mock.ExpectExec(fail).WillReturnError(errDB)
		}
		mock.ExpectRollback()
		_, err := s.CreateEpic(ctx, dana, EpicInput{Project: "prj_1", Title: "Survey"})
		require.ErrorIs(t, err, errDB, fail)
	}

	// A change: the text, the values and the sub-project each fail the whole.
	for _, fail := range []string{"UPDATE portal_knowledge_pages SET title", qValue, "UPDATE project_work SET sub_project_id"} {
		mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_s", KindEpic, "prj_1"}))
		mock.ExpectQuery(qEpics).WillReturnRows(epicRows(dated))
		mock.ExpectBegin()
		mock.ExpectQuery(qBump).WillReturnRows(bumped())
		if fail == "UPDATE portal_knowledge_pages SET title" {
			mock.ExpectQuery(fail).WillReturnError(errDB)
		} else {
			mock.ExpectQuery("UPDATE portal_knowledge_pages SET title").WillReturnRows(sqlmock.NewRows([]string{"v", "title", "body"}).AddRow(2, "t", "b"))
			mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnResult(ok())
			if fail == qValue {
				mock.ExpectExec(qValue).WillReturnError(errDB)
			} else {
				mock.ExpectExec(qValue).WillReturnResult(ok())
				mock.ExpectExec(fail).WillReturnError(errDB)
			}
		}
		mock.ExpectRollback()
		_, err := s.UpdateEpic(ctx, dana, "WEB-3", "", EpicChange{Text: new("New"), Owner: new("sam@example.com"), SubProject: new("prj_sub")})
		require.ErrorIs(t, err, errDB, fail)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestKindOf(t *testing.T) {
	s, mock := mocked(t, summary("prj_1", "Acme website", project.RoleViewer))
	mock.ExpectQuery(qLocate).WillReturnRows(locateRows([3]string{"kp_e", KindEpic, "prj_1"}))
	kind, id, err := s.KindOf(ctx, dana, "WEB-1", "prj_1")
	require.NoError(t, err)
	assert.Equal(t, [2]string{KindEpic, "kp_e"}, [2]string{kind, id})

	mock.ExpectQuery(qLocate).WillReturnRows(locateRows())
	_, _, err = s.KindOf(ctx, dana, "WEB-9", "")
	require.ErrorIs(t, err, ErrNotFound)

	fakes(s).err = errDB
	_, _, err = s.KindOf(ctx, dana, "WEB-1", "")
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}
