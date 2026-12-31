//go:build integration

package postgres

// The batched insert and the asynchronous writer over it, against the real
// partitioned audit_logs (#3700).

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

func counted(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(t.Context(), q, args...).Scan(&n))
	return n
}

// TestAsyncWriter_RealDB_ABulkMoveIsRecordedWhole: the 50,000 events of a bulk
// move, handed over as fast as one call can, are 50,000 rows and no drop.
func TestAsyncWriter_RealDB_ABulkMoveIsRecordedWhole(t *testing.T) {
	db := testdb.New(t)
	w := audit.NewAsyncWriter(New(db, Config{}))
	const files = 50_000
	for i := range files {
		e := audit.NewEvent("resource_move").WithEventKind(audit.EventTypeResourceMove).WithResult(true, "", 0).
			WithParameters(map[string]any{"resource_id": fmt.Sprintf("res_%d", i), "to_path": "archive"})
		require.NoError(t, w.Log(t.Context(), *e))
	}
	require.NoError(t, w.Flush(t.Context()))
	assert.Zero(t, w.Dropped())
	assert.Equal(t, files, counted(t, db, `SELECT count(DISTINCT parameters->>'resource_id') FROM audit_logs WHERE tool_name = 'resource_move'`))
	assert.Equal(t, files, counted(t, db, `SELECT count(*) FROM audit_logs`))
	require.NoError(t, w.Close(t.Context()))
}

// TestAsyncWriter_RealDB_CutConnectionsLoseNothing: a server that ends the
// writer's connections, as one that restarts does, costs no event and writes
// none twice.
func TestAsyncWriter_RealDB_CutConnectionsLoseNothing(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	other, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	defer func() { _ = other.Close() }()

	w := audit.NewAsyncWriter(New(db, Config{}))
	const events, cuts = 20_000, 20
	cut := 0
	for i := range events {
		if i%(events/cuts) == 0 {
			cut += counted(t, other, `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`)
		}
		require.NoError(t, w.Log(t.Context(), *audit.NewEvent("cut")))
	}
	require.NoError(t, w.Close(t.Context()))
	assert.Positive(t, cut, "no connection was cut, so this showed nothing")
	assert.Zero(t, w.Dropped())
	assert.Equal(t, events, counted(t, other, `SELECT count(*) FROM audit_logs WHERE tool_name = 'cut'`))
}

// TestAuditStore_RealDB_ABatchIsStoredAsEachEventIs: a batch keeps what a single
// write keeps, for every kind of event in it.
func TestAuditStore_RealDB_ABatchIsStoredAsEachEventIs(t *testing.T) {
	db := testdb.New(t)
	store := New(db, Config{})
	at := time.Now().Truncate(time.Microsecond)
	handed := *audit.NewEvent("api_export").WithResult(true, "", 23)
	ended := handed
	ended.WorkEnded, ended.Success, ended.ErrorMessage, ended.DurationMS = true, false, "the upstream closed", 90_000
	again := ended
	again.DurationMS = 91_000
	odd := *audit.NewEvent("manage_resource").WithPurpose("a\x00b").WithParameters(map[string]any{"content": "one\x00two"})
	full := *audit.NewEvent("trino_query")
	full.Timestamp, full.Personas, full.AllowedBy, full.Secrets, full.KeyName = at, []string{"sales", "csr"}, "csr", []string{"crm-token"}, "nightly"

	// The ending comes first, and the whole batch twice: a try whose answer was lost.
	batch := []audit.Event{ended, handed, odd, again, full}
	require.NoError(t, store.LogBatch(t.Context(), batch))
	require.NoError(t, store.LogBatch(t.Context(), batch))
	assert.Equal(t, 3, counted(t, db, `SELECT count(*) FROM audit_logs`))

	read := func(id string) audit.Event {
		got, err := store.Query(t.Context(), audit.QueryFilter{ID: id})
		require.NoError(t, err)
		require.Len(t, got, 1)
		return got[0]
	}
	export := read(handed.ID)
	assert.False(t, export.Success)
	assert.Equal(t, int64(91_000), export.DurationMS)
	assert.Equal(t, "one\uFFFDtwo", read(odd.ID).Parameters["content"])
	assert.Equal(t, "a\uFFFDb", read(odd.ID).Purpose)
	got := read(full.ID)
	assert.True(t, got.Timestamp.Equal(at))
	assert.Equal(t, []string{"sales", "csr"}, got.Personas)
	assert.Equal(t, []string{"crm-token"}, got.Secrets)
	assert.Equal(t, 1, counted(t, db, `SELECT count(*) FROM audit_logs WHERE allowed_by = 'csr'`))
	assert.Equal(t, 2, counted(t, db, `SELECT count(*) FROM audit_logs WHERE allowed_by IS NULL AND signed_in_email IS NULL AND signed_in_subject IS NULL`))
}

// TestAuditStore_RealDB_MoreEventsThanOneStatementHolds: a batch over the
// parameters one statement may have is written in several.
func TestAuditStore_RealDB_MoreEventsThanOneStatementHolds(t *testing.T) {
	db := testdb.New(t)
	events := make([]audit.Event, 2*maxRowsPerInsert+1)
	for i := range events {
		events[i] = *audit.NewEvent("many")
	}
	require.NoError(t, New(db, Config{}).LogBatch(t.Context(), events))
	assert.Equal(t, len(events), counted(t, db, `SELECT count(*) FROM audit_logs`))
}

// TestAsyncWriter_RealDB_ARefusedEventIsLostAlone: PostgreSQL refuses one event
// of a burst, and the others are recorded.
func TestAsyncWriter_RealDB_ARefusedEventIsLostAlone(t *testing.T) {
	db := testdb.New(t)
	w := audit.NewAsyncWriter(New(db, Config{}))
	for i := range 500 {
		e := audit.NewEvent("burst")
		if i == 250 {
			e.ID = strings.Repeat("x", 33) // over the column's 32, and never cut
		}
		require.NoError(t, w.Log(t.Context(), *e))
	}
	require.NoError(t, w.Close(t.Context()))
	assert.Equal(t, int64(1), w.Dropped())
	assert.Equal(t, 499, counted(t, db, `SELECT count(*) FROM audit_logs`))
}
