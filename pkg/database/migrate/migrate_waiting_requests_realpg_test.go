package migrate

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq" // postgres driver for the real-database gate

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// promptRequestsVersion is the first migration under test: the one that keeps
// which version of a prompt was offered (#3428).
const promptRequestsVersion = 390

// TestMigrationsAgainstRealPostgres_WaitingRequests brings a request that waits
// and an example that was published before, and finds the version that was
// offered with the first and no values with the second (#3425).
func TestMigrationsAgainstRealPostgres_WaitingRequests(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Run(db), "every migration")
	for {
		at, _, err := Version(db)
		require.NoError(t, err)
		if at < promptRequestsVersion {
			break
		}
		require.NoError(t, Steps(db, -1), "back to the revision before it")
	}
	exec := func(q string) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	offered := func(name string) (n int) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT requested_version FROM prompts WHERE name = $1`, name).Scan(&n))
		return n
	}
	exec(`INSERT INTO prompts (name, content, scope, owner_email, version, review_requested, requested_scope) VALUES
		('waits', 'x', 'personal', 'ann@example.com', 3, TRUE, 'global'), ('rests', 'x', 'personal', 'ann@example.com', 2, FALSE, ''),
		('named', 'Read {day}', 'personal', 'ann@example.com', 1, TRUE, 'global')`)
	exec(`UPDATE prompts SET arguments = '[{"name":"day"}]' WHERE name = 'named'`)
	exec(`INSERT INTO api_endpoint_examples (connection, operation_id, method, path, name) VALUES ('shop', 'getOrder', 'GET', '/orders/10482', 'GET /orders/10482')`)

	require.NoError(t, Run(db), "up again")

	assert.Equal(t, 3, offered("waits"))
	assert.Equal(t, 0, offered("rests"))
	assert.Equal(t, 2, offered("named"), "the text in the new braces says the same")
	var sent sql.NullString
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT sent FROM api_endpoint_examples`).Scan(&sent))
	assert.False(t, sent.Valid)

	// The release before writes a request without a version, and one that is
	// put back brings its own.
	exec(`UPDATE prompts SET review_requested = TRUE WHERE name = 'rests'`)
	assert.Equal(t, 2, offered("rests"))
	exec(`UPDATE prompts SET review_requested = FALSE WHERE name = 'waits'`)
	assert.Equal(t, 0, offered("waits"))
	exec(`UPDATE prompts SET review_requested = TRUE, requested_version = 1 WHERE name = 'waits'`)
	assert.Equal(t, 1, offered("waits"))
}
