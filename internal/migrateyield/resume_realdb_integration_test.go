//go:build integration

package migrateyield_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/migrateyield"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// sets are the migrations of the tests, by name, so that a process of its own
// runs the same ones.
var sets = map[string]map[string]string{
	"plain": {"1_a.up.sql": `SELECT 1`},
	// The second one takes long, and changes rows and the schema.
	"long": {
		"1_log.up.sql":    `CREATE TABLE log (n INT)`,
		"2_long.up.sql":   `INSERT INTO log VALUES (2); SELECT pg_sleep(2); ALTER TABLE log ADD COLUMN two INT -- the end`,
		"3_last.up.sql":   `INSERT INTO log VALUES (3); CREATE TABLE last (n INT)`,
		"2_long.down.sql": `ALTER TABLE log DROP COLUMN two; DELETE FROM log WHERE n = 2`,
		"3_last.down.sql": `DROP TABLE last; SELECT pg_sleep(2); DELETE FROM log WHERE n = 3`,
	},
	"wrong": {
		"1_log.up.sql":     `CREATE TABLE log (n INT)`,
		"2_wrong.up.sql":   `INSERT INTO log VALUES (2); ALTER TABLE missing ADD COLUMN two INT`,
		"2_wrong.down.sql": `ALTER TABLE missing DROP COLUMN two`,
	},
	"repaired": {
		"1_log.up.sql":   `CREATE TABLE log (n INT)`,
		"2_wrong.up.sql": `INSERT INTO log VALUES (2); ALTER TABLE log ADD COLUMN two INT`,
	},
	"index": {
		"1_log.up.sql":   `CREATE TABLE log (n INT)`,
		"2_index.up.sql": `CREATE INDEX CONCURRENTLY IF NOT EXISTS log_n ON log (n)`,
		"3_last.up.sql":  `INSERT INTO log VALUES (3)`,
	},
	// The third is of a release that keeps notes, and changes rows only.
	"later": {
		"1_log.up.sql":  `CREATE TABLE log (n INT)`,
		"2_two.up.sql":  `CREATE TABLE two (n INT)`,
		"3_rows.up.sql": `INSERT INTO log SELECT n FROM missing`,
	},
	"value": {
		"1_a.up.sql": "CREATE TABLE a (v TEXT CONSTRAINT short CHECK (length(v) < 5));\nINSERT INTO a VALUES ('the-secret')",
	},
	"cast": {"1_a.up.sql": `SELECT 'the-secret'::int`},
	"rows": {
		"1_log.up.sql":  `CREATE TABLE log (n INT)`,
		"2_rows.up.sql": `INSERT INTO log VALUES (2)`,
	},
}

func filesOf(set string) source.Driver {
	files := fstest.MapFS{}
	for name, content := range sets[set] {
		files[name] = &fstest.MapFile{Data: []byte(content)}
	}
	out, err := iofs.New(files, ".")
	if err != nil {
		panic(err)
	}
	return out
}

// server is what starts and migrates: "now", or "before", a release that marks
// versions as the library does.
func server(kind, dsn, set string, dataOnly map[uint]bool, do func(*migrate.Migrate) error) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	files, driver := filesOf(set), database.Driver(nil)
	if kind == "now" {
		driver, err = migrateyield.Open(context.Background(), conn, migrateyield.Files{Driver: files, DataOnly: dataOnly, LastWithoutNote: 2}, time.Second)
	} else {
		driver, err = postgres.WithConnection(context.Background(), conn, &postgres.Config{})
	}
	if err != nil {
		return err
	}
	m, err := migrate.NewWithInstance("iofs", files, "postgres", driver)
	if err != nil {
		return err
	}
	m.LockTimeout = migrateyield.TurnWait
	defer func() { _, _ = m.Close() }()
	if err := do(m); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

func up(m *migrate.Migrate) error { return m.Up() }

const childEnv = "MIGRATEYIELD_CHILD"

