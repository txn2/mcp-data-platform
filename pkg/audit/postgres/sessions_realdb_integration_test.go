//go:build integration

package postgres

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

type sessionRow struct {
	User, Email, Persona, Tool, Purpose string
	Calls, Failed                       int
	Start, Last                         time.Time
}

func sessionOf(t *testing.T, db *sql.DB, id, user string) sessionRow {
	t.Helper()
	var r sessionRow
	require.NoError(t, db.QueryRow(`SELECT user_id, user_email, persona, first_tool, purpose, call_count, failure_count, started_at, last_active_at
		FROM audit_sessions WHERE session_id = $1 AND user_id = $2`, id, user).
		Scan(&r.User, &r.Email, &r.Persona, &r.Tool, &r.Purpose, &r.Calls, &r.Failed, &r.Start, &r.Last))
	return r
}

func call(id, session, user, tool, purpose string, at time.Time, ok bool, category string) audit.Event {
	return audit.Event{
		ID: id, Timestamp: at, SessionID: session, UserID: user, UserEmail: user + "@example.com", Persona: "analyst",
		ToolName: tool, Purpose: purpose, Success: ok, ErrorCategory: category,
	}
}

// Calls are written by several servers and arrive in any order: the row says
// what the first one said, whichever was written first, and holds no other
// person's calls.
func TestSessions_KeptAsCallsAreWritten_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 90})
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Millisecond)
	for _, e := range []audit.Event{
		call("e3", "dps_a", "ann", "trino_query", "Second reason", t0.Add(3*time.Second), false, "upstream_4xx"),
		call("e2", "dps_a", "ann", "search", "First reason", t0.Add(2*time.Second), true, ""),
		call("e1", "dps_a", "ann", "platform_info", "", t0.Add(time.Second), true, ""),
		call("e4", "dps_a", "ann", "notify", "", t0.Add(4*time.Second), false, "input_required"),
		call("e5", "dps_a", "ben", "search", "Not hers", t0.Add(5*time.Second), true, ""),
		call("e6", "", "ann", "search", "No session", t0.Add(6*time.Second), true, ""),
	} {
		require.NoError(t, s.Log(ctx, e))
	}
	got := sessionOf(t, db, "dps_a", "ann")
	assert.Equal(t, "platform_info", got.Tool)
	assert.Equal(t, "First reason", got.Purpose)
	assert.Equal(t, 4, got.Calls)
	assert.Equal(t, 1, got.Failed, "a call held for a person is no failure")
	assert.True(t, got.Start.Equal(t0.Add(time.Second)) && got.Last.Equal(t0.Add(4*time.Second)), "%v %v", got.Start, got.Last)
	assert.Equal(t, 1, sessionOf(t, db, "dps_a", "ben").Calls)
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM audit_sessions`).Scan(&n))
	assert.Equal(t, 2, n, "a call with no session makes none")
}

// The calls from before the migration are added once each, however far apart
// their days are and wherever a session crosses the moment of the migration.
func TestSessions_OlderCallsAreAdded_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 90})
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	_, err := db.Exec(`UPDATE audit_sessions_fill SET kept_from = $1, added_from = $1`, now)
	require.NoError(t, err)
	for _, e := range []audit.Event{
		call("o1", "dps_old", "ann", "search", "Long ago", now.AddDate(0, 0, -40), true, ""),
		call("o2", "dps_old", "ann", "search", "Later", now.AddDate(0, 0, -39), false, ""),
		call("x1", "dps_cross", "ann", "read", "Before", now.Add(-time.Second), true, ""),
		call("x2", "dps_cross", "ann", "write", "After", now.Add(time.Second), true, ""),
	} {
		require.NoError(t, s.Log(ctx, e))
	}
	filled, err := s.SessionsFilled(ctx)
	require.NoError(t, err)
	assert.False(t, filled)
	require.NoError(t, s.fillSessionDays(ctx, time.Hour))
	filled, err = s.SessionsFilled(ctx)
	require.NoError(t, err)
	assert.False(t, filled, "it waits for the calls still on their way")
	require.NoError(t, s.fillSessionDays(ctx, -time.Hour))
	require.NoError(t, s.fillSessionDays(ctx, -time.Hour), "a second round adds nothing")
	filled, err = s.SessionsFilled(ctx)
	require.NoError(t, err)
	assert.True(t, filled)

	old := sessionOf(t, db, "dps_old", "ann")
	assert.Equal(t, 2, old.Calls)
	assert.Equal(t, 1, old.Failed)
	assert.Equal(t, "Long ago", old.Purpose)
	cross := sessionOf(t, db, "dps_cross", "ann")
	assert.Equal(t, 2, cross.Calls)
	assert.Equal(t, "Before", cross.Purpose)
	assert.Equal(t, "read", cross.Tool)
}

// A session goes with its last call.
func TestSessions_LeaveWithRetention_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 30})
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO audit_sessions (session_id, user_id, started_at, last_active_at)
		VALUES ('gone', 'ann', NOW() - INTERVAL '40 days', NOW() - INTERVAL '31 days'),
		       ('kept', 'ann', NOW() - INTERVAL '40 days', NOW() - INTERVAL '29 days')`)
	require.NoError(t, err)
	require.NoError(t, s.Cleanup(ctx))
	var left string
	require.NoError(t, db.QueryRow(`SELECT string_agg(session_id, ',') FROM audit_sessions`).Scan(&left))
	assert.Equal(t, "kept", left)
}

