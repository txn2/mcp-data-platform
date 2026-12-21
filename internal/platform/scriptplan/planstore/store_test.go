package planstore

import (
	"context"
	"errors"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
)

func mockStore(t *testing.T) (*PostgresStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db), mock
}

var planFields = []string{"request_id", "run_id", "mode", "sha256", "effects", "limits", "handlers", "sending", "sent", "ended"}

// TestStoreReadsAPlan reads a plan by its run and by its request.
func TestStoreReadsAPlan(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	one := func() *sqlmock.Rows {
		return sqlmock.NewRows(planFields).AddRow("apr_1", "sr_1", approval.PlanExact, "abc", "sealed",
			[]byte(`{"groups":[{"kind":"call","operation":"addMembers","calls":5,"items":2500}]}`), "{h1,h2}", 3, 2, false)
	}
	mock.ExpectQuery(regexp.QuoteMeta("WHERE run_id = $1")).WithArgs("sr_1").WillReturnRows(one())
	r, err := s.Of(ctx, "sr_1")
	require.NoError(t, err)
	assert.Equal(t, []string{"h1", "h2"}, r.handlers)
	assert.Equal(t, 5, r.Limits.Groups[0].Calls)
	assert.Equal(t, 3, r.Sending)

	mock.ExpectQuery(regexp.QuoteMeta("WHERE request_id = $1")).WithArgs("apr_1").WillReturnRows(sqlmock.NewRows(planFields))
	_, err = s.ByRequest(ctx, "apr_1")
	require.ErrorIs(t, err, ErrNoPlan)
	mock.ExpectQuery(regexp.QuoteMeta("WHERE request_id = $1")).WillReturnError(errors.New("down"))
	_, err = s.ByRequest(ctx, "apr_1")
	require.ErrorContains(t, err, "reading the plan")
	mock.ExpectQuery(regexp.QuoteMeta("WHERE request_id = $1")).
		WillReturnRows(sqlmock.NewRows(planFields).AddRow("a", "s", "exact", "", "", []byte(`{`), "{}", 0, 0, false))
	_, err = s.ByRequest(ctx, "apr_1")
	require.ErrorContains(t, err, "reading the plan's limits")
}

// TestStoreWritesAPlan stores, marks and ends one.
func TestStoreWritesAPlan(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO script_plans")).
		WithArgs("apr_1", "sr_1", "exact", "abc", "sealed", []byte(`{"groups":null}`), "{}").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Save(ctx, &Plan{RequestID: "apr_1", RunID: "sr_1", Mode: "exact", sha256: "abc", Sealed: "sealed"}))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO script_plans")).WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.Save(ctx, &Plan{}), "storing the plan")

	mock.ExpectExec(regexp.QuoteMeta("SET sending = $2, sent = $3 WHERE request_id = $1 AND ended_at IS NULL")).
		WithArgs("apr_1", 2, 1).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Mark(ctx, "apr_1", 2, 1))
	mock.ExpectExec(regexp.QuoteMeta("SET sending = $2")).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.Mark(ctx, "apr_1", 2, 1), ErrNoPlan)
	mock.ExpectExec(regexp.QuoteMeta("SET sending = $2")).WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.Mark(ctx, "apr_1", 2, 1), "recording how far")

	mock.ExpectExec(regexp.QuoteMeta("SET effects = NULL")).WithArgs("apr_1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.End(ctx, "apr_1"))
	mock.ExpectExec(regexp.QuoteMeta("SET effects = NULL")).WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.End(ctx, "apr_1"), "ending the plan")

	mock.ExpectQuery(regexp.QuoteMeta("FROM script_state")).WithArgs("script_1").WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(7))
	n, err := s.StateRevision(ctx, "script_1")
	require.NoError(t, err)
	assert.Equal(t, int64(7), n)
	mock.ExpectQuery(regexp.QuoteMeta("FROM script_state")).WillReturnError(errors.New("down"))
	_, err = s.StateRevision(ctx, "script_1")
	require.Error(t, err)
}

