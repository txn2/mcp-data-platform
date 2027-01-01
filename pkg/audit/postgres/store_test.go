package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/nojit/nojittest"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

const (
	testYear          = 2025
	testMonth         = 6
	testDurationMS    = 42
	testResponseChars = 512
	testRequestChars  = 128
	testFilterLimit   = 10
	testFilterOffset  = 5
	testPageLimit     = 25
	testPageOffset    = 50
	testCountResult   = 42
	testCountFiltered = 7
)

// selectColumns lists the SELECT column names in scan order.
var selectColumns = []string{
	"id", "timestamp", "duration_ms", "request_id", "session_id",
	"user_id", "user_email", "persona", "tool_name", "toolkit_kind",
	"toolkit_name", "connection", "purpose", "parameters", "success", "error_message", "error_category",
	"response_chars", "request_chars", "content_blocks",
	"transport", "source", "enrichment_applied",
	"enrichment_tokens_full", "enrichment_tokens_dedup",
	"enrichment_mode", "enrichment_match_kind", "authorized",
	"event_kind", "call_site", "handlers", "personas", "allowed_by", "signed_in_email", "signed_in_subject",
	"arguments_not_kept", "api_key", "secrets",
}

const (
	testEnrichTokensFull  = 400
	testEnrichTokensDedup = 35
)

func newTestEvent() audit.Event {
	return audit.Event{
		ID:                    "evt-123",
		Timestamp:             time.Date(testYear, testMonth, 15, 10, 30, 0, 0, time.UTC),
		DurationMS:            testDurationMS,
		RequestID:             "req-456",
		SessionID:             "sess-789",
		UserID:                "user-abc",
		UserEmail:             "test@example.com",
		Persona:               "analyst",
		ToolName:              "trino_query",
		ToolkitKind:           "trino",
		ToolkitName:           "primary",
		Connection:            "default",
		Purpose:               "Checking the warehouse is reachable before the nightly report.",
		Parameters:            map[string]any{"sql": "SELECT 1"},
		Success:               true,
		ErrorMessage:          "",
		ResponseChars:         testResponseChars,
		RequestChars:          testRequestChars,
		ContentBlocks:         2,
		Transport:             "http",
		Source:                "mcp",
		EnrichmentApplied:     true,
		EnrichmentTokensFull:  testEnrichTokensFull,
		EnrichmentTokensDedup: testEnrichTokensDedup,
		EnrichmentMode:        "full",
		Authorized:            true,
		EventKind:             audit.EventTypeMCPToolCall,
	}
}

func TestNew(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	t.Run("custom retention", func(t *testing.T) {
		store := New(db, Config{RetentionDays: 30})
		assert.Equal(t, 30, store.retentionDays)
		assert.Equal(t, db, store.db)
	})

	t.Run("default retention when zero", func(t *testing.T) {
		store := New(db, Config{RetentionDays: 0})
		assert.Equal(t, defaultRetentionDays, store.retentionDays)
	})
}

