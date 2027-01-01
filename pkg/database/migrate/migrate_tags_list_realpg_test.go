package migrate

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq" // postgres driver for the real-database gate

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tagsListVersion is the migration under test: tags are a list (#3763).
const tagsListVersion = 449

// TestMigrationsAgainstRealPostgres_TagsAreAList brings rows whose tags are
// JSON null, as the first releases wrote them, and finds an empty list in each
// and every other row as it was.
func TestMigrationsAgainstRealPostgres_TagsAreAList(t *testing.T) {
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
		if at < tagsListVersion {
			break
		}
		require.NoError(t, Steps(db, -1), "back to the revision before it")
	}
	exec := func(q string) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, tags) VALUES
		('none', 'ann', 'n', 'text/csv', 'b', 'k', 'null'), ('word', 'ann', 'n', 'text/csv', 'b', 'k', '"sales"'), ('kept', 'ann', 'n', 'text/csv', 'b', 'k', '["sales"]')`)
	exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body, tags) VALUES ('none', 'none', 'n', 'b', 'null'), ('kept', 'kept', 'k', 'b', '["rules"]')`)
	exec(`INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, body, tags) VALUES ('none', 'none', 1, 'n', 'b', 'null'), ('kept', 'kept', 1, 'k', 'b', '["rules"]')`)

	require.NoError(t, Run(db), "up again")

	for table, want := range map[string]map[string]string{
		"portal_assets":                  {"none": "[]", "word": "[]", "kept": `["sales"]`},
		"portal_knowledge_pages":         {"none": "[]", "kept": `["rules"]`},
		"portal_knowledge_page_versions": {"none": "[]", "kept": `["rules"]`},
	} {
		for id, tags := range want {
			var got string
			require.NoError(t, db.QueryRowContext(t.Context(), `SELECT tags::text FROM `+table+` WHERE id = $1`, id).Scan(&got)) // #nosec G202 -- the names above
			assert.Equal(t, tags, got, table+" "+id)
		}
		_, err := db.ExecContext(t.Context(), `UPDATE `+table+` SET tags = 'null' WHERE id = 'none'`) // #nosec G202 -- the names above
		assert.ErrorContains(t, err, table+"_tags_list", "and none is written again")
	}
}
