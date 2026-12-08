package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

// The sweep of throwaway databases a dead script test left behind (#2407).
// Every replica runs it; an advisory lock on the platform's database lets one
// sweep at a time.
const (
	// TestSweepLockKey is the platform-database advisory lock the sweep holds.
	TestSweepLockKey int64 = 4713210601
	// DefaultTestSweepInterval is how often the sweep runs.
	DefaultTestSweepInterval = 10 * time.Minute
	// DefaultTestMaxAge is how old a build or clone is before the sweep
	// drops it: far longer than any test runs.
	DefaultTestMaxAge = time.Hour
)

// The environment the sweep reads, beside the other MCP_PLATFORM_*
// operational knobs.
const (
	EnvTestSweepInterval = "MCP_PLATFORM_APPDB_TEST_SWEEP_INTERVAL"
	EnvTestMaxAge        = "MCP_PLATFORM_APPDB_TEST_MAX_AGE"
)

// testSweepFromEnv reads the sweep's cadence and the age it drops at; an
// unset value takes its default, and one that does not parse is logged and
// takes its default.
func testSweepFromEnv() (interval, maxAge time.Duration) {
	return envDuration(EnvTestSweepInterval, DefaultTestSweepInterval), envDuration(EnvTestMaxAge, DefaultTestMaxAge)
}

func envDuration(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		slog.Warn("appdb: ignoring an unreadable duration; using the default", "variable", name, "default", def.String())
		return def
	}
	return d
}

// StartTestSweep runs the sweep every MCP_PLATFORM_APPDB_TEST_SWEEP_INTERVAL,
// dropping builds and clones older than MCP_PLATFORM_APPDB_TEST_MAX_AGE, until
// the toolkit closes. The first pass runs at once, so a restart clears what
// the process it replaced left. It starts once.
func (t *Toolkit) StartTestSweep(platform *sql.DB) {
	interval, maxAge := testSweepFromEnv()
	t.runTestSweep(platform, interval, maxAge)
}

// runTestSweep is StartTestSweep with its cadence and age given.
func (t *Toolkit) runTestSweep(platform *sql.DB, interval, maxAge time.Duration) {
	if platform == nil {
		return
	}
	t.sweepOnce.Do(func() {
		stop := make(chan struct{})
		t.sweepMu.Lock()
		t.sweepStop = stop
		t.sweepMu.Unlock()
		go bgloop.Run(context.Background(), bgloop.Loop{
			Name: bgloop.NameAppDBTestSweep, Every: interval, Immediate: true, Stop: stop,
			Body: func(ctx context.Context) error { return t.sweepOnceLocked(ctx, platform, maxAge) },
		})
	})
}

// sweepOnceLocked runs one sweep under the lock, or skips when another
// replica holds it.
func (t *Toolkit) sweepOnceLocked(ctx context.Context, platform *sql.DB, maxAge time.Duration) error {
	release, got, err := advisorylock.Try(ctx, platform, advisorylock.ID(TestSweepLockKey))
	if err != nil {
		return fmt.Errorf("appdb: taking the test sweep lock: %w", err)
	}
	if !got {
		return bgloop.ErrSkipped
	}
	defer release()
	n, err := t.SweepTestDatabases(ctx, maxAge)
	bgloop.Purged(ctx, bgloop.NameAppDBTestSweep, int64(n))
	return err
}

// stopSweep ends the sweep, when one runs.
func (t *Toolkit) stopSweep() {
	t.sweepMu.Lock()
	defer t.sweepMu.Unlock()
	if t.sweepStop != nil {
		close(t.sweepStop)
		t.sweepStop = nil
	}
}

// MaxTestLeftovers is how many test databases that could not be removed a
// server may hold before no more are made on it (#2937).
const MaxTestLeftovers = 20

// sweepBudget is how long one sweep tries one server: a server on which every
// drop runs out of time would otherwise hold the sweep for hours.
const sweepBudget = 5 * time.Minute

// removeBudget is how long an administrator's request to remove them now takes.
const removeBudget = time.Minute

// LeftoverDB is a test database that was not removed.
type LeftoverDB struct {
	Name      string    `json:"name" example:"mcpc_1765100000_0123456789abcdef"`
	CreatedAt time.Time `json:"created_at"`
	SizeBytes int64     `json:"size_bytes" example:"8388608"`
	// HalfRemoved is one whose removal began and was interrupted: nothing can
	// connect to it, and its files are still on disk.
	HalfRemoved bool `json:"half_removed"`
}

// TestLeftovers is the test databases a connection's test server still holds.
type TestLeftovers struct {
	// Connection is the one whose server it is: the connection's own, or its
	// test_connection.
	Connection string       `json:"connection" example:"orders-dev"`
	Databases  []LeftoverDB `json:"databases"`
	Limit      int          `json:"limit" example:"20"`
	// Stopped says no test database is made here until some are removed.
	Stopped bool `json:"stopped"`
	// TriedAt and Error are this replica's last attempt to remove them.
	TriedAt *time.Time `json:"tried_at,omitempty"`
	Error   string     `json:"error,omitempty"`
	// EverySeconds is how often it is tried.
	EverySeconds int `json:"every_seconds" example:"600"`
}

// swept is how a server's last sweep went.
type swept struct {
	at  time.Time
	err string
}