func TestLog_Success(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()

	paramsJSON, err := json.Marshal(event.Parameters)
	require.NoError(t, err)

	mock.ExpectExec("INSERT INTO audit_logs").WithArgs(
		event.ID,
		event.Timestamp,
		event.DurationMS,
		event.RequestID,
		event.SessionID,
		event.UserID,
		event.UserEmail,
		event.Persona,
		event.ToolName,
		event.ToolkitKind,
		event.ToolkitName,
		event.Connection,
		event.Purpose,
		paramsJSON,
		event.Success,
		event.ErrorMessage, event.ErrorCategory,
		event.Timestamp.Format("2006-01-02"),
		event.ResponseChars,
		event.RequestChars,
		event.ContentBlocks,
		event.Transport,
		event.Source,
		event.EnrichmentApplied,
		event.EnrichmentTokensFull,
		event.EnrichmentTokensDedup,
		event.EnrichmentMode,
		event.EnrichmentMatchKind,
		event.Authorized,
		string(event.EventKind),
		pq.Array(event.CallSite),
		nil, nil, "", "", "", "", false, "", "{}",
	).WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.Log(context.Background(), event)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestLog_NilParameters(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()
	event.Parameters = nil

	mock.ExpectExec("INSERT INTO audit_logs").WithArgs(
		event.ID, event.Timestamp, event.DurationMS,
		event.RequestID, event.SessionID,
		event.UserID, event.UserEmail, event.Persona,
		event.ToolName, event.ToolkitKind, event.ToolkitName,
		event.Connection,
		event.Purpose,
		[]byte("null"),
		event.Success, event.ErrorMessage, event.ErrorCategory,
		event.Timestamp.Format("2006-01-02"),
		event.ResponseChars, event.RequestChars, event.ContentBlocks,
		event.Transport, event.Source, event.EnrichmentApplied,
		event.EnrichmentTokensFull, event.EnrichmentTokensDedup,
		event.EnrichmentMode, event.EnrichmentMatchKind, event.Authorized,
		string(event.EventKind),
		pq.Array(event.CallSite),
		nil, nil, "", "", "", "", false, "", "{}",
	).WillReturnResult(sqlmock.NewResult(0, 1))

	err = store.Log(context.Background(), event)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestLog_DBError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()

	mock.ExpectExec("INSERT INTO audit_logs").
		WillReturnError(errors.New("connection refused"))

	err = store.Log(context.Background(), event)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "inserting audit log")
	assert.Contains(t, err.Error(), "connection refused")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func testEventRows(mock sqlmock.Sqlmock, events ...audit.Event) {
	rows := sqlmock.NewRows(selectColumns)
	for _, event := range events {
		paramsJSON, _ := json.Marshal(event.Parameters)
		rows.AddRow(
			event.ID, event.Timestamp, event.DurationMS,
			event.RequestID, event.SessionID,
			event.UserID, event.UserEmail, event.Persona,
			event.ToolName, event.ToolkitKind, event.ToolkitName,
			event.Connection,
			event.Purpose,
			paramsJSON,
			event.Success, event.ErrorMessage, event.ErrorCategory,
			event.ResponseChars, event.RequestChars, event.ContentBlocks,
			event.Transport, event.Source, event.EnrichmentApplied,
			event.EnrichmentTokensFull, event.EnrichmentTokensDedup,
			event.EnrichmentMode, event.EnrichmentMatchKind, event.Authorized,
			string(event.EventKind),
			nil,
			nil, nil, nil, nil, nil, false, "", "{}",
		)
	}
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
}

func TestQuery_NoFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()
	testEventRows(mock, event)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	assert.NoError(t, err)
	require.Len(t, results, 1)
	assertEventEqual(t, event, results[0])
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_AllFilters(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	startTime := time.Date(testYear, testMonth, 1, 0, 0, 0, 0, time.UTC)
	endTime := time.Date(testYear, testMonth, 30, 23, 59, 59, 0, time.UTC)
	success := true

	filter := audit.QueryFilter{
		StartTime:   &startTime,
		EndTime:     &endTime,
		UserID:      "user-abc",
		SessionID:   "sess-789",
		ToolName:    "trino_query",
		ToolkitKind: "trino",
		EventKind:   "mcp_tool_call",
		Success:     &success,
		Limit:       testFilterLimit,
		Offset:      testFilterOffset,
	}

	event := newTestEvent()
	rows := sqlmock.NewRows(selectColumns)
	paramsJSON, _ := json.Marshal(event.Parameters)
	rows.AddRow(
		event.ID, event.Timestamp, event.DurationMS,
		event.RequestID, event.SessionID,
		event.UserID, event.UserEmail, event.Persona,
		event.ToolName, event.ToolkitKind, event.ToolkitName,
		event.Connection, event.Purpose, paramsJSON,
		event.Success, event.ErrorMessage, event.ErrorCategory,
		event.ResponseChars, event.RequestChars, event.ContentBlocks,
		event.Transport, event.Source, event.EnrichmentApplied,
		event.EnrichmentTokensFull, event.EnrichmentTokensDedup,
		event.EnrichmentMode, event.EnrichmentMatchKind, event.Authorized,
		string(event.EventKind),
		nil,
		nil, nil, nil, nil, nil, false, "", "{}",
	)

	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WithArgs(
		"user-abc",
		"sess-789",
		"trino_query",
		"trino",
		"mcp_tool_call",
		startTime,
		endTime,
		true,
	).WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), filter)
	assert.NoError(t, err)
	require.Len(t, results, 1)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_SessionIDFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	filter := audit.QueryFilter{
		SessionID: "sess-specific",
	}

	rows := sqlmock.NewRows(selectColumns)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WithArgs(
		"sess-specific",
	).WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), filter)
	assert.NoError(t, err)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_EventKindFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	apiEvent := newTestEvent()
	apiEvent.ID = "evt-api"
	apiEvent.ToolName = "api_invoke_endpoint"
	apiEvent.ToolkitKind = "api"
	apiEvent.EventKind = audit.EventTypeAPIGatewayInvoke
	testEventRows(mock, apiEvent)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{
		EventKind: "apigateway_invoke",
	})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, audit.EventTypeAPIGatewayInvoke, results[0].EventKind)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_WithLimitOffset(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	filter := audit.QueryFilter{
		Limit:  testPageLimit,
		Offset: testPageOffset,
	}

	rows := sqlmock.NewRows(selectColumns)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), filter)
	assert.NoError(t, err)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_DBError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").
		WillReturnError(errors.New("db unavailable"))
	mock.ExpectRollback()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	assert.Error(t, err)
	assert.Nil(t, results)
	assert.Contains(t, err.Error(), "reading audit logs")
	assert.Contains(t, err.Error(), "db unavailable")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_ScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"id", "timestamp"}).
		AddRow("evt-1", "not-a-valid-timestamp")
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectRollback()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	assert.Error(t, err)
	assert.Nil(t, results)
	assert.Contains(t, err.Error(), "scanning audit log row")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEach(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	store := New(db, Config{RetentionDays: 90})
	first, second := newTestEvent(), newTestEvent()
	second.ID = "second"

	testEventRows(mock, first, second)
	mock.ExpectCommit()
	var got []string
	require.NoError(t, store.Each(context.Background(), audit.QueryFilter{}, func(e *audit.Event) error {
		got = append(got, e.ID)
		return nil
	}))
	assert.Equal(t, []string{first.ID, "second"}, got)

	testEventRows(mock, first, second)
	mock.ExpectRollback()
	stop := errors.New("the reader left")
	calls := 0
	require.ErrorIs(t, store.Each(context.Background(), audit.QueryFilter{}, func(*audit.Event) error {
		calls++
		return stop
	}), stop)
	assert.Equal(t, 1, calls, "it stops at the first error")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestScanEvent_AllFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()

	paramsJSON, err := json.Marshal(event.Parameters)
	require.NoError(t, err)

	rows := sqlmock.NewRows(selectColumns).AddRow(
		event.ID,
		event.Timestamp,
		event.DurationMS,
		event.RequestID,
		event.SessionID,
		event.UserID,
		event.UserEmail,
		event.Persona,
		event.ToolName,
		event.ToolkitKind,
		event.ToolkitName,
		event.Connection,
		event.Purpose,
		paramsJSON,
		event.Success,
		event.ErrorMessage, event.ErrorCategory,
		event.ResponseChars,
		event.RequestChars,
		event.ContentBlocks,
		event.Transport,
		event.Source,
		event.EnrichmentApplied,
		event.EnrichmentTokensFull,
		event.EnrichmentTokensDedup,
		event.EnrichmentMode,
		event.EnrichmentMatchKind,
		event.Authorized,
		string(event.EventKind),
		"{9:6,31:20}",
		nil, nil, nil, nil, nil, false, "", "{}",
	)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	require.NoError(t, err)
	require.Len(t, results, 1)

	got := results[0]
	event.CallSite = []string{"9:6", "31:20"}
	assertEventEqual(t, event, got)
	assert.Equal(t, []string{"9:6", "31:20"}, got.CallSite, "a script call's call site is read back")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestScanEvent_CorruptParametersJSON verifies that a row whose parameters
// column holds invalid JSON is still returned (with empty Parameters) and that
// the anomaly is logged at WARN: a single corrupt row must not break the whole
// history listing.
func TestScanEvent_CorruptParametersJSON(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(prev)

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()

	rows := sqlmock.NewRows(selectColumns).AddRow(
		event.ID,
		event.Timestamp,
		event.DurationMS,
		event.RequestID,
		event.SessionID,
		event.UserID,
		event.UserEmail,
		event.Persona,
		event.ToolName,
		event.ToolkitKind,
		event.ToolkitName,
		event.Connection,
		event.Purpose,
		[]byte("{not valid json"), // corrupt parameters blob
		event.Success,
		event.ErrorMessage, event.ErrorCategory,
		event.ResponseChars,
		event.RequestChars,
		event.ContentBlocks,
		event.Transport,
		event.Source,
		event.EnrichmentApplied,
		event.EnrichmentTokensFull,
		event.EnrichmentTokensDedup,
		event.EnrichmentMode,
		event.EnrichmentMatchKind,
		event.Authorized,
		string(event.EventKind),
		nil,
		nil, nil, nil, nil, nil, false, "", "{}",
	)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	require.NoError(t, err)
	require.Len(t, results, 1, "corrupt row must still be returned")

	assert.Equal(t, event.ID, results[0].ID)
	assert.Empty(t, results[0].Parameters, "corrupt parameters must yield empty Parameters")
	assert.Contains(t, logs.String(), "corrupt parameters JSON")
	assert.Contains(t, logs.String(), event.ID, "warning must name the event ID")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestCleanup(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		store := New(db, Config{RetentionDays: 30})

		mock.ExpectExec("DELETE FROM audit_logs WHERE timestamp").
			WillReturnResult(sqlmock.NewResult(0, 5))
		mock.ExpectExec("DELETE FROM audit_sessions WHERE last_active_at").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM audit_session_words").
			WillReturnResult(sqlmock.NewResult(0, 1))

		err = store.Cleanup(context.Background())
		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("db error", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		store := New(db, Config{RetentionDays: 30})

		mock.ExpectExec("DELETE FROM audit_logs WHERE timestamp").
			WillReturnError(errors.New("cleanup failed"))

		err = store.Cleanup(context.Background())
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "cleaning up audit logs")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestClose_NilCancel_NoPanic(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{})
	// Close without ever calling StartCleanupRoutine — must not panic.
	assert.NoError(t, store.Close())
}

// expectLockAcquireSuccess queues sqlmock expectations for one successful
// maintenance lock cycle: pg_try_advisory_lock returns true, then the
// caller's work runs, then pg_advisory_unlock fires.
func expectLockAcquireSuccess(mock sqlmock.Sqlmock) {
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT pg_try_advisory_lock").
		WillReturnRows(sqlmock.NewRows([]string{"pg_try_advisory_lock"}).AddRow(true))
	mock.ExpectCommit()
}

func expectLockRelease(mock sqlmock.Sqlmock) {
	mock.ExpectExec("SELECT pg_advisory_unlock").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

// expectMaintenanceTick queues sqlmock expectations for one maintenance tick:
// advisory lock acquired, EnsureMonthlyPartitions creates partitionsAheadDefault
// months, Cleanup runs one DELETE, DropExpiredPartitions lists partitions (no
// rows), advisory lock released. The `ticks` parameter queues that many ticks
// for tests that allow the goroutine to fire more than once before Close.
func expectMaintenanceTick(mock sqlmock.Sqlmock, ticks int) {
	for range ticks {
		expectLockAcquireSuccess(mock)
		for range partitionsAheadDefault {
			mock.ExpectExec("CREATE TABLE IF NOT EXISTS audit_logs_").
				WillReturnResult(sqlmock.NewResult(0, 0))
		}
		mock.ExpectExec("DELETE FROM audit_logs").
			WillReturnResult(sqlmock.NewResult(0, 0))
		nojittest.Opens(mock)
		mock.ExpectQuery("SELECT c.relname").
			WillReturnRows(sqlmock.NewRows([]string{"relname"}))
		mock.ExpectCommit()
		expectLockRelease(mock)
	}
}

// expectEagerStartup queues the lock+ensure+unlock pattern that
// StartCleanupRoutine runs once before its first tick.
func expectEagerStartup(mock sqlmock.Sqlmock) {
	expectLockAcquireSuccess(mock)
	for range partitionsAheadDefault {
		mock.ExpectExec("CREATE TABLE IF NOT EXISTS audit_logs_").
			WillReturnResult(sqlmock.NewResult(0, 0))
	}
	expectLockRelease(mock)
}

func TestClose_StopsCleanupRoutine(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 7})

	mock.MatchExpectationsInOrder(false)
	expectEagerStartup(mock)
	expectMaintenanceTick(mock, 4)

	store.StartCleanupRoutine(10 * time.Millisecond)
	time.Sleep(50 * time.Millisecond)

	assert.NoError(t, store.Close())
}

func TestStartCleanupRoutine(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 7})

	mock.MatchExpectationsInOrder(false)
	expectEagerStartup(mock)
	expectMaintenanceTick(mock, 4)

	store.StartCleanupRoutine(10 * time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.NoError(t, store.Close())
}

