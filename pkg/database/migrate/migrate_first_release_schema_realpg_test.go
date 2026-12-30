package migrate

import (
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ownSchemaVersion is the migration under test: what an upgrade recorded of a
// first release, by that environment's own schema (#3708).
const ownSchemaVersion = 427

// TestMigrationsAgainstRealPostgres_FirstReleaseByItsOwnSchema upgrades five
// applications from before 000290. Each has dev on release 5, with migrations 1
// to 5 applied to dev's schema alone, and a prod that was never released:
// "none" has nothing applied to prod's schema, "some" had 1 and 2, "plain" holds
// no schema, "since" was promoted after the upgrade, and "adopted" took on a
// schema that already stood at migration 5.
func TestMigrationsAgainstRealPostgres_FirstReleaseByItsOwnSchema(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Steps(db, 289))
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err, q)
	}
	scripts := map[string]string{}
	for _, app := range []string{"none", "some", "plain", "since", "adopted"} {
		connection, schema := "appdb", app
		if app == "plain" {
			connection, schema = "", ""
		}
		exec(`INSERT INTO applications (id, name, owner_email, connection, schema_name, created_by) VALUES ($1, $1, 'ann@example.com', $2, $3, 'ann@example.com')`, app, connection, schema)
		for i, env := range []string{"dev", "prod"} {
			release, own := 5, app+"_dev"
			if env == "prod" || app == "plain" {
				own = ""
			}
			if env == "prod" {
				release = 0
			}
			exec(`INSERT INTO application_environments (application_id, name, position, release, requires_approval, schema_name) VALUES ($1, $2, $3, $4, $5, $6)
			      ON CONFLICT (application_id, name) DO UPDATE SET position = EXCLUDED.position, release = EXCLUDED.release,
			         requires_approval = EXCLUDED.requires_approval, schema_name = EXCLUDED.schema_name`, app, env, i, release, env == "prod", own)
		}
		var id string
		require.NoError(t, db.QueryRowContext(t.Context(), `INSERT INTO scripts (name, source_code, owner_email, version) VALUES ($1, 'x', 'ann@example.com', 4) RETURNING id`, "s-"+app).Scan(&id))
		scripts[app] = id
		exec(`INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ($1, 'script', $2, 'ann')`, app, id)
		exec(`INSERT INTO application_releases (application_id, number, action, migration_version, created_by) VALUES ($1, 5, 'release', $2, 'ann')`, app, map[bool]int{true: 0, false: 5}[app == "plain"])
		for v := 1; v <= 5 && app != "plain"; v++ {
			exec(`INSERT INTO appdb_migration_events (connection, schema_name, version, event) VALUES ('appdb', $1, $2, 'applied')`, app+"_dev", v)
		}
	}
	for v := 1; v <= 2; v++ {
		exec(`INSERT INTO appdb_migration_events (connection, schema_name, version, event) VALUES ('appdb', 'some', $1, 'applied')`, v)
	}
	exec(`UPDATE applications SET schema_adopted_version = 5 WHERE id = 'adopted'`)

	// Numbers are missing from the set, so it is stepped by what stands.
	for at := uint(0); at < ownSchemaVersion-1; {
		require.NoError(t, Steps(db, 1), "upgrade to the release before")
		at, _, err = Version(db)
		require.NoError(t, err)
	}
	stands := func(app string) string {
		t.Helper()
		var release, current, migration int
		var held sql.NullInt64
		require.NoError(t, db.QueryRowContext(t.Context(), `
			SELECT e.release, a.current_release, r.migration_version, s.released_version
			  FROM applications a JOIN application_environments e ON e.application_id = a.id AND e.name = 'prod'
			  JOIN application_releases r ON r.application_id = a.id AND r.created_by = 'platform-upgrade'
			  JOIN scripts s ON s.id::text = $2 WHERE a.id = $1`, app, scripts[app]).Scan(&release, &current, &migration, &held))
		return fmt.Sprintf("prod %d, current %d, upgrade's release at migration %d, script held at %d", release, current, migration, held.Int64)
	}
	assert.Equal(t, "prod 6, current 6, upgrade's release at migration 5, script held at 4", stands("none"), "what the ticket reproduces")

	// Somebody promoted this one since: migrations applied, release 7 current.
	exec(`INSERT INTO application_releases (application_id, number, action, migration_version, created_by) VALUES ('since', 7, 'release', 5, 'ann')`)
	exec(`UPDATE application_environments SET release = 7 WHERE application_id = 'since' AND name = 'prod'`)
	exec(`UPDATE applications SET current_release = 7 WHERE id = 'since'`)
	for v := 1; v <= 5; v++ {
		exec(`INSERT INTO appdb_migration_events (connection, schema_name, version, event, at) VALUES ('appdb', 'since', $1, 'applied', NOW() + interval '1 minute')`, v)
	}

	require.NoError(t, Steps(db, 1), "apply the correction")
	assert.Equal(t, "prod 0, current 0, upgrade's release at migration 0, script held at 0", stands("none"))
	assert.Equal(t, "prod 6, current 6, upgrade's release at migration 2, script held at 4", stands("some"))
	assert.Equal(t, "prod 6, current 6, upgrade's release at migration 0, script held at 4", stands("plain"))
	assert.Equal(t, "prod 7, current 7, upgrade's release at migration 0, script held at 4", stands("since"))
	assert.Equal(t, "prod 6, current 6, upgrade's release at migration 5, script held at 4", stands("adopted"))
	var dev int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT release FROM application_environments WHERE application_id = 'none' AND name = 'dev'`).Scan(&dev))
	assert.Equal(t, 5, dev)

	require.NoError(t, Steps(db, -1))
	require.NoError(t, Steps(db, 1), "applying it again changes nothing more")
	assert.Equal(t, "prod 6, current 6, upgrade's release at migration 2, script held at 4", stands("some"))
}
