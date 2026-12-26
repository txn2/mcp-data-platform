//go:build integration

package migrateyield_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/migrateyield"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// crossing is a migration that comes to two tables, and stays with the first
// for a moment.
const crossing = `
ALTER TABLE cross_a ADD COLUMN new INT;
SELECT pg_sleep(0.05);
ALTER TABLE cross_b ADD COLUMN new INT;
CREATE INDEX cross_a_new ON cross_a (new);`

// newCrossing also returns how to read the lock_timeout of the connection.
func newCrossing(t *testing.T, patience time.Duration) (*sql.DB, *migrateyield.Driver, func() string) {
	t.Helper()
	db := testdb.New(t)
	_, err := db.ExecContext(t.Context(), `CREATE TABLE cross_a (id INT); CREATE TABLE cross_b (id INT)`)
	require.NoError(t, err)
	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	driver, err := migrateyield.Open(t.Context(), conn, migrateyield.Files{Driver: filesOf("plain")}, patience)
	require.NoError(t, err)
	t.Cleanup(func() { _ = driver.Close() })
	require.NoError(t, driver.Lock())
	return db, driver, func() (set string) {
		require.NoError(t, conn.QueryRowContext(t.Context(), `SHOW lock_timeout`).Scan(&set))
		return set
	}
}

// A call has the second table and then asks for the first, which the migration
// holds: the call is answered, and the migration is applied after it, once.
func TestAMigrationGivesWayToACall_RealDB(t *testing.T) {
	db, g, timeout := newCrossing(t, time.Minute)
	call, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = call.Rollback() }()
	_, err = call.ExecContext(t.Context(), `SELECT * FROM cross_b`)
	require.NoError(t, err)

	applied := make(chan error, 1)
	go func() { applied <- g.Run(strings.NewReader(crossing)) }()
	require.Eventually(t, func() bool {
		var held bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_locks
			WHERE relation = 'cross_a'::regclass AND mode = 'AccessExclusiveLock' AND granted)`).Scan(&held)
		return err == nil && held
	}, 10*time.Second, time.Millisecond)

	_, err = call.ExecContext(t.Context(), `SELECT * FROM cross_a`)
	require.NoError(t, err, "the call of the running release is never the one that is ended")
	require.NoError(t, call.Commit())
	require.NoError(t, <-applied)

	var columns int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM information_schema.columns
		WHERE table_name IN ('cross_a', 'cross_b') AND column_name = 'new'`).Scan(&columns))
	assert.Equal(t, 2, columns)
	assert.Equal(t, "0", timeout(), "the connection goes back to the pool as it came")
}

// A table that is in use for longer than a migration gives way is waited for.
func TestAMigrationWaitsItsTurnInTheEnd_RealDB(t *testing.T) {
	db, g, timeout := newCrossing(t, 200*time.Millisecond)
	call, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = call.Rollback() }()
	_, err = call.ExecContext(t.Context(), `SELECT * FROM cross_b`)
	require.NoError(t, err)

	applied := make(chan error, 1)
	go func() { applied <- g.Run(strings.NewReader(crossing)) }()
	require.Eventually(t, func() bool {
		var waits bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_stat_activity a USING (pid)
			WHERE l.relation = 'cross_b'::regclass AND NOT l.granted AND clock_timestamp() - a.query_start > interval '1 second')`).Scan(&waits)
		return err == nil && waits
	}, 20*time.Second, 20*time.Millisecond, "past its patience it waits longer")
	require.NoError(t, call.Commit())
	require.NoError(t, <-applied)
	assert.Equal(t, "0", timeout())
}

// While somebody reads a table for long, the calls that use it are answered:
// they wait behind the migration for a few seconds at most.
func TestCallsAreAnsweredBesideALongReader_RealDB(t *testing.T) {
	db, g, timeout := newCrossing(t, time.Millisecond)
	long, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = long.Rollback() }()
	_, err = long.ExecContext(t.Context(), `SELECT * FROM cross_b`)
	require.NoError(t, err)
	applied := make(chan error, 1)
	go func() { applied <- g.Run(strings.NewReader(crossing)) }()

	require.Eventually(t, func() bool {
		var waits bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_stat_activity a USING (pid)
			WHERE l.relation = 'cross_b'::regclass AND NOT l.granted AND clock_timestamp() - a.query_start > interval '1 second')`).Scan(&waits)
		return err == nil && waits
	}, 20*time.Second, 20*time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, `SELECT * FROM cross_b`)
	require.NoError(t, err, "a call has 8 seconds")
	_, err = db.ExecContext(ctx, `SELECT * FROM cross_a`)
	require.NoError(t, err)
	select {
	case err := <-applied:
		t.Fatalf("it ended while the table was read: %v", err)
	default:
	}
	require.NoError(t, long.Commit())
	require.NoError(t, <-applied)
	assert.Equal(t, "0", timeout())
}