// TestRunMaintenanceTick_SkipsWhenLockContended verifies the multi-replica
// safety invariant: if another pod already holds the advisory lock,
// pg_try_advisory_lock returns false and the tick exits without issuing any
// of the partition or DELETE queries. The mock would fail if any of those
// queries were attempted because they are not queued here.
func TestRunMaintenanceTick_SkipsWhenLockContended(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 7})

	mock.ExpectQuery("SELECT pg_try_advisory_lock").
		WillReturnRows(sqlmock.NewRows([]string{"pg_try_advisory_lock"}).AddRow(false))

	err = store.runMaintenanceTick(context.Background())
	assert.ErrorIs(t, err, bgloop.ErrSkipped, "a held lock is counted as a skip, not as silence (#1897)")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestRunMaintenanceTick_LockAcquireError verifies that a DB error during
// the lock acquire query is logged and skips the tick rather than panicking
// or running maintenance with an undefined lock state.
func TestRunMaintenanceTick_LockAcquireError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 7})

	mock.ExpectQuery("SELECT pg_try_advisory_lock").
		WillReturnError(errors.New("connection reset"))

	_ = store.runMaintenanceTick(context.Background())
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestApplyAuditFilter(t *testing.T) {
	startTime := time.Date(testYear, testMonth, 1, 0, 0, 0, 0, time.UTC)
	endTime := time.Date(testYear, testMonth, 30, 23, 59, 59, 0, time.UTC)
	success := true

	tests := []struct {
		name         string
		filter       audit.QueryFilter
		wantArgCount int
		wantContains []string
	}{
		{
			name:         "empty filter",
			filter:       audit.QueryFilter{},
			wantArgCount: 0,
		},
		{
			name:         "id only",
			filter:       audit.QueryFilter{ID: "evt-1"},
			wantArgCount: 1,
			wantContains: []string{"id = $1"},
		},
		{
			name:         "start_time only",
			filter:       audit.QueryFilter{StartTime: &startTime},
			wantArgCount: 1,
			wantContains: []string{"timestamp >= $1"},
		},
		{
			name:         "end_time only",
			filter:       audit.QueryFilter{EndTime: &endTime},
			wantArgCount: 1,
			wantContains: []string{"timestamp <= $1"},
		},
		{
			name:         "user_id only",
			filter:       audit.QueryFilter{UserID: "user-1"},
			wantArgCount: 1,
			wantContains: []string{"user_id = $1"},
		},
		{
			name:         "session_id only",
			filter:       audit.QueryFilter{SessionID: "sess-1"},
			wantArgCount: 1,
			wantContains: []string{"session_id = $1"},
		},
		{
			name:         "tool_name only",
			filter:       audit.QueryFilter{ToolName: "trino_query"},
			wantArgCount: 1,
			wantContains: []string{"tool_name = $1"},
		},
		{
			name:         "toolkit_kind only",
			filter:       audit.QueryFilter{ToolkitKind: "trino"},
			wantArgCount: 1,
			wantContains: []string{"toolkit_kind = $1"},
		},
		{
			name:         "source only",
			filter:       audit.QueryFilter{Source: "mcp"},
			wantArgCount: 1,
			wantContains: []string{"source = $1"},
		},
		{
			name:         "success only",
			filter:       audit.QueryFilter{Success: &success},
			wantArgCount: 1,
			wantContains: []string{"success = $1"},
		},
		{
			name:         "search only",
			filter:       audit.QueryFilter{Search: "trino"},
			wantArgCount: 7,
			wantContains: []string{"ILIKE"},
		},
		{
			name: "all filters",
			filter: audit.QueryFilter{
				ID:          "evt-1",
				StartTime:   &startTime,
				EndTime:     &endTime,
				UserID:      "user-1",
				SessionID:   "sess-1",
				ToolName:    "trino_query",
				ToolkitKind: "trino",
				Source:      "mcp",
				Success:     &success,
			},
			wantArgCount: 9,
			// Substring assertions: ordering of WHERE clauses is not
			// part of the contract (it does not affect SQL semantics),
			// so this verifies that each predicate is present without
			// pinning placeholder positions.
			wantContains: []string{
				"id =",
				"timestamp >=",
				"timestamp <=",
				"user_id =",
				"session_id =",
				"tool_name =",
				"toolkit_kind =",
				"source =",
				"success =",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			qb := applyAuditFilter(psq.Select("*").From("audit_logs"), tc.filter)
			query, args, err := qb.ToSql()
			require.NoError(t, err)
			assert.Len(t, args, tc.wantArgCount)
			for _, s := range tc.wantContains {
				assert.Contains(t, query, s)
			}
		})
	}
}

