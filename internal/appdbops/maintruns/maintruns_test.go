package maintruns

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

var errDown = errors.New("db down")

func TestWhyACommandEndedEarly(t *testing.T) {
	ended := func(state, message string) error {
		return fmt.Errorf("vacuum: %w", &postgres.FailedError{Statement: &postgres.StatementError{SQLState: state, Message: message}})
	}
	for want, err := range map[string]error{
		"":            nil,
		ReasonInUse:   ended("55P03", "canceling statement due to lock timeout"),
		ReasonTooLong: ended("57014", "canceling statement due to statement timeout"),
		ReasonStopped: ended("57014", "canceling statement due to user request"),
		ReasonFailed:  ended("23505", "duplicate key"),
	} {
		reason, said := ReasonOf(err)
		assert.Equal(t, want, reason)
		if err != nil {
			failed, ok := errors.AsType[*postgres.FailedError](err)
			require.True(t, ok)
			assert.Contains(t, said, failed.Statement.Message)
		}
	}
	for _, err := range []error{errDown, &postgres.FailedError{Summary: "no connection"}} {
		reason, said := ReasonOf(err)
		assert.Equal(t, ReasonFailed, reason)
		assert.Empty(t, said, "nothing the database said")
	}
}

func TestTheLastMaintenance(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	const query = "SELECT id, timestamp, .* FROM audit_logs WHERE connection"
	cols := []string{"id", "at", "by", "command", "table", "success", "ms", "reason", "said"}
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(query).WithArgs("store", "appdb_maintain", maxRuns).WillReturnRows(sqlmock.NewRows(cols).
		AddRow("3", at, "ada@example.com", "vacuum", "public.orders", true, 9120, "", "").
		AddRow("2", at, "ada@example.com", "reindex", "", false, 5, ReasonInUse, strings.Repeat("x", 2*maxSaid)).
		AddRow("1", at, "ada@example.com", "analyze", "", false, 0, "", "failed"))
	runs, err := runsBefore(context.Background(), db, "store", "appdb_maintain")
	require.NoError(t, err)
	require.Len(t, runs, 3)
	assert.Equal(t, Run{ID: "3", At: at, By: "ada@example.com", Command: "vacuum", Table: "public.orders", Done: true, DurationMS: 9120}, runs[0])
	assert.Equal(t, ReasonInUse, runs[1].Reason)
	assert.Less(t, len(runs[1].Said), maxSaid+10)
	assert.Equal(t, ReasonFailed, runs[2].Reason, "one recorded before the reason was")

	mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows(cols))
	runs, err = runsBefore(context.Background(), db, "store", "appdb_maintain")
	require.NoError(t, err)
	assert.NotNil(t, runs)
	assert.Empty(t, runs)
	mock.ExpectQuery(query).WillReturnError(errDown)
	_, err = runsBefore(context.Background(), db, "store", "appdb_maintain")
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows(cols).AddRow("1", "no time", "", "", "", true, 0, "", ""))
	_, err = runsBefore(context.Background(), db, "store", "appdb_maintain")
	require.Error(t, err)
	mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows(cols).AddRow("1", at, "", "", "", true, 0, "", "").RowError(0, errDown))
	_, err = runsBefore(context.Background(), db, "store", "appdb_maintain")
	require.ErrorIs(t, err, errDown)
}

// reader answers one statement and keeps what it was asked.
type reader struct {
	rows  [][]any
	err   error
	asked postgres.Statement
}

func (r *reader) Query(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	r.asked = s
	return &postgres.Result{Rows: r.rows}, r.err
}

func (*reader) ConnectionRoles(string) []string { return []string{"store_app", "store_admin"} }

func TestWhatRunsNow(t *testing.T) {
	r := &reader{rows: [][]any{{int64(48377), "store_app", `VACUUM "orders"`, 74.5, true}, {int64(9), nil, "ANALYZE", 1.0, nil}}}
	got, err := runningNow(context.Background(), r, "store")
	require.NoError(t, err)
	assert.Equal(t, []Running{{PID: 48377, User: "store_app", Statement: `VACUUM "orders"`, Seconds: 74.5, MayStop: true}, {PID: 9, Statement: "ANALYZE", Seconds: 1}}, got,
		"a session whose user is not told is not one the platform may stop")
	assert.Equal(t, "store", r.asked.Connection)
	assert.Equal(t, []any{[]any{"store_app", "store_admin"}}, r.asked.Params, "whom it may stop is told by the roles of the connection")
	got, err = runningNow(context.Background(), &reader{}, "store")
	require.NoError(t, err)
	assert.NotNil(t, got)
	_, err = runningNow(context.Background(), &reader{err: errDown}, "store")
	require.ErrorIs(t, err, errDown)
}

func TestWhatADatabaseDoesNotSayLeavesItsRuns(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	const query = "FROM audit_logs"
	expect := func() {
		mock.ExpectQuery(query).WithArgs("store", "appdb_maintain", maxRuns).WillReturnRows(sqlmock.NewRows([]string{"id", "at", "by", "command", "table", "success", "ms", "reason", "said"}).
			AddRow("1", time.Now(), "ada@example.com", "vacuum", "", true, 5, "", ""))
	}
	expect()
	got, err := Of(context.Background(), db, &reader{rows: [][]any{{int64(9), "store_app", "ANALYZE", 1.0, true}}}, "store", "appdb_maintain")
	require.NoError(t, err)
	assert.True(t, got.RunningKnown)
	assert.Len(t, got.Running, 1)
	assert.Len(t, got.Items, 1)

	expect()
	got, err = Of(context.Background(), db, &reader{err: errDown}, "store", "appdb_maintain")
	require.NoError(t, err)
	assert.False(t, got.RunningKnown)
	assert.NotNil(t, got.Running, "answered as an empty list")
	assert.Len(t, got.Items, 1)

	mock.ExpectQuery(query).WillReturnError(errDown)
	_, err = Of(context.Background(), db, &reader{}, "store", "appdb_maintain")
	require.ErrorIs(t, err, errDown)
}
