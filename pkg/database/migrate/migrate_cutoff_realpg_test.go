package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cutOffDatabase is the database of `make migrate-check`.
func cutOffDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; run via `make migrate-check`")
	}
	migratorFactory = newMigrator
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// everyUnnotedFile makes the test below ask about each released file. What it
// finds changes with the schema's fingerprint and the dataOnly list alone, and
// a test of each fails until it was set after a change (TestDataOnlyWasAsked,
// and TestTheFingerprintWasAsked in internal/migrateyield). The gate asks about
// every tenth file and those that need an answer of their own.
const everyUnnotedFile = "MIGRATE_CUTOFF_EVERY_FILE"

// askedAbout reports whether the test asks where a start goes on that finds
// version dirty with no note.
func askedAbout(version int) bool {
	return version > lastWithoutNote || os.Getenv(everyUnnotedFile) != "" || version%10 == 0 || version == 1 || version == lastWithoutNote ||
		dataOnly[uint(version)] || slices.Contains(notOneTransaction, version)
}

// notOneTransaction are the files that PostgreSQL does not undo as a whole.
// Each begins again from its start: 305 builds one index CONCURRENTLY.
var notOneTransaction = []int{305}

func upFiles(t *testing.T) (versions []int, files map[int]string) {
	t.Helper()
	entries, err := migrations.ReadDir("migrations")
	require.NoError(t, err)
	files = map[int]string{}
	for _, e := range entries {
		number, _, _ := strings.Cut(e.Name(), "_")
		if !strings.HasSuffix(e.Name(), ".up.sql") {
			continue
		}
		version, err := strconv.Atoi(number)
		require.NoError(t, err)
		content, err := migrations.ReadFile("migrations/" + e.Name())
		require.NoError(t, err)
		files[version] = string(content)
		versions = append(versions, version)
	}
	slices.Sort(versions)
	return versions, files
}

// TestCutOffAgainstRealPostgres_EveryFile holds what going on after a cut-off
// migration rests on, for each file by itself: it is one transaction from its
// first statement to its last. For the files of releases that kept no note, a
// dirty version is told apart with nothing of the file there and with all of it
// (see askedAbout).
func TestCutOffAgainstRealPostgres_EveryFile(t *testing.T) {
	db := cutOffDatabase(t)
	resetSchema(t, db)
	driver, files, err := newDriver(db)
	require.NoError(t, err)
	defer func() { _ = driver.Close() }()
	defer func() { _ = files.Close() }()
	m, err := newMigrator(db)
	require.NoError(t, err)
	defer release(m)

	// found is the version a start goes on from when version is dirty with no note.
	found := func(version int) int {
		_, err := db.ExecContext(t.Context(), `TRUNCATE schema_migrations, schema_migrations_run`)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), `INSERT INTO schema_migrations VALUES ($1, TRUE)`, version)
		require.NoError(t, err)
		require.NoError(t, driver.Lock())
		at, dirty, err := driver.Version()
		require.NoError(t, err, "%d", version)
		require.NoError(t, driver.Unlock())
		require.False(t, dirty)
		return at
	}
	require.NoError(t, driver.Lock())
	require.NoError(t, driver.Unlock())

	versions, content := upFiles(t)
	before := -1
	for _, version := range versions {
		if !slices.Contains(notOneTransaction, version) {
			_, err := db.ExecContext(t.Context(), strings.Join([]string{
				`SELECT set_config('cut.began', pg_current_xact_id()::text, true);`,
				content[version],
				`;SELECT 1 / (current_setting('cut.began', true) IS DISTINCT FROM pg_current_xact_id()::text)::int`,
			}, "\n"))
			var refused *pq.Error
			require.ErrorAs(t, err, &refused, "%d is more than one transaction", version)
			require.Equal(t, "division_by_zero", refused.Code.Name(), "%d: %s", version, refused.Message)
		}
		if askedAbout(version) {
			assert.Equal(t, before, found(version), "nothing of %d is there", version)
		}
		require.NoError(t, m.Steps(1), "%d", version)
		// With a note it is never dirty with all of the file there.
		if askedAbout(version) && version <= lastWithoutNote {
			want := version
			if dataOnly[uint(version)] || slices.Contains(notOneTransaction, version) {
				want = before
			}
			assert.Equal(t, want, found(version), "all of %d is there", version)
			_, err := db.ExecContext(t.Context(), `UPDATE schema_migrations SET version = $1`, version)
			require.NoError(t, err)
		}
		before = version
	}
}

const cutOffChild = "MIGRATE_CUTOFF_CHILD"

// TestCutOffServer is the server that the test below kills.
func TestCutOffServer(t *testing.T) {
	if os.Getenv(cutOffChild) == "" {
		t.Skip("run by TestCutOffAgainstRealPostgres_AKilledServer")
	}
	db, err := sql.Open("postgres", os.Getenv("MIGRATE_TEST_DSN"))
	require.NoError(t, err)
	require.NoError(t, Run(db))
}

// TestCutOffAgainstRealPostgres_AKilledServer kills a server that waits in the
// middle of an upgrade for a table somebody reads, and starts two others.
func TestCutOffAgainstRealPostgres_AKilledServer(t *testing.T) {
	const waits = 412 // it changes script_endpoints
	db := cutOffDatabase(t)
	for _, ended := range []bool{false, true} {
		t.Run(fmt.Sprintf("ended=%t", ended), func(t *testing.T) {
			require.NoError(t, Run(db))
			for version, _, err := Version(db); version >= waits; version, _, err = Version(db) {
				require.NoError(t, err)
				require.NoError(t, Steps(db, -1))
			}
			call, err := db.BeginTx(t.Context(), nil)
			require.NoError(t, err)
			defer func() { _ = call.Rollback() }()
			_, err = call.ExecContext(t.Context(), `SELECT 1 FROM script_endpoints`)
			require.NoError(t, err)

			cut := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCutOffServer$") //nolint:gosec // the test starts itself again
			cut.Env = append(os.Environ(), cutOffChild+"=1")
			require.NoError(t, cut.Start())
			dirty := func() bool {
				var on bool
				err := db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1 AND dirty)`, waits).Scan(&on)
				return err == nil && on
			}
			require.Eventually(t, dirty, 30*time.Second, 5*time.Millisecond)
			require.NoError(t, cut.Process.Kill())
			_ = cut.Wait()
			if ended {
				_, err := db.ExecContext(t.Context(), `SELECT pg_terminate_backend(l.pid) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
					WHERE d.datname = current_database() AND l.locktype = 'advisory'`)
				require.NoError(t, err)
			}
			require.True(t, dirty(), "it was cut off")
			started := make(chan error, 2)
			for range cap(started) {
				go func() { started <- Run(db) }()
			}
			time.Sleep(300 * time.Millisecond)
			require.NoError(t, call.Commit())
			for range cap(started) {
				require.NoError(t, <-started)
			}
			version, on, err := Version(db)
			require.NoError(t, err)
			assert.False(t, on)
			assert.Equal(t, finalEmbeddedVersion(t), version)
			var there bool
			require.NoError(t, db.QueryRowContext(context.Background(), `SELECT to_regclass('form_sends') IS NOT NULL`).Scan(&there))
			assert.True(t, there)
		})
	}
}
