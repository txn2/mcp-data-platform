package postgres

import (
	"database/sql/driver"
	"errors"
	"net"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// anyArgs is one matcher per parameter of a statement of rows events, with the
// id of each row given.
func anyArgs(ids ...string) []driver.Value {
	args := make([]driver.Value, 0, len(ids)*len(insertedColumns))
	for _, id := range ids {
		args = append(args, id)
		for range len(insertedColumns) - 1 {
			args = append(args, sqlmock.AnyArg())
		}
	}
	return args
}

func TestLogBatch_OneStatementAndTheEndingsLast(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	at := time.Now()
	event := func(id string, ended bool) audit.Event {
		return audit.Event{ID: id, Timestamp: at, WorkEnded: ended}
	}
	mock.ExpectExec(regexp.QuoteMeta(keepRow)).WithArgs(anyArgs("a", "b", "c")...).WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectExec(regexp.QuoteMeta("DO UPDATE SET")).WithArgs(anyArgs("d", "a")...).WillReturnResult(sqlmock.NewResult(0, 2))
	// "a" ends twice: one statement may write over a row once, and the last wins.
	require.NoError(t, New(db, Config{}).LogBatch(t.Context(), []audit.Event{
		event("a", true), event("a", false), event("b", false), event("d", true), event("a", true), event("c", false),
	}))
	require.NoError(t, mock.ExpectationsWereMet())

	require.NoError(t, New(db, Config{}).LogBatch(t.Context(), nil), "nothing to write asks the database nothing")
}

// TestLogBatch_SaysWhenTheDatabaseIsAway: the writer tries again on
// ErrUnavailable alone, so an error about the event must not be one.
func TestLogBatch_SaysWhenTheDatabaseIsAway(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		away bool
	}{
		"restarting":     {&pq.Error{Code: "57P01"}, true},
		"starting up":    {&pq.Error{Code: "57P03"}, true},
		"connection cut": {&net.OpError{Op: "read", Err: syscall.ECONNRESET}, true},
		"value too long": {&pq.Error{Code: "22001"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			mock.ExpectExec("INSERT INTO audit_logs").WillReturnError(tc.err)
			got := New(db, Config{}).LogBatch(t.Context(), []audit.Event{{ID: "a", Timestamp: time.Now()}})
			require.ErrorIs(t, got, tc.err)
			assert.Equal(t, tc.away, errors.Is(got, audit.ErrUnavailable))
		})
	}
}

// TestBuildInsert_FitsTheParametersOfOneStatement: PostgreSQL takes 65,535.
func TestBuildInsert_FitsTheParametersOfOneStatement(t *testing.T) {
	assert.Less(t, maxRowsPerInsert*len(insertedColumns), 65_536)
	assert.Equal(t, 3*len(insertedColumns), strings.Count(buildInsert(3, keepRow), "$"))
	assert.Len(t, insertedValues(audit.Event{}), len(insertedColumns))
}