// The older calls are added by the running server, not only when asked.
func TestSessions_FilledByTheMaintenance_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 90})
	at := time.Now().UTC().AddDate(0, 0, -3)
	_, err := db.Exec(`UPDATE audit_sessions_fill SET kept_from = NOW() - INTERVAL '2 minutes', added_from = NOW() - INTERVAL '2 minutes'`)
	require.NoError(t, err)
	require.NoError(t, s.Log(context.Background(), call("m1", "dps_m", "ann", "search", "", at, true, "")))
	s.StartCleanupRoutine(time.Hour)
	require.Eventually(t, func() bool {
		filled, err := s.SessionsFilled(context.Background())
		return err == nil && filled
	}, 20*time.Second, 50*time.Millisecond)
	require.NoError(t, s.Close())
	assert.Equal(t, 1, sessionOf(t, db, "dps_m", "ann").Calls)
}

// A call is written when it ends, with the time it began. One that began before
// the migration and is written once its day has been added is counted all the
// same, and one written before that is counted once.
func TestSessions_ACallWrittenAfterItsDayWasAdded_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 90})
	ctx := context.Background()
	kept := time.Now().UTC().Truncate(time.Millisecond)
	_, err := db.Exec(`UPDATE audit_sessions_fill SET kept_from = $1, added_from = $1`, kept)
	require.NoError(t, err)
	require.NoError(t, s.Log(ctx, call("l1", "dps_long", "ann", "search", "", kept.Add(-3*time.Minute), true, "")))
	more, err := s.fillSessionDay(ctx, -time.Hour)
	require.NoError(t, err)
	require.True(t, more)

	require.NoError(t, s.Log(ctx, call("l2", "dps_long", "ann", "api_export", "", kept.Add(-2*time.Minute), true, "")))
	assert.Equal(t, 2, sessionOf(t, db, "dps_long", "ann").Calls, "its day was added already")
	require.NoError(t, s.Log(ctx, call("l3", "dps_long", "ann", "search", "", kept.AddDate(0, 0, -5), true, "")))
	assert.Equal(t, 2, sessionOf(t, db, "dps_long", "ann").Calls, "its day comes later")
	require.NoError(t, s.fillSessionDays(ctx, -time.Hour))
	assert.Equal(t, 3, sessionOf(t, db, "dps_long", "ann").Calls)
	require.NoError(t, s.Log(ctx, call("l4", "dps_long", "ann", "search", "", kept.AddDate(0, 0, -20), true, "")))
	assert.Equal(t, 4, sessionOf(t, db, "dps_long", "ann").Calls, "nothing is added any more")
}

