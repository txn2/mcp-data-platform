package workarchive

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

var (
	errDB = errors.New("db down")
	at    = time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	lead  = project.Actor{Email: "lead@example.com"}
)

type opens struct {
	role string
	err  error
}

func (o opens) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	return []project.Summary{{ID: "prj_1", Name: "Acme website", Role: o.role}}, o.err
}

func mocked(t *testing.T, o opens) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &Service{DB: db, Work: &workitem.Service{DB: db, Projects: o, Now: func() time.Time { return at }}}, mock
}

const (
	qLocate  = `SELECT w\.page_id, w\.kind`
	qItems   = `SELECT w\.page_id, w\.project_id, pr\.name, pr\.work_key, w\.number, COALESCE\(w\.epic_id`
	qLock    = `SELECT page_id FROM project_work WHERE page_id = ANY\(\$1\) ORDER BY page_id FOR UPDATE`
	qLockAll = `WHERE page_id IN \(SELECT epic_id FROM project_work WHERE page_id = ANY\(\$1\)\)\s+ORDER BY page_id FOR UPDATE`
	qArchive = `SET archived_at = NOW\(\)`
	qRestore = `SET archived_at = NULL`
	qEvent   = `INSERT INTO project_events`
	qClosed  = `SELECT w\.page_id\s+FROM project_work w`
	qCount   = `SELECT COUNT\(\*\)\s+FROM project_work w`
)

type item struct {
	id, state string
	number    int
	archived  bool
}

func located(id string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"page_id", "kind", "project_id", "name", "work_key", "number", "title"}).
		AddRow(id, "work_item", "prj_1", "Acme website", "WEB", 1, "A title")
}

func items(list ...item) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{
		"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
		"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "start", "due", "reason", "blocked_by", "outcome", "rank",
		"archived_at", "archived_by",
	})
	for _, x := range list {
		var when any
		if x.archived {
			when = at
		}
		r.AddRow(x.id, "prj_1", "Acme website", "WEB", x.number, "kp_e", 1, "Survey", "A title", "", 1, "d", at, at,
			"ato_work_"+x.state, at, "", "", "", "", "", "", 1.0, when, "")
	}
	return r
}

func changed(ids ...string) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{"page_id", "project_id", "version"})
	for _, id := range ids {
		r.AddRow(id, "prj_1", 2)
	}
	return r
}

func ids(list ...string) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{"page_id"})
	for _, id := range list {
		r.AddRow(id)
	}
	return r
}