// Two servers that open at the same time, before either has the turn: the one
// that waits for it does not hold up an index that the other one builds
// CONCURRENTLY, which waits for every snapshot.
func TestWhoWaitsForTheTurnHoldsNothingUp_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(t.Context(), `CREATE TABLE log (n INT)`)
	require.NoError(t, err)
	open := func() *migrateyield.Driver {
		conn, err := db.Conn(t.Context())
		require.NoError(t, err)
		d, err := migrateyield.Open(t.Context(), conn, migrateyield.Files{Driver: filesOf("plain")}, time.Minute)
		require.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	first, second := open(), open()
	require.NoError(t, first.Lock())
	turn := make(chan error, 1)
	go func() { turn <- second.Lock() }()
	require.Eventually(t, func() bool {
		var asks int
		err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid() AND query LIKE 'SELECT pg\_%advisory\_lock(%'`).Scan(&asks)
		return err == nil && asks > 0
	}, 10*time.Second, 10*time.Millisecond)

	built := make(chan error, 1)
	go func() { built <- first.Run(strings.NewReader(`CREATE INDEX CONCURRENTLY log_n ON log (n)`)) }()
	select {
	case err := <-built:
		require.NoError(t, err)
	case <-time.After(20 * time.Second):
		t.Fatal("the index waits for the server that waits for its turn")
	}
	require.NoError(t, first.Unlock())
	require.NoError(t, <-turn)
	require.NoError(t, second.Unlock())
}

// PostgreSQL notices that the server of a migration vanished, and gives the
// turn to the next.
func TestAVanishedServerIsNoticed_RealDB(t *testing.T) {
	db := testdb.New(t)
	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	d, err := migrateyield.Open(t.Context(), conn, migrateyield.Files{Driver: filesOf("plain")}, time.Minute)
	require.NoError(t, err)
	defer func() { _ = d.Close() }()
	for name, want := range map[string]string{"tcp_keepalives_idle": "30", "tcp_keepalives_interval": "10", "tcp_keepalives_count": "3"} {
		var set string
		require.NoError(t, conn.QueryRowContext(t.Context(), `SHOW `+name).Scan(&set))
		assert.Equal(t, want, set, name)
	}
}

// A migration that is wrong fails at once, as it did.
func TestAWrongMigrationIsNotTriedAgain_RealDB(t *testing.T) {
	_, g, timeout := newCrossing(t, time.Minute)
	begun := time.Now()
	require.ErrorContains(t, g.Run(strings.NewReader(`ALTER TABLE cross_a ADD COLUMN new INT; ALTER TABLE no_such_table ADD COLUMN x INT`)), "undefined_table")
	assert.Less(t, time.Since(begun), 10*time.Second)
	assert.Equal(t, "0", timeout())
	require.NoError(t, g.Run(strings.NewReader(crossing)), "nothing of the wrong one stayed")
}