// TestMain is the server that a test kills when childEnv says which.
func TestMain(m *testing.M) {
	child := strings.SplitN(os.Getenv(childEnv), " ", 4)
	if len(child) < 4 {
		os.Exit(m.Run())
	}
	do := up
	if child[1] == "down" {
		do = func(m *migrate.Migrate) error { return m.Steps(-1) }
	}
	if err := server(child[0], child[3], child[2], nil, do); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func child(t *testing.T, kind, way, set, dsn string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), childEnv+"="+strings.Join([]string{kind, way, set, dsn}, " "))
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd
}

var made atomic.Int64

// onEveryServer runs fn on an empty database of each PostgreSQL the gate has:
// the platform's own, and those of the application databases.
func onEveryServer(t *testing.T, fn func(t *testing.T, db *sql.DB, dsn string)) {
	t.Helper()
	t.Run("own", func(t *testing.T) {
		db, dsn := testdb.NewWithDSN(t)
		_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
		require.NoError(t, err)
		fn(t, db, dsn)
	})
	for i, dsn := range strings.Fields(os.Getenv(testdb.EnvAppDBTargets)) {
		t.Run(fmt.Sprintf("other%d", i), func(t *testing.T) {
			admin, err := sql.Open("postgres", dsn)
			require.NoError(t, err)
			name := fmt.Sprintf("cut_off_%d_%d", os.Getpid(), made.Add(1))
			_, err = admin.ExecContext(t.Context(), `CREATE DATABASE `+name)
			require.NoError(t, err)
			t.Cleanup(func() {
				_, _ = admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
				_ = admin.Close()
			})
			u, err := url.Parse(dsn)
			require.NoError(t, err)
			u.Path = "/" + name
			db, err := sql.Open("postgres", u.String())
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			fn(t, db, u.String())
		})
	}
}

func one[T any](t *testing.T, db *sql.DB, query string) (out T) {
	t.Helper()
	require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&out), query)
	return out
}

const running = `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND state = 'active' AND wait_event = 'PgSleep')`

// starts lets three servers start at the same time.
func starts(t *testing.T, dsn, set string) {
	t.Helper()
	failed := make(chan error, 3)
	for range cap(failed) {
		go func() { failed <- server("now", dsn, set, nil, up) }()
	}
	for range cap(failed) {
		require.NoError(t, <-failed)
	}
}