// TestArchiveRefusesWorkInHand: a To Do and a Blocked item are refused by name
// with why, one archived already is refused, and the closed one is archived.
func TestArchiveRefusesWorkInHand(t *testing.T) {
	s, mock := mocked(t, opens{role: project.RoleLead})
	refs := []string{"WEB-1", "WEB-2", "WEB-3", "WEB-4", "WEB-5"}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		mock.ExpectQuery(qLocate).WillReturnRows(located(id))
	}
	mock.ExpectQuery(qItems).WillReturnRows(items(
		item{"a", "closed", 1, false}, item{"b", "todo", 2, false}, item{"c", "blocked", 3, false}, item{"d", "closed", 4, true}, item{"e", "backlog", 5, false}))
	mock.ExpectBegin()
	mock.ExpectExec(qLock).WithArgs(`{"a","e"}`).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectQuery(qArchive).WithArgs(`{"a","e"}`, "lead@example.com", nil).WillReturnRows(changed("a"))
	mock.ExpectExec(qEvent).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(qItems).WillReturnRows(items(item{"a", "closed", 1, true}, item{"e", "todo", 5, false}))
	got, err := s.Archive(context.Background(), lead, refs, "")
	require.NoError(t, err)
	require.Len(t, got, 5)
	require.NoError(t, got[0].Err)
	assert.NotNil(t, got[0].Item.ArchivedAt)
	const why = ", which is still work in hand: close it or move it to Backlog, then archive it"
	require.EqualError(t, got[1].Err, "WEB-2 is in To Do"+why)
	require.EqualError(t, got[2].Err, "WEB-3 is Blocked"+why)
	require.EqualError(t, got[3].Err, "WEB-4 is already archived")
	require.EqualError(t, got[4].Err, "WEB-5 is in To Do"+why, "one moved while the call ran is not archived")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestArchiveIsForALead(t *testing.T) {
	for _, role := range []string{project.RoleMember, project.RoleViewer} {
		s, mock := mocked(t, opens{role: role})
		for _, change := range []func(context.Context, project.Actor, []string, string) ([]workitem.Changed, error){s.Archive, s.Restore} {
			mock.ExpectQuery(qLocate).WillReturnRows(located("a"))
			got, err := change(context.Background(), lead, []string{"WEB-1"}, "prj_1")
			require.NoError(t, err)
			require.ErrorIs(t, got[0].Err, workitem.ErrNotAllowed)
		}
		_, err := s.ClosedBefore(context.Background(), lead, "prj_1", "2026-12-01")
		require.ErrorIs(t, err, workitem.ErrNotAllowed)
		_, err = s.ArchiveClosedBefore(context.Background(), lead, "prj_1", "2026-12-01", 0)
		require.ErrorIs(t, err, workitem.ErrNotAllowed)
		_, err = s.ClosedBefore(context.Background(), lead, "prj_other", "2026-12-01")
		require.ErrorIs(t, err, project.ErrNotFound, "a project they do not open answers as one that does not exist")
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestRestore(t *testing.T) {
	s, mock := mocked(t, opens{role: project.RoleLead})
	for _, id := range []string{"a", "b", "c", "d"} {
		mock.ExpectQuery(qLocate).WillReturnRows(located(id))
	}
	mock.ExpectQuery(qItems).WillReturnRows(items(
		item{"a", "closed", 1, true}, item{"b", "closed", 2, false}, item{"c", "backlog", 3, true}, item{"d", "closed", 4, true}))
	mock.ExpectBegin()
	mock.ExpectExec(qLockAll).WithArgs(`{"a","c","d"}`).WillReturnResult(sqlmock.NewResult(0, 4))
	mock.ExpectExec(qLock).WithArgs(`{"a","c","d"}`).WillReturnResult(sqlmock.NewResult(0, 4))
	mock.ExpectQuery(qRestore).WithArgs(`{"a","c","d"}`, "lead@example.com").WillReturnRows(changed("d", "a"))
	mock.ExpectExec(qEvent).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()
	mock.ExpectQuery(qItems).WillReturnRows(items(item{"a", "closed", 1, false}, item{"c", "backlog", 3, true}))
	got, err := s.Restore(context.Background(), lead, []string{"WEB-1", "WEB-2", "WEB-3", "WEB-4"}, "prj_1")
	require.NoError(t, err)
	require.NoError(t, got[0].Err)
	assert.Nil(t, got[0].Item.ArchivedAt)
	require.EqualError(t, got[1].Err, "WEB-2 is not archived")
	require.EqualError(t, got[2].Err, "WEB-3 is in Backlog and its epic, WEB-1 Survey, is closed or archived: reopen the epic first")
	require.ErrorIs(t, got[3].Err, workitem.ErrNotFound, "one deleted since")
	require.NoError(t, mock.ExpectationsWereMet())
	require.EqualError(t, notRestored(&workitem.Item{Reference: "WEB-9"}), "WEB-9 is not archived")
	require.EqualError(t, changedMeanwhile(&workitem.Item{Reference: "WEB-9", State: workitem.StateClosed}), "WEB-9 was changed at the same moment; archive it again")
}

func TestTheCallIsBounded(t *testing.T) {
	s, mock := mocked(t, opens{role: project.RoleLead})
	_, err := s.Archive(context.Background(), lead, nil, "")
	require.EqualError(t, err, "name the work items, as WEB-42")
	_, err = s.Archive(context.Background(), lead, strings.Split(strings.Repeat("a ", MaxItems+1), " "), "")
	require.EqualError(t, err, "name at most 200 work items at once")
	require.NoError(t, mock.ExpectationsWereMet())
	s, _ = mocked(t, opens{err: errDB})
	_, err = s.Archive(context.Background(), lead, []string{"WEB-1"}, "")
	require.ErrorIs(t, err, errDB)
	_, err = s.ClosedBefore(context.Background(), lead, "prj_1", "2026-12-01")
	require.ErrorIs(t, err, errDB)
}

func TestClosedBefore(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s, mock := mocked(t, opens{role: project.RoleLead})
	mock.ExpectQuery(qCount).WithArgs("prj_1", day).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(2))
	got, err := s.ClosedBefore(ctx, lead, "prj_1", " 2026-12-01 ")
	require.NoError(t, err)
	assert.Equal(t, &Clearing{ClosedBefore: "2026-12-01", Count: 2}, got)

	expect := func(done ...string) {
		mock.ExpectBegin()
		mock.ExpectQuery(qClosed).WithArgs("prj_1", day).WillReturnRows(ids("a", "b"))
		mock.ExpectExec(qLock).WillReturnResult(sqlmock.NewResult(0, 2))
		mock.ExpectQuery(qArchive).WithArgs(`{"a","b"}`, "lead@example.com", day).WillReturnRows(changed(done...))
	}
	expect("a", "b")
	mock.ExpectExec(qEvent).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()
	got, err = s.ArchiveClosedBefore(ctx, lead, "prj_1", "2026-12-01", 2)
	require.NoError(t, err)
	assert.Equal(t, &Clearing{ClosedBefore: "2026-12-01", Count: 2, Archived: true}, got)

	expect("a")
	mock.ExpectRollback()
	_, err = s.ArchiveClosedBefore(ctx, lead, "prj_1", "2026-12-01", 2)
	conflict := new(workitem.ConflictError)
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, "The number of work items closed before 2026-12-01 is now 1, not 2. Nothing was archived.", conflict.Msg)

	_, err = s.ClosedBefore(ctx, lead, "prj_1", "yesterday")
	require.EqualError(t, err, "a date is written as YYYY-MM-DD")
	mock.ExpectBegin()
	mock.ExpectQuery(qClosed).WillReturnRows(ids())
	mock.ExpectCommit()
	got, err = s.ArchiveClosedBefore(ctx, lead, "prj_1", "2026-12-01", 0)
	require.NoError(t, err)
	assert.Zero(t, got.Count)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAFailureChangesNothing: each statement that fails is returned, and the
// transaction is rolled back.
func TestAFailureChangesNothing(t *testing.T) {
	ctx := context.Background()
	for name, expect := range map[string]func(sqlmock.Sqlmock){
		"begin": func(m sqlmock.Sqlmock) { m.ExpectBegin().WillReturnError(errDB) },
		"lock": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(qLockAll).WillReturnError(errDB)
			m.ExpectRollback()
		},
		"update": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(qLockAll).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(qLock).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery(qRestore).WillReturnError(errDB)
			m.ExpectRollback()
		},
		"rows": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(qLockAll).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(qLock).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery(qRestore).WillReturnRows(changed("a").RowError(0, errDB))
			m.ExpectRollback()
		},
		"event": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(qLockAll).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(qLock).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery(qRestore).WillReturnRows(changed("a"))
			m.ExpectExec(qEvent).WillReturnError(errDB)
			m.ExpectRollback()
		},
		"commit": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(qLockAll).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(qLock).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery(qRestore).WillReturnRows(changed("a"))
			m.ExpectExec(qEvent).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit().WillReturnError(errDB)
		},
	} {
		s, mock := mocked(t, opens{role: project.RoleLead})
		mock.ExpectQuery(qLocate).WillReturnRows(located("a"))
		mock.ExpectQuery(qItems).WillReturnRows(items(item{"a", "closed", 1, true}))
		expect(mock)
		_, err := s.Restore(ctx, lead, []string{"WEB-1"}, "")
		require.ErrorIs(t, err, errDB, name)
		require.NoError(t, mock.ExpectationsWereMet(), name)
	}
	s, mock := mocked(t, opens{role: project.RoleLead})
	mock.ExpectQuery(qCount).WillReturnError(errDB)
	_, err := s.ClosedBefore(ctx, lead, "prj_1", "2026-12-01")
	require.ErrorIs(t, err, errDB)
	for _, fail := range []func(){
		func() { mock.ExpectQuery(qClosed).WillReturnError(errDB) },
		func() { mock.ExpectQuery(qClosed).WillReturnRows(ids("a").RowError(0, errDB)) },
		func() {
			mock.ExpectQuery(qClosed).WillReturnRows(ids("a"))
			mock.ExpectExec(qLock).WillReturnError(errDB)
		},
	} {
		mock.ExpectBegin()
		fail()
		mock.ExpectRollback()
		_, err = s.ArchiveClosedBefore(ctx, lead, "prj_1", "2026-12-01", 1)
		require.ErrorIs(t, err, errDB)
	}
}
