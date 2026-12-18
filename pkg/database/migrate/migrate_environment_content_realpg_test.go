package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// environmentContentVersion is the migration that gives an environment's own
// folder its content flag (#3162).
const environmentContentVersion = 320

// TestMigrationsAgainstRealPostgres_EnvironmentContent pins the upgrade of
// #3162: a folder an environment serves in place of the site's keeps serving
// what it serves today, pages where the site's folder is pages.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head.
func TestMigrationsAgainstRealPostgres_EnvironmentContent(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator

	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err, "open test database")
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Steps(db, environmentContentVersion-1), "migrate to the revision before 000320")

	for _, q := range []string{
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s_a', 'alpha', 'o@example.com', 'o@example.com')`,
		`INSERT INTO site_environments (site_id, name, updated_by) VALUES ('s_a', 'dev', 'o@example.com')`,
		`INSERT INTO site_media (site_id, prefix, scope, folder, created_by, content) VALUES
			('s_a', '/posts/', 'global', 'posts', 'o@example.com', TRUE), ('s_a', '/media/', 'global', 'media', 'o@example.com', FALSE)`,
		`INSERT INTO site_environment_media (site_id, environment, prefix, scope, folder, created_by) VALUES
			('s_a', 'dev', '/posts/', 'global', 'posts-dev', 'o@example.com'), ('s_a', 'dev', '/media/', 'global', 'media-dev', 'o@example.com')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	require.NoError(t, Steps(db, 1), "apply 000320")

	content := func(prefix string) (v bool) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT content FROM site_environment_media WHERE prefix = $1`, prefix).Scan(&v))
		return v
	}
	assert.True(t, content("/posts/"))
	assert.False(t, content("/media/"))
}
