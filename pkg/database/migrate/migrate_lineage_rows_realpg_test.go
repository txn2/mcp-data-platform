package migrate

import (
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq" // postgres driver for the real-database gate

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lineageRowsVersion keeps the latest statement of each edge (#3686).
const lineageRowsVersion = 425

// The rows and edges are those of the installation the ticket measured. The
// file sorts before migrate_realpg_test.go, which leaves the template a clean
// schema (see migrate_output_key_realpg_test.go).
func TestMigrationsAgainstRealPostgres_LineageRows(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Run(db))
	for steps := 0; ; steps++ {
		at, _, err := Version(db)
		require.NoError(t, err)
		if at < lineageRowsVersion {
			break
		}
		require.Less(t, steps, 100, "stepping down never got below %d", lineageRowsVersion)
		require.NoError(t, Steps(db, -1))
	}

	_, err = db.ExecContext(t.Context(), `
INSERT INTO catalog_lineage (source_ref, target_ref, writer_kind, writer_ref, written_by, written_at)
SELECT 'source-' || n % 214, 'target-' || n % 7, 'sql', 'call-' || n, 'ana', TIMESTAMPTZ '2026-01-01' + n * INTERVAL '1 second' FROM generate_series(1, 146101) n
UNION ALL SELECT 'source-' || n, 'target-1', 'script', 'mcp:script:' || n % 3, 'ana', NOW() FROM generate_series(1, 50) n`)
	require.NoError(t, err)
	count := func(query string) (n int) {
		require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&n))
		return n
	}
	pairs := count(`SELECT COUNT(*) FROM (SELECT DISTINCT source_ref, target_ref FROM catalog_lineage WHERE writer_kind = 'sql') p`)

	began := time.Now()
	require.NoError(t, Steps(db, 1))
	t.Logf("146,101 rows of %d edges took %s", pairs, time.Since(began))

	assert.Equal(t, pairs, count(`SELECT COUNT(*) FROM catalog_lineage WHERE writer_kind = 'sql'`))
	assert.Equal(t, 50, count(`SELECT COUNT(*) FROM catalog_lineage WHERE writer_kind = 'script'`))
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM catalog_lineage WHERE writer_kind = 'sql' AND writer_ref = 'call-146101'`), "the latest is the one that stays")
	assert.Zero(t, count(`SELECT COUNT(*) FROM catalog_lineage WHERE writer_kind = 'sql' AND writer_ref = 'call-1'`))
}