// A server is killed in the middle of a file. The servers that start after it
// go on, and what the file does is there once: when PostgreSQL finished the
// file, when it did not, and when a release before this one was killed.
func TestAMigrationThatWasCutOffGoesOn_RealDB(t *testing.T) {
	onEveryServer(t, func(t *testing.T, db *sql.DB, dsn string) {
		for _, kind := range []string{"now", "before"} {
			for _, finishes := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s finishes=%t", kind, finishes), func(t *testing.T) {
					_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
					require.NoError(t, err)
					cut := child(t, kind, "up", "long", dsn)
					require.Eventually(t, func() bool { return one[bool](t, db, running) }, 20*time.Second, 10*time.Millisecond)
					require.NoError(t, cut.Process.Kill())
					_ = cut.Wait()
					if !finishes {
						_, err := db.ExecContext(t.Context(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'PgSleep'`)
						require.NoError(t, err)
						require.Eventually(t, func() bool { return !one[bool](t, db, running) }, 20*time.Second, 10*time.Millisecond)
						assert.Equal(t, "2 true", one[string](t, db, `SELECT version || ' ' || dirty FROM schema_migrations`))
						assert.Zero(t, one[int](t, db, `SELECT count(*) FROM log`), "nothing of the file is there")
					}
					starts(t, dsn, "long")
					assert.Equal(t, "3 false", one[string](t, db, `SELECT version || ' ' || dirty FROM schema_migrations`))
					assert.Equal(t, "2,3", one[string](t, db, `SELECT string_agg(n::text, ',' ORDER BY n) FROM log`), "each file ran once")
					assert.Zero(t, one[int](t, db, `SELECT count(*) FROM schema_migrations_run`))
				})
			}
		}
	})
}

// A step back that was cut off leaves the version it began from.
func TestAStepBackThatWasCutOff_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	require.NoError(t, err)
	starts(t, dsn, "long")
	cut := child(t, "now", "down", "long", dsn)
	require.Eventually(t, func() bool { return one[bool](t, db, running) }, 20*time.Second, 10*time.Millisecond)
	_, err = db.ExecContext(t.Context(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'PgSleep'`)
	require.NoError(t, err)
	_ = cut.Wait()
	assert.Equal(t, "2 true", one[string](t, db, `SELECT version || ' ' || dirty FROM schema_migrations`))
	starts(t, dsn, "long")
	assert.Equal(t, "3 false", one[string](t, db, `SELECT version || ' ' || dirty FROM schema_migrations`))
	assert.Equal(t, "2,3", one[string](t, db, `SELECT string_agg(n::text, ',' ORDER BY n) FROM log`))
}

// A file that PostgreSQL refuses says why at every start, and is run at three
// of them. Another content is another file.
func TestARefusedMigrationIsNotRunWithoutEnd_RealDB(t *testing.T) {
	onEveryServer(t, func(t *testing.T, db *sql.DB, dsn string) {
		for _, first := range []string{"now", "before"} {
			t.Run(first, func(t *testing.T) {
				_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
				require.NoError(t, err)
				require.Error(t, server(first, dsn, "wrong", nil, up))
				tries := func() int { return one[int](t, db, `SELECT COALESCE(max(tries), 0) FROM schema_migrations_run`) }
				for range 3 {
					err := server("now", dsn, "wrong", nil, up)
					require.ErrorContains(t, err, "undefined_table (SQLSTATE 42P01), in migration 2 wrong, up")
					if tries() == 3 {
						break
					}
					require.NotContains(t, err.Error(), "not tried again")
				}
				for range 2 {
					err := server("now", dsn, "wrong", nil, up)
					require.ErrorContains(t, err, "not tried again")
					require.ErrorContains(t, err, "undefined_table (SQLSTATE 42P01), in migration 2 wrong, up")
					require.ErrorContains(t, err, repaired)
				}
				assert.Equal(t, 3, tries())
				assert.Zero(t, one[int](t, db, `SELECT count(*) FROM log`))

				if first == "now" {
					starts(t, dsn, "repaired")
					return
				}
				_, err = db.ExecContext(t.Context(), `CREATE TABLE missing (n INT); `+repaired)
				require.NoError(t, err)
				assert.NoError(t, server("now", dsn, "wrong", nil, up))
				assert.Equal(t, 1, one[int](t, db, `SELECT count(*) FROM log`))
			})
		}
	})
}

// repaired is what the error and the docs say to run after a repair.
const repaired = `UPDATE schema_migrations_run SET tries = 0`

// After the repair the file runs, also one that leaves the schema as it is, and
// also when the note of it is gone.
func TestARepairedMigrationRuns_RealDB(t *testing.T) {
	onEveryServer(t, func(t *testing.T, db *sql.DB, dsn string) {
		for _, repair := range []string{repaired, `DELETE FROM schema_migrations_run`} {
			_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
			require.NoError(t, err)
			for range 3 {
				require.Error(t, server("now", dsn, "later", nil, up))
			}
			_, err = db.ExecContext(t.Context(), `CREATE TABLE missing (n INT); INSERT INTO missing VALUES (7)`)
			require.NoError(t, err)
			require.ErrorContains(t, server("now", dsn, "later", nil, up), repaired)
			_, err = db.ExecContext(t.Context(), repair)
			require.NoError(t, err)
			starts(t, dsn, "later")
			assert.Equal(t, "3 false", one[string](t, db, `SELECT version || ' ' || dirty FROM schema_migrations`))
			assert.Equal(t, 1, one[int](t, db, `SELECT count(*) FROM log WHERE n = 7`), repair)
			assert.Zero(t, one[int](t, db, `SELECT count(*) FROM schema_migrations_run`))
		}
	})
}

// The error says what kind it is and where, and neither it nor what is kept of
// it has the file or a value.
func TestARefusalHasNoValues_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	for set, want := range map[string]string{
		"value": "check_violation (SQLSTATE 23514), constraint short of a, in migration 1 a, up",
		"cast":  "invalid_text_representation (SQLSTATE 22P02), in migration 1 a, up, line 1",
	} {
		_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
		require.NoError(t, err)
		for range 4 {
			err := server("now", dsn, set, nil, up)
			require.ErrorContains(t, err, want)
			assert.NotContains(t, err.Error(), "secret")
			assert.NotContains(t, err.Error(), "SELECT '")
			assert.NotContains(t, err.Error(), "INSERT")
		}
		assert.Equal(t, want, one[string](t, db, `SELECT error FROM schema_migrations_run`))
	}
}

// An index that is built CONCURRENTLY stays behind unfinished, and is built
// again from the start.
func TestAnIndexThatWasCutOff_RealDB(t *testing.T) {
	onEveryServer(t, func(t *testing.T, db *sql.DB, dsn string) {
		for _, kind := range []string{"now", "before"} {
			t.Run(kind, func(t *testing.T) {
				_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public; CREATE TABLE log (n INT);
					CREATE TABLE schema_migrations (version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL); INSERT INTO schema_migrations VALUES (1, FALSE)`)
				require.NoError(t, err)
				call, err := db.BeginTx(t.Context(), nil)
				require.NoError(t, err)
				defer func() { _ = call.Rollback() }()
				_, err = call.ExecContext(t.Context(), `INSERT INTO log VALUES (1)`)
				require.NoError(t, err)
				cut := child(t, kind, "up", "index", dsn)
				const unfinished = `SELECT EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('log_n') AND NOT indisvalid)`
				require.Eventually(t, func() bool { return one[bool](t, db, unfinished) }, 20*time.Second, 10*time.Millisecond)
				require.NoError(t, cut.Process.Kill())
				_ = cut.Wait()
				_, err = db.ExecContext(t.Context(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND query ILIKE 'CREATE INDEX%'`)
				require.NoError(t, err)
				require.NoError(t, call.Commit())
				require.True(t, one[bool](t, db, unfinished))

				starts(t, dsn, "index")
				assert.True(t, one[bool](t, db, `SELECT indisvalid FROM pg_index WHERE indexrelid = 'log_n'::regclass`))
				assert.Equal(t, "3 false", one[string](t, db, `SELECT version || ' ' || dirty FROM schema_migrations`))
			})
		}
	})
}

// What nobody can tell is said, with what to run, and changes nothing.
func TestAVersionThatCannotBeTold_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	set := func(version int) {
		_, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public; CREATE TABLE log (n INT);
			CREATE TABLE schema_migrations (version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL)`)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), `INSERT INTO schema_migrations VALUES ($1, TRUE)`, version)
		require.NoError(t, err)
	}
	set(2)
	require.ErrorContains(t, server("now", dsn, "rows", map[uint]bool{2: false}, up), "UPDATE schema_migrations SET version = 1, dirty = FALSE")
	assert.Zero(t, one[int](t, db, `SELECT count(*) FROM log`))
	require.NoError(t, server("now", dsn, "rows", map[uint]bool{2: true}, up))
	assert.Equal(t, 1, one[int](t, db, `SELECT count(*) FROM log`))

	set(9)
	require.ErrorContains(t, server("now", dsn, "rows", nil, up), "start the newer release")
	set(-1)
	require.Error(t, server("now", dsn, "rows", nil, up))
}