func TestQuery_MultipleRows(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	event1 := newTestEvent()
	event1.ID = "evt-1"
	event1.ToolName = "trino_query"

	event2 := newTestEvent()
	event2.ID = "evt-2"
	event2.ToolName = "search"

	rows := sqlmock.NewRows(selectColumns)
	for _, ev := range []audit.Event{event1, event2} {
		p, _ := json.Marshal(ev.Parameters)
		rows.AddRow(
			ev.ID, ev.Timestamp, ev.DurationMS,
			ev.RequestID, ev.SessionID,
			ev.UserID, ev.UserEmail, ev.Persona,
			ev.ToolName, ev.ToolkitKind, ev.ToolkitName,
			ev.Connection, ev.Purpose, p,
			ev.Success, ev.ErrorMessage, ev.ErrorCategory,
			ev.ResponseChars, ev.RequestChars, ev.ContentBlocks,
			ev.Transport, ev.Source, ev.EnrichmentApplied,
			ev.EnrichmentTokensFull, ev.EnrichmentTokensDedup,
			ev.EnrichmentMode, ev.EnrichmentMatchKind, ev.Authorized,
			string(ev.EventKind),
			nil,
			nil, nil, nil, nil, nil, false, "", "{}",
		)
	}
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	assert.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "evt-1", results[0].ID)
	assert.Equal(t, "evt-2", results[1].ID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_EmptyParameters(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()
	event.Parameters = nil

	rows := sqlmock.NewRows(selectColumns).AddRow(
		event.ID, event.Timestamp, event.DurationMS,
		event.RequestID, event.SessionID,
		event.UserID, event.UserEmail, event.Persona,
		event.ToolName, event.ToolkitKind, event.ToolkitName,
		event.Connection,
		event.Purpose,
		[]byte{},
		event.Success, event.ErrorMessage, event.ErrorCategory,
		event.ResponseChars, event.RequestChars, event.ContentBlocks,
		event.Transport, event.Source, event.EnrichmentApplied,
		event.EnrichmentTokensFull, event.EnrichmentTokensDedup,
		event.EnrichmentMode, event.EnrichmentMatchKind, event.Authorized,
		string(event.EventKind),
		nil,
		nil, nil, nil, nil, nil, false, "", "{}",
	)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Nil(t, results[0].Parameters)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestCount_NoFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"count"}).AddRow(testCountResult)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(rows)
	mock.ExpectCommit()

	count, err := store.Count(context.Background(), audit.QueryFilter{})
	assert.NoError(t, err)
	assert.Equal(t, testCountResult, count)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestCount_WithFilters(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	success := true
	filter := audit.QueryFilter{
		UserID:  "user-abc",
		Success: &success,
	}

	rows := sqlmock.NewRows([]string{"count"}).AddRow(testCountFiltered)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT COUNT").WithArgs("user-abc", true).WillReturnRows(rows)
	mock.ExpectCommit()

	count, err := store.Count(context.Background(), filter)
	assert.NoError(t, err)
	assert.Equal(t, testCountFiltered, count)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestCount_DBError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT COUNT").
		WillReturnError(errors.New("count failed"))
	mock.ExpectRollback()

	count, err := store.Count(context.Background(), audit.QueryFilter{})
	assert.Error(t, err)
	assert.Equal(t, 0, count)
	assert.Contains(t, err.Error(), "counting audit logs")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_IDFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	event := newTestEvent()
	event.ID = "evt-specific"

	rows := sqlmock.NewRows(selectColumns)
	paramsJSON, _ := json.Marshal(event.Parameters)
	rows.AddRow(
		event.ID, event.Timestamp, event.DurationMS,
		event.RequestID, event.SessionID,
		event.UserID, event.UserEmail, event.Persona,
		event.ToolName, event.ToolkitKind, event.ToolkitName,
		event.Connection, event.Purpose, paramsJSON,
		event.Success, event.ErrorMessage, event.ErrorCategory,
		event.ResponseChars, event.RequestChars, event.ContentBlocks,
		event.Transport, event.Source, event.EnrichmentApplied,
		event.EnrichmentTokensFull, event.EnrichmentTokensDedup,
		event.EnrichmentMode, event.EnrichmentMatchKind, event.Authorized,
		string(event.EventKind),
		nil,
		nil, nil, nil, nil, nil, false, "", "{}",
	)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WithArgs("evt-specific").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{ID: "evt-specific"})
	assert.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "evt-specific", results[0].ID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestExecuteQuery_CapsCapacity(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	// Use an excessive limit that would cause a huge allocation without the cap.
	filter := audit.QueryFilter{
		Limit: maxQueryCapacity * 2,
	}

	rows := sqlmock.NewRows(selectColumns)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), filter)
	assert.NoError(t, err)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_SortBy(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows(selectColumns)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs ORDER BY duration_ms ASC").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{
		SortBy:    "duration_ms",
		SortOrder: audit.SortAsc,
	})
	assert.NoError(t, err)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestQuery_SortByInvalidColumn(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	// Invalid sort column falls back to timestamp, order still applied
	rows := sqlmock.NewRows(selectColumns)
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs ORDER BY timestamp ASC").WillReturnRows(rows)
	mock.ExpectCommit()

	results, err := store.Query(context.Background(), audit.QueryFilter{
		SortBy:    "password",
		SortOrder: audit.SortAsc,
	})
	assert.NoError(t, err)
	assert.Empty(t, results)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinct_Success(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"user_id"}).
		AddRow("alice@acme.com").
		AddRow("bob@acme.com")
	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS \(\(SELECT user_id FROM audit_logs WHERE user_id IS NOT NULL`).WillReturnRows(rows)
	mock.ExpectCommit()

	values, err := store.Distinct(context.Background(), "user_id", nil, nil)
	assert.NoError(t, err)
	assert.Equal(t, []string{"alice@acme.com", "bob@acme.com"}, values)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinct_WithTimeRange(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	startTime := time.Date(testYear, testMonth, 1, 0, 0, 0, 0, time.UTC)
	endTime := time.Date(testYear, testMonth, 30, 23, 59, 59, 0, time.UTC)

	rows := sqlmock.NewRows([]string{"tool_name"}).AddRow("trino_query")
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT DISTINCT tool_name FROM audit_logs").
		WithArgs(startTime, endTime).
		WillReturnRows(rows)
	mock.ExpectCommit()

	values, err := store.Distinct(context.Background(), "tool_name", &startTime, &endTime)
	assert.NoError(t, err)
	assert.Equal(t, []string{"trino_query"}, values)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinct_ToolkitKindAllowed(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"toolkit_kind"}).
		AddRow("api").
		AddRow("trino")
	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS \(\(SELECT toolkit_kind FROM audit_logs WHERE toolkit_kind IS NOT NULL`).WillReturnRows(rows)
	mock.ExpectCommit()

	values, err := store.Distinct(context.Background(), "toolkit_kind", nil, nil)
	assert.NoError(t, err)
	assert.Equal(t, []string{"api", "trino"}, values)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinct_SourceAllowed(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"source"}).AddRow("mcp")
	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS \(\(SELECT source FROM audit_logs WHERE source IS NOT NULL`).WillReturnRows(rows)
	mock.ExpectCommit()

	values, err := store.Distinct(context.Background(), "source", nil, nil)
	assert.NoError(t, err)
	assert.Equal(t, []string{"mcp"}, values)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinct_InvalidColumn(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	values, err := store.Distinct(context.Background(), "password", nil, nil)
	assert.Error(t, err)
	assert.Nil(t, values)
	assert.Contains(t, err.Error(), "distinct not supported")
}

func TestDistinct_DBError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS \(\(SELECT user_id FROM audit_logs WHERE user_id IS NOT NULL`).
		WillReturnError(errors.New("db down"))
	mock.ExpectRollback()

	values, err := store.Distinct(context.Background(), "user_id", nil, nil)
	assert.Error(t, err)
	assert.Nil(t, values)
	assert.Contains(t, err.Error(), "querying distinct user_id")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinct_EmptyResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"user_id"})
	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS \(\(SELECT user_id FROM audit_logs WHERE user_id IS NOT NULL`).WillReturnRows(rows)
	mock.ExpectCommit()

	values, err := store.Distinct(context.Background(), "user_id", nil, nil)
	assert.NoError(t, err)
	assert.Nil(t, values)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinctPairs_Success(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"user_id", "user_email"}).
		AddRow("uid-1", "alice@acme.com").
		AddRow("uid-2", "bob@acme.com")
	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS .* CROSS JOIN LATERAL \(SELECT a.user_email FROM audit_logs a`).
		WillReturnRows(rows)
	mock.ExpectCommit()

	result, err := store.DistinctPairs(context.Background(), "user_id", "user_email", nil, nil)
	assert.NoError(t, err)
	assert.Equal(t, map[string]string{"uid-1": "alice@acme.com", "uid-2": "bob@acme.com"}, result)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinctPairs_WithTimeRange(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})
	startTime := time.Date(testYear, testMonth, 1, 0, 0, 0, 0, time.UTC)
	endTime := time.Date(testYear, testMonth, 30, 23, 59, 59, 0, time.UTC)

	rows := sqlmock.NewRows([]string{"user_id", "user_email"}).
		AddRow("uid-1", "alice@acme.com")
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT DISTINCT user_id, user_email FROM audit_logs").
		WithArgs("", startTime, endTime).
		WillReturnRows(rows)
	mock.ExpectCommit()

	result, err := store.DistinctPairs(context.Background(), "user_id", "user_email", &startTime, &endTime)
	assert.NoError(t, err)
	assert.Equal(t, map[string]string{"uid-1": "alice@acme.com"}, result)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinctPairs_InvalidColumn(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	result, err := store.DistinctPairs(context.Background(), "password", "user_email", nil, nil)
	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "distinct pairs not supported")
}