// TestStoreSettles moves a waiting run on in one transaction, or not at all.
func TestStoreSettles(t *testing.T) {
	ctx := context.Background()
	settled := func(status string) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "status"}).AddRow("sr_1", status)
	}
	down := errors.New("down")
	// Once a run is settled the next one is looked for.
	last := func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectQuery("UPDATE script_runs").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}))
		m.ExpectRollback()
	}
	for name, tt := range map[string]struct {
		expect  func(sqlmock.Sqlmock)
		started int
		fails   bool
	}{
		"approved": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WithArgs("apr_1").WillReturnRows(settled("approved"))
			m.ExpectExec("INSERT INTO script_runs").WithArgs("sr_1", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("INSERT INTO script_run_files").WithArgs("sr_1", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectExec("pg_notify").WithArgs(scriptstore.NotifyChannel, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit()
			last(m)
		}, 1, false},
		"the files": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(settled("approved"))
			m.ExpectExec("INSERT INTO script_runs").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("INSERT INTO script_run_files").WillReturnError(down)
			m.ExpectRollback()
		}, 0, true},
		"declined": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(settled("declined"))
			m.ExpectExec("UPDATE script_plans").WithArgs("apr_1").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("pg_notify").WithArgs(scriptstore.NotifyChannel, "sr_1").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit()
			last(m)
		}, 0, false},
		"settled already": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}))
			m.ExpectRollback()
		}, 0, false},
		"no transaction": {func(m sqlmock.Sqlmock) { m.ExpectBegin().WillReturnError(down) }, 0, true},
		"the run": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnError(down)
			m.ExpectRollback()
		}, 0, true},
		"the next run": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(settled("approved"))
			m.ExpectExec("INSERT INTO script_runs").WillReturnError(down)
			m.ExpectRollback()
		}, 0, true},
		"the plan": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(settled("expired"))
			m.ExpectExec("UPDATE script_plans").WillReturnError(down)
			m.ExpectRollback()
		}, 0, true},
		"the notice": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(settled("withdrawn"))
			m.ExpectExec("UPDATE script_plans").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("pg_notify").WillReturnError(down)
			m.ExpectRollback()
		}, 0, true},
		"the commit": {func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectQuery("UPDATE script_runs").WillReturnRows(settled("withdrawn"))
			m.ExpectExec("UPDATE script_plans").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("pg_notify").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit().WillReturnError(down)
		}, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			s, mock := mockStore(t)
			tt.expect(mock)
			started, err := s.Settle(ctx, "apr_1")
			assert.Equal(t, tt.fails, err != nil)
			assert.Len(t, started, tt.started)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// TestStoreWaitedOn reads what a run that waited, waited on.
func TestStoreWaitedOn(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	mock.ExpectQuery("SELECT a.subject_kind").WithArgs("sr_1").WillReturnRows(sqlmock.NewRows([]string{"kind"}).AddRow("file_version"))
	got, err := s.WaitedOn(ctx, "sr_1")
	require.NoError(t, err)
	assert.Equal(t, "file_version", got)
	mock.ExpectQuery("SELECT a.subject_kind").WillReturnRows(sqlmock.NewRows([]string{"kind"}))
	got, err = s.WaitedOn(ctx, "sr_none")
	require.NoError(t, err)
	assert.Empty(t, got)
	mock.ExpectQuery("SELECT a.subject_kind").WillReturnError(errors.New("down"))
	_, err = s.WaitedOn(ctx, "sr_1")
	require.Error(t, err)
}

// TestStoreSweeps lists what is left to move on.
func TestStoreSweeps(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	mock.ExpectQuery("a.status <> 'pending'").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("apr_1").AddRow("apr_2"))
	ids, err := s.Unsettled(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"apr_1", "apr_2"}, ids)
	mock.ExpectQuery("a.subject_kind = 'plan'").WillReturnError(errors.New("down"))
	_, err = s.Abandoned(ctx)
	require.Error(t, err)
	mock.ExpectQuery("a.subject_kind = 'plan'").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(nil))
	_, err = s.Abandoned(ctx)
	require.Error(t, err)
	mock.ExpectQuery("a.subject_kind = 'plan'").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a").RowError(0, errors.New("cut off")))
	_, err = s.Abandoned(ctx)
	require.Error(t, err)

	fields := []string{"request_id", "run", "sent", "calls", "error"}
	mock.ExpectQuery("UPDATE script_plans p").WillReturnRows(sqlmock.NewRows(fields).
		AddRow("apr_1", "sr_2", 3, 5, "stopped").AddRow("apr_2", "", 0, 5, ""))
	over, err := s.Sweep(ctx)
	require.NoError(t, err)
	assert.Equal(t, []Swept{{RequestID: "apr_1", RunID: "sr_2", Sent: 3, Calls: 5, Err: "stopped"}}, over, "a declined plan has nothing to say it sent")
	mock.ExpectQuery("UPDATE script_plans p").WillReturnError(errors.New("down"))
	_, err = s.Sweep(ctx)
	require.Error(t, err)
	mock.ExpectQuery("UPDATE script_plans p").WillReturnRows(sqlmock.NewRows(fields).AddRow(nil, "", 0, 0, ""))
	_, err = s.Sweep(ctx)
	require.Error(t, err)
	mock.ExpectQuery("UPDATE script_plans p").WillReturnRows(sqlmock.NewRows(fields).AddRow("a", "", 0, 0, "").RowError(0, errors.New("cut off")))
	_, err = s.Sweep(ctx)
	require.Error(t, err)
}