// leftoversSQL lists the builds and clones the connection's own user made. The
// size of one that is being dropped may be unreadable, which is no size.
const leftoversSQL = `SELECT d.datname, d.datconnlimit = -2, pg_catalog.pg_database_size(d.oid)
FROM pg_catalog.pg_database d
WHERE d.datname ~ '^mcp[bc]_[0-9]+_[0-9a-f]{16}$' AND pg_catalog.pg_get_userbyid(d.datdba) = current_user
ORDER BY d.datname`

// scratchSQL is leftoversSQL without the sizes, which read every file.
const scratchSQL = `SELECT d.datname, d.datconnlimit = -2
FROM pg_catalog.pg_database d
WHERE d.datname ~ '^mcp[bc]_[0-9]+_[0-9a-f]{16}$' AND pg_catalog.pg_get_userbyid(d.datdba) = current_user
ORDER BY d.datname`

// leftovers is the builds and clones no test is using: those a drop left half
// done, and those created before cutoff.
func (srv *conn) leftovers(ctx context.Context, s session, cutoff time.Time, sizes bool) ([]LeftoverDB, error) {
	stmt := scratchSQL
	if sizes {
		stmt = leftoversSQL
	}
	rows, err := s.Query(ctx, stmt)
	if err != nil {
		return nil, srv.failure(ctx, err)
	}
	defer rows.Close()
	out := []LeftoverDB{}
	for rows.Next() {
		var (
			d    LeftoverDB
			size *int64
		)
		dest := []any{&d.Name, &d.HalfRemoved}
		if sizes {
			dest = append(dest, &size)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, srv.failure(ctx, err)
		}
		if size != nil {
			d.SizeBytes = *size
		}
		if d.HalfRemoved || createdBefore(d.Name, cutoff) {
			d.CreatedAt = createdAt(d.Name)
			out = append(out, d)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, srv.failure(ctx, err)
	}
	return out, nil
}

// room refuses another test database on a server that could not remove the
// ones before it.
func (srv *conn) room(ctx context.Context, s session) error {
	left, err := srv.leftovers(ctx, s, testCutoff(), false)
	if err != nil {
		return err
	}
	if len(left) < MaxTestLeftovers {
		return nil
	}
	return &RefusedError{Code: CodeTestDatabasesLeft, msg: fmt.Sprintf(
		"%s: %s holds %d test databases that could not be removed, and the limit is %d. An administrator can see them in Admin, Connections, %s",
		errPrefix, srv.cfg.ConnectionName, len(left), MaxTestLeftovers, srv.cfg.ConnectionName)}
}

// testCutoff is the time before which no test's database is still in use.
func testCutoff() time.Time {
	_, maxAge := testSweepFromEnv()
	return time.Now().Add(-maxAge)
}

// sweep drops the leftovers on one server, going on past one it cannot drop,
// and says how many it dropped.
func (srv *conn) sweep(ctx context.Context, cutoff time.Time) (dropped int, err error) {
	ctx, cancel := context.WithTimeout(ctx, sweepBudget)
	defer cancel()
	dropped, err = srv.dropLeftovers(ctx, cutoff)
	state := swept{at: time.Now()}
	if err != nil {
		state.err = err.Error()
	}
	srv.lastSweep.Store(&state)
	return dropped, err
}

func (srv *conn) dropLeftovers(ctx context.Context, cutoff time.Time) (dropped int, err error) {
	s, err := srv.session(ctx)
	if err != nil {
		return 0, srv.failure(ctx, err)
	}
	stale, err := srv.leftovers(ctx, s, cutoff, false)
	s.Release()
	if err != nil {
		return 0, err
	}
	var last error
	for _, d := range stale {
		if ctx.Err() != nil {
			break
		}
		if err := srv.drop(ctx, d.Name); err != nil {
			last = srv.failure(ctx, err)
			continue
		}
		dropped++
	}
	left := len(stale) - dropped
	if left == 0 {
		return dropped, nil
	}
	if last == nil {
		last = ctx.Err()
	}
	return dropped, fmt.Errorf("could not remove %d test databases: %w", left, last)
}

// TestLeftovers is the test databases left on connection's test server.
func (t *Toolkit) TestLeftovers(ctx context.Context, connection string) (*TestLeftovers, error) {
	_, srv, err := t.testPair(connection)
	if err != nil {
		return nil, err
	}
	s, err := srv.session(ctx)
	if err != nil {
		return nil, srv.failure(ctx, err)
	}
	defer s.Release()
	dbs, err := srv.leftovers(ctx, s, testCutoff(), true)
	if err != nil {
		return nil, err
	}
	every, _ := testSweepFromEnv()
	out := &TestLeftovers{
		Connection: srv.cfg.ConnectionName, Databases: dbs, Limit: MaxTestLeftovers,
		Stopped: len(dbs) >= MaxTestLeftovers, EverySeconds: int(every.Seconds()),
	}
	if last := srv.lastSweep.Load(); last != nil {
		out.TriedAt, out.Error = &last.at, last.err
	}
	return out, nil
}

// RemoveTestLeftovers tries now what the sweep tries, on connection's test
// server, and says how many it removed. Which databases those are is read from
// the server: nothing a caller sends names one.
func (t *Toolkit) RemoveTestLeftovers(ctx context.Context, connection string) (removed int, err error) {
	_, srv, err := t.testPair(connection)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, removeBudget)
	defer cancel()
	removed, err = srv.sweep(ctx, testCutoff())
	return removed, err
}

// createdAt is when a build or clone's name says it was created.
func createdAt(name string) time.Time {
	m := scratchName.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}
	}
	secs, err := strconv.ParseInt(m[1], decimal, float64Bits)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(secs, 0).UTC()
}