func TestDistinctPairs_DBError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS .* CROSS JOIN LATERAL \(SELECT a.user_email FROM audit_logs a`).
		WillReturnError(errors.New("db down"))
	mock.ExpectRollback()

	result, err := store.DistinctPairs(context.Background(), "user_id", "user_email", nil, nil)
	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "querying distinct pairs")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDistinctPairs_EmptyResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	rows := sqlmock.NewRows([]string{"user_id", "user_email"})
	nojittest.Opens(mock)
	mock.ExpectQuery(`WITH RECURSIVE v\(val\) AS .* CROSS JOIN LATERAL \(SELECT a.user_email FROM audit_logs a`).
		WillReturnRows(rows)
	mock.ExpectCommit()

	result, err := store.DistinctPairs(context.Background(), "user_id", "user_email", nil, nil)
	assert.NoError(t, err)
	assert.Empty(t, result)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEnsureMonthlyPartitions_CreatesUpcomingMonths(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	// Two months ahead: two CREATE statements, in chronological order. The
	// regex anchors on the prefix so partition naming drift would fail the
	// test before it reaches a live database.
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS audit_logs_\d{4}_\d{2} PARTITION OF audit_logs FOR VALUES FROM`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS audit_logs_\d{4}_\d{2} PARTITION OF audit_logs FOR VALUES FROM`).
		WillReturnResult(sqlmock.NewResult(0, 0))

	require.NoError(t, store.EnsureMonthlyPartitions(context.Background(), 2))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEnsureMonthlyPartitions_ZeroOrNegativeNoop(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	// No ExpectExec: requesting zero (or negative) months ahead must issue
	// zero SQL statements.
	assert.NoError(t, store.EnsureMonthlyPartitions(context.Background(), 0))
	assert.NoError(t, store.EnsureMonthlyPartitions(context.Background(), -1))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEnsureMonthlyPartitions_PropagatesDBError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 90})

	mock.ExpectExec("CREATE TABLE IF NOT EXISTS audit_logs_").
		WillReturnError(errors.New("permission denied"))

	err = store.EnsureMonthlyPartitions(context.Background(), 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ensuring partition")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDropExpiredPartitions_DropsOnlyExpiredNamedPartitions(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 30})

	// Two named partitions: one fully expired (Jan 2025), one current (use
	// next month so end date is in the future and cannot be expired). Plus
	// the default partition, which must never be dropped.
	next := time.Now().UTC().AddDate(0, 1, 0)
	currentName := partitionPrefix + next.Format(partitionDateFormat)

	rows := sqlmock.NewRows([]string{"relname"}).
		AddRow("audit_logs_default").
		AddRow("audit_logs_2025_01").
		AddRow(currentName)
	mock.ExpectQuery("SELECT c.relname").WillReturnRows(rows)

	// Only the 2025_01 partition is dropped. The default and the future
	// partition must not be touched.
	mock.ExpectExec("DROP TABLE IF EXISTS audit_logs_2025_01").
		WillReturnResult(sqlmock.NewResult(0, 0))

	require.NoError(t, store.DropExpiredPartitions(context.Background(), 30))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDropExpiredPartitions_ZeroRetentionNoop(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 0})

	// No SELECT, no DROP: retentionDays <= 0 must short-circuit.
	assert.NoError(t, store.DropExpiredPartitions(context.Background(), 0))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDropExpiredPartitions_SkipsUnknownPartitionNames(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 30})

	rows := sqlmock.NewRows([]string{"relname"}).
		AddRow("audit_logs_default").
		AddRow("audit_logs_garbage").
		AddRow("audit_logs_2099_99") // invalid month
	mock.ExpectQuery("SELECT c.relname").WillReturnRows(rows)

	// No DROP TABLE expected: every row should be filtered out.
	require.NoError(t, store.DropExpiredPartitions(context.Background(), 30))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDropExpiredPartitions_ListError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{RetentionDays: 30})

	mock.ExpectQuery("SELECT c.relname").
		WillReturnError(errors.New("pg_class unavailable"))

	err = store.DropExpiredPartitions(context.Background(), 30)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "listing audit_logs partitions")
}

func TestParseMonthlyPartitionEnd(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantOK   bool
		wantYear int
		wantMo   time.Month
	}{
		{"valid mid-year", "audit_logs_2026_05", true, 2026, time.June}, // end exclusive
		{"valid december rolls over", "audit_logs_2026_12", true, 2027, time.January},
		{"default partition", "audit_logs_default", false, 0, 0},
		{"missing prefix", "foo_2026_05", false, 0, 0},
		{"non-numeric year", "audit_logs_abcd_05", false, 0, 0},
		{"month out of range", "audit_logs_2026_13", false, 0, 0},
		{"month zero", "audit_logs_2026_00", false, 0, 0},
		{"too few parts", "audit_logs_2026", false, 0, 0},
		{"too many parts", "audit_logs_2026_05_01", false, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			end, ok := parseMonthlyPartitionEnd(tc.input)
			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.Equal(t, tc.wantYear, end.Year())
				assert.Equal(t, tc.wantMo, end.Month())
			}
		})
	}
}

func TestInterfaceCompliance(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store := New(db, Config{})
	var _ audit.Logger = store
}

func assertEventEqual(t *testing.T, expected, got audit.Event) {
	t.Helper()
	assert.Equal(t, expected.ID, got.ID)
	assert.Equal(t, expected.Timestamp.UTC(), got.Timestamp.UTC())
	assert.Equal(t, expected.DurationMS, got.DurationMS)
	assert.Equal(t, expected.RequestID, got.RequestID)
	assert.Equal(t, expected.SessionID, got.SessionID)
	assert.Equal(t, expected.UserID, got.UserID)
	assert.Equal(t, expected.UserEmail, got.UserEmail)
	assert.Equal(t, expected.Persona, got.Persona)
	assert.Equal(t, expected.ToolName, got.ToolName)
	assert.Equal(t, expected.ToolkitKind, got.ToolkitKind)
	assert.Equal(t, expected.ToolkitName, got.ToolkitName)
	assert.Equal(t, expected.Connection, got.Connection)
	assert.Equal(t, expected.Parameters, got.Parameters)
	assert.Equal(t, expected.Success, got.Success)
	assert.Equal(t, expected.ErrorMessage, got.ErrorMessage)
	assert.Equal(t, expected.ResponseChars, got.ResponseChars)
	assert.Equal(t, expected.RequestChars, got.RequestChars)
	assert.Equal(t, expected.ContentBlocks, got.ContentBlocks)
	assert.Equal(t, expected.Transport, got.Transport)
	assert.Equal(t, expected.Source, got.Source)
	assert.Equal(t, expected.EnrichmentApplied, got.EnrichmentApplied)
	assert.Equal(t, expected.EnrichmentTokensFull, got.EnrichmentTokensFull)
	assert.Equal(t, expected.EnrichmentTokensDedup, got.EnrichmentTokensDedup)
	assert.Equal(t, expected.EnrichmentMode, got.EnrichmentMode)
	assert.Equal(t, expected.Authorized, got.Authorized)
	assert.Equal(t, expected.EventKind, got.EventKind)
}

// A caller holding several personas, signed in through an alias, is written
// with every persona held, the one that allowed the call and what signed in
// (#2882, #2883), and read back with them.
func TestLogAndQuery_PersonasAndAlias(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	store := New(db, Config{RetentionDays: 90})
	event := newTestEvent()
	event.Persona = "sales"
	event.Personas = []string{"sales", "csr"}
	event.AllowedBy = "csr"
	event.SignedInEmail = "dana.reyes@example.com"
	event.SignedInSubject = "sub-alias"
	event.ArgumentsNotKept = true
	event.KeyName, event.Secrets = "nightly", []string{"crm-token"}

	mock.ExpectExec("INSERT INTO audit_logs").WithArgs(
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		sqlmock.AnyArg(), "sales", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		sqlmock.AnyArg(), sqlmock.AnyArg(),
		pq.Array([]string{"sales", "csr"}), "csr", "dana.reyes@example.com", "sub-alias", "", true,
		"nightly", pq.Array([]string{"crm-token"}),
	).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, store.Log(context.Background(), event))

	paramsJSON, _ := json.Marshal(event.Parameters)
	rows := sqlmock.NewRows(selectColumns).AddRow(
		event.ID, event.Timestamp, event.DurationMS, event.RequestID, event.SessionID,
		event.UserID, event.UserEmail, event.Persona, event.ToolName, event.ToolkitKind, event.ToolkitName,
		event.Connection, event.Purpose, paramsJSON, event.Success, event.ErrorMessage, event.ErrorCategory,
		event.ResponseChars, event.RequestChars, event.ContentBlocks, event.Transport, event.Source,
		event.EnrichmentApplied, event.EnrichmentTokensFull, event.EnrichmentTokensDedup,
		event.EnrichmentMode, event.EnrichmentMatchKind, event.Authorized, string(event.EventKind), nil, nil,
		"{sales,csr}", "csr", "dana.reyes@example.com", "sub-alias", true, "nightly", "{crm-token}")
	nojittest.Opens(mock)
	mock.ExpectQuery("SELECT .+ FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()
	got, err := store.Query(context.Background(), audit.QueryFilter{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, []string{"sales", "csr"}, got[0].Personas)
	assert.Equal(t, "csr", got[0].AllowedBy)
	assert.Equal(t, "dana.reyes@example.com", got[0].SignedInEmail)
	assert.Equal(t, "sub-alias", got[0].SignedInSubject)
	assert.True(t, got[0].ArgumentsNotKept)
	assert.Equal(t, "nightly", got[0].KeyName)
	assert.Equal(t, []string{"crm-token"}, got[0].Secrets)
	require.NoError(t, mock.ExpectationsWereMet())
}
