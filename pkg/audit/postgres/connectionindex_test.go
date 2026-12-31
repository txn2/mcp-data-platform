package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/nojit/nojittest"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

func mockStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db, Config{}), mock
}

func TestEnsureConnectionIndex_BuildsEachPartitionConcurrently(t *testing.T) {
	store, mock := mockStore(t)
	mock.ExpectQuery("SELECT c.relname").WillReturnRows(sqlmock.NewRows([]string{"relname"}).AddRow("audit_logs_default"))
	done := sqlmock.NewResult(0, 0)
	mock.ExpectExec(`DROP INDEX CONCURRENTLY IF EXISTS "audit_logs_default_connection_timestamp_idx"`).WillReturnResult(done)
	mock.ExpectExec(`CREATE INDEX CONCURRENTLY "audit_logs_default_connection_timestamp_idx" ON "audit_logs_default" \(connection, timestamp\)`).WillReturnResult(done)
	mock.ExpectExec(`ALTER INDEX idx_audit_logs_connection ATTACH PARTITION "audit_logs_default_connection_timestamp_idx"`).WillReturnResult(done)
	for range laterIndexes[1:] {
		mock.ExpectQuery("SELECT c.relname").WillReturnRows(sqlmock.NewRows([]string{"relname"}))
	}
	require.NoError(t, store.EnsureConnectionIndex(t.Context()))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEnsureConnectionIndex_SaysWhatFailed(t *testing.T) {
	store, mock := mockStore(t)
	mock.ExpectQuery("SELECT c.relname").WillReturnError(errors.New("connection reset"))
	require.ErrorContains(t, store.connectionIndexStep(t.Context()), "connection reset")

	mock.ExpectQuery("SELECT c.relname").WillReturnRows(sqlmock.NewRows([]string{"relname"}).AddRow("audit_logs_default"))
	mock.ExpectExec("DROP INDEX").WillReturnError(errors.New("lock timeout"))
	require.ErrorContains(t, store.connectionIndexStep(t.Context()), "building idx_audit_logs_connection for audit_logs_default: lock timeout")
}

// Until every partition is indexed the connections are listed over the last
// day; once the index is valid, over everything, without asking again.
func TestDistinctConnections_WaitForTheIndex(t *testing.T) {
	store, mock := mockStore(t)
	list := func() []string {
		got, err := store.Distinct(context.Background(), colConnection, nil, nil)
		require.NoError(t, err)
		return got
	}
	valid := func(v bool) *sqlmock.Rows { return sqlmock.NewRows([]string{"valid"}).AddRow(v) }
	read := func(query string) {
		nojittest.Opens(mock)
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"connection"}).AddRow("warehouse"))
		mock.ExpectCommit()
	}

	mock.ExpectQuery("SELECT COALESCE").WillReturnRows(valid(false))
	read(`SELECT DISTINCT connection FROM audit_logs WHERE connection IS NOT NULL AND timestamp >= \$1`)
	assert.Equal(t, []string{"warehouse"}, list())

	mock.ExpectQuery("SELECT COALESCE").WillReturnRows(valid(true))
	read("WITH RECURSIVE")
	assert.Equal(t, []string{"warehouse"}, list())

	read("WITH RECURSIVE")
	assert.Equal(t, []string{"warehouse"}, list())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestApplyAuditFilter_ConnectionIsExact(t *testing.T) {
	query, args, err := buildQuery(audit.QueryFilter{Connection: "a"})
	require.NoError(t, err)
	assert.Contains(t, query, "WHERE connection = $1")
	assert.Equal(t, []any{"a"}, args)
}
