package migrate

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq" // postgres driver for the real-database gate

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// firstReleaseVersion is the migration under test: the first release an
// upgrade makes for a last environment 000290 made released_only (#2967).
const firstReleaseVersion = 298

// TestMigrationsAgainstRealPostgres_FirstReleaseAtUpgrade seeds, at the
// revision before 000290, the application the ticket reproduces (dev and an
// approval-gated prod, prod never released, a script at version 3 and an
// asset at version 2), plus an application whose prod already runs a release
// and one with no parts, then applies 290 and 298 together as an upgrade from
// an older release does. Prod gets release 1 made by the upgrade, pinning the
// versions it ran, with the highest applied migration, and keeps
// released_only and who_may_release = 'people'; the other two are untouched.
func TestMigrationsAgainstRealPostgres_FirstReleaseAtUpgrade(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator

	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err, "open test database")
	defer func() { _ = db.Close() }()
	require.NoError(t, db.PingContext(t.Context()), "ping test database")
	resetSchema(t, db)

	require.NoError(t, Steps(db, 289), "migrate to the revision before 000290")
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO applications (id, name, owner_email, connection, schema_name, created_by)
	      VALUES ('app-gated', 'bookings', 'ann@example.com', 'appdb', 'bookings', 'ann@example.com'),
	             ('app-released', 'billing', 'ann@example.com', '', '', 'ann@example.com'),
	             ('app-empty', 'empty', 'ann@example.com', '', '', 'ann@example.com')`)
	exec(`INSERT INTO application_environments (application_id, name, position, release, requires_approval)
	      VALUES ('app-gated', 'dev', 0, 0, false), ('app-gated', 'prod', 1, 0, true),
	             ('app-released', 'prod', 0, 1, true), ('app-empty', 'prod', 0, 0, true)
	      ON CONFLICT (application_id, name) DO UPDATE SET position = EXCLUDED.position,
	         release = EXCLUDED.release, requires_approval = EXCLUDED.requires_approval`)
	var scriptID, heldID string
	require.NoError(t, db.QueryRowContext(t.Context(),
		`INSERT INTO scripts (name, source_code, owner_email, version) VALUES ('nightly', 'x', 'ann@example.com', 3) RETURNING id`).Scan(&scriptID))
	require.NoError(t, db.QueryRowContext(t.Context(),
		`INSERT INTO scripts (name, source_code, owner_email, version) VALUES ('billing', 'x', 'ann@example.com', 5) RETURNING id`).Scan(&heldID))
	exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, current_version)
	      VALUES ('asset-ui', 'owner', 'ann@example.com', 'ui', 'text/html', 'b', 'k', 2)`)
	exec(`INSERT INTO application_parts (application_id, kind, part_id, added_by)
	      VALUES ('app-gated', 'script', $1, 'ann'), ('app-gated', 'asset', 'asset-ui', 'ann'), ('app-released', 'script', $2, 'ann')`,
		scriptID, heldID)
	exec(`INSERT INTO application_releases (application_id, number, action, created_by) VALUES ('app-released', 1, 'release', 'ann')`)
	exec(`INSERT INTO application_release_pins (application_id, number, kind, part_id, version) VALUES ('app-released', 1, 'script', $1, 4)`, heldID)
	exec(`INSERT INTO appdb_migration_events (connection, schema_name, version, event, at) VALUES
	      ('appdb', 'bookings', 1, 'applied', NOW() - interval '3 day'),
	      ('appdb', 'bookings', 2, 'applied', NOW() - interval '2 day'),
	      ('appdb', 'bookings', 3, 'applied', NOW() - interval '2 day'),
	      ('appdb', 'bookings', 3, 'reverted', NOW() - interval '1 day')`)

	require.NoError(t, Steps(db, firstReleaseVersion-289), "apply 000290 through 000298 as one upgrade")

	var release, current int
	var releasedOnly bool
	var who, by string
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT e.release, e.released_only, e.who_may_release, e.updated_by, a.current_release
		  FROM application_environments e JOIN applications a ON a.id = e.application_id
		 WHERE e.application_id = 'app-gated' AND e.name = 'prod'`).Scan(&release, &releasedOnly, &who, &by, &current))
	assert.Equal(t, 1, release, "prod runs the upgrade's release")
	assert.Equal(t, 1, current)
	assert.True(t, releasedOnly, "released_only is kept")
	assert.Equal(t, "people", who, "who_may_release is kept")
	assert.Equal(t, "platform-upgrade", by)

	var action, createdBy string
	var migration int
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT action, created_by, migration_version FROM application_releases WHERE application_id = 'app-gated' AND number = 1`).
		Scan(&action, &createdBy, &migration))
	assert.Equal(t, "release", action)
	assert.Equal(t, "platform-upgrade", createdBy)
	assert.Equal(t, 2, migration, "the highest migration still applied; 3 was reverted")

	pins := map[string]int{}
	rows, err := db.QueryContext(t.Context(), `SELECT kind, version FROM application_release_pins WHERE application_id = 'app-gated' AND number = 1`)
	require.NoError(t, err)
	defer rows.Close() //nolint:errcheck // test cleanup
	for rows.Next() {
		var kind string
		var v int
		require.NoError(t, rows.Scan(&kind, &v))
		pins[kind] = v
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]int{"script": 3, "asset": 2}, pins, "the versions prod was running")

	var held sql.NullInt64
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT released_version FROM scripts WHERE id = $1`, scriptID).Scan(&held))
	assert.Equal(t, int64(3), held.Int64, "the script's released version is the pin, so later saves wait for a release")
	var dev int
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT release FROM application_environments WHERE application_id = 'app-gated' AND name = 'dev'`).Scan(&dev))
	assert.Equal(t, 0, dev, "dev is not the last environment and is left alone")

	var releases int
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM application_releases WHERE application_id IN ('app-released', 'app-empty')`).Scan(&releases))
	assert.Equal(t, 1, releases, "an environment already released and one with no parts get no release")

	require.NoError(t, Steps(db, -1), "roll the migration back")
	require.NoError(t, Steps(db, 1), "roll forward again")
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM application_releases WHERE application_id = 'app-gated'`).Scan(&releases))
	assert.Equal(t, 1, releases, "applying it again makes no second release")
}