// A call and the day it belongs to do not pass each other: whichever is first,
// the call is counted once.
func TestSessions_ACallWrittenWhileItsDayIsAdded_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 90})
	ctx := context.Background()
	kept := time.Now().UTC().Truncate(time.Millisecond)
	_, err := db.Exec(`UPDATE audit_sessions_fill SET kept_from = $1, added_from = $1`, kept)
	require.NoError(t, err)
	insert := `INSERT INTO audit_logs (id, timestamp, duration_ms, user_id, tool_name, success, session_id, created_date)
		VALUES ($1, $2::timestamptz, 1, 'ann', 'api_export', TRUE, 'dps_pass', $2::timestamptz::date)`

	// The call is not committed yet: its day waits for it.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, insert, "p1", kept.Add(-2*time.Minute))
	require.NoError(t, err)
	require.NoError(t, s.fillSessionDays(ctx, -time.Hour))
	filled, err := s.SessionsFilled(ctx)
	require.NoError(t, err)
	assert.False(t, filled, "no day is added past a call on its way")
	require.NoError(t, tx.Commit())

	// The day is being added: the call waits for it.
	day, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = day.Rollback() }()
	var to time.Time
	require.NoError(t, day.QueryRowContext(ctx, sessionsFillNext, -3600).Scan(&to))
	_, err = day.ExecContext(ctx, sessionsFillDay, kept.AddDate(0, 0, -1), to)
	require.NoError(t, err)
	written := make(chan error, 1)
	go func() {
		_, err := db.ExecContext(ctx, insert, "p2", kept.Add(-time.Minute))
		written <- err
	}()
	require.Eventually(t, func() bool {
		var waits bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database()
			AND wait_event_type = 'Lock' AND query LIKE 'INSERT INTO audit_logs%')`).Scan(&waits)
		return err == nil && waits
	}, 10*time.Second, 5*time.Millisecond)
	_, err = day.ExecContext(ctx, sessionsFillMark, kept.AddDate(0, 0, -1))
	require.NoError(t, err)
	require.NoError(t, day.Commit())
	require.NoError(t, <-written)
	require.NoError(t, s.fillSessionDays(ctx, -time.Hour))
	assert.Equal(t, 2, sessionOf(t, db, "dps_pass", "ann").Calls)
}

// A background export is written when it is handed over and again when its work
// ends: the session counts the call once and as it ended, whichever of the two
// is written first (#3614).
func TestSessions_ABackgroundExportCountsAsItEnded_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db, Config{RetentionDays: 90})
	t0 := time.Now().UTC().Truncate(time.Millisecond)
	handed := func(id string) audit.Event {
		e := call(id, "dps_bg", "ann", "api_export", "", t0, true, "")
		e.DurationMS = 20
		return e
	}
	ended := func(id string, ok bool, category string) audit.Event {
		e := call(id, "dps_bg", "ann", "api_export", "", t0, ok, category)
		e.DurationMS, e.WorkEnded = 90_000, true
		return e
	}
	// Work that failed before the hand-over was written took no longer than it.
	atOnce := ended("at once", false, "upstream_5xx")
	atOnce.DurationMS = 5
	for _, e := range []audit.Event{
		handed("late"), ended("late", false, "upstream_5xx"),
		ended("early", false, "upstream_5xx"), handed("early"),
		handed("fine"), ended("fine", true, ""),
		handed("asked"), ended("asked", false, audit.CategoryInputRequired),
		atOnce, handed("at once"),
	} {
		require.NoError(t, s.Log(t.Context(), e))
	}
	got := sessionOf(t, db, "dps_bg", "ann")
	assert.Equal(t, 5, got.Calls)
	assert.Equal(t, 3, got.Failed)

	// A call of a day that is still to be added is counted with that day.
	_, err := db.Exec(`UPDATE audit_sessions_fill SET kept_from = $1, added_from = $1`, t0.Add(time.Hour))
	require.NoError(t, err)
	require.NoError(t, s.Log(t.Context(), handed("old")))
	require.NoError(t, s.Log(t.Context(), ended("old", false, "upstream_5xx")))
	assert.Equal(t, 3, sessionOf(t, db, "dps_bg", "ann").Failed)
	_, err = db.Exec(`DELETE FROM audit_sessions`)
	require.NoError(t, err)
	require.NoError(t, s.fillSessionDays(t.Context(), -2*time.Hour))
	got = sessionOf(t, db, "dps_bg", "ann")
	assert.Equal(t, 6, got.Calls)
	assert.Equal(t, 4, got.Failed)
}
