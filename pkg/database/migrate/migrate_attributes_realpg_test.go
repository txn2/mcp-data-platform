package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// attributesVersion is the migration that makes the project fields attributes
// (#3156).
const attributesVersion = 323

// TestMigrationsAgainstRealPostgres_Attributes pins the upgrade of #3156:
// every project field becomes an attribute of the group Project details with
// its name, help, order and visibility, and every project keeps every value.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head.
func TestMigrationsAgainstRealPostgres_Attributes(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator

	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err, "open test database")
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Steps(db, attributesVersion-1), "migrate to the revision before 000323")

	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by) VALUES ('prj_a', 'Alpha', 'o@example.com'), ('prj_b', 'Beta', 'o@example.com')`,
		`INSERT INTO project_fields (id, label, type, required, visibility, help, options, position, show_in_lists) VALUES
			('fld_code', 'Billing code', 'text', TRUE, 'team', 'From the contract', '[]', 2, TRUE),
			('fld_twin', 'Billing  Code!', 'text', FALSE, 'team', '', '[]', 3, FALSE),
			('fld_sla', 'Service level', 'choice', FALSE, 'team', '', '["Standard", "Priority"]', 0, FALSE),
			('fld_note', 'Margin', 'long_text', FALSE, 'leads', '', '[]', 1, FALSE),
			('fld_who', 'Contact', 'person', FALSE, 'team', '', '[]', 4, FALSE),
			('fld_mark', '料金', 'link', FALSE, 'team', '', '[]', 5, FALSE)`,
		`INSERT INTO project_field_values (project_id, field_id, value, updated_by) VALUES
			('prj_a', 'fld_code', 'ACME-2041', 'p@example.com'), ('prj_b', 'fld_code', 'ACME-2042', 'p@example.com'),
			('prj_a', 'fld_sla', 'Priority', 'p@example.com'), ('prj_b', 'fld_sla', 'Gold', 'p@example.com'),
			('prj_a', 'fld_note', 'kestrel margin', 'p@example.com'), ('prj_a', 'fld_who', 'Dana@Example.com', 'p@example.com'),
			('prj_a', 'fld_mark', 'http://example.com/rates', 'p@example.com')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	require.NoError(t, Steps(db, 1), "apply 000323")

	list := func(q string) []string {
		t.Helper()
		rows, err := db.QueryContext(t.Context(), q)
		require.NoError(t, err, q)
		defer func() { _ = rows.Close() }()
		out := []string{}
		for rows.Next() {
			var v string
			require.NoError(t, rows.Scan(&v))
			out = append(out, v)
		}
		require.NoError(t, rows.Err())
		return out
	}
	assert.Equal(t, []string{"project-details/Project details/{project}/true"},
		list(`SELECT key || '/' || label || '/' || kinds::text || '/' || every_project FROM attribute_groups`))
	assert.Equal(t, []string{
		"fld_sla service-level readers f f", "fld_note margin managers f f", "fld_code billing-code readers t t",
		"fld_twin billing-code-2 readers f f", "fld_who contact readers f f", "fld_mark item readers f f",
	}, list(`SELECT concat_ws(' ', id, key, visibility, required, show_in_lists) FROM attributes ORDER BY position`))
	assert.Equal(t, []string{"From the contract"}, list(`SELECT help FROM attributes WHERE id = 'fld_code'`))
	assert.Equal(t, []string{"standard Standard f", "priority Priority f", "gold Gold t"},
		list(`SELECT concat_ws(' ', key, label, retired) FROM attribute_options ORDER BY position`))
	assert.Equal(t, []string{
		"prj_a fld_code ACME-2041", "prj_a fld_mark http://example.com/rates", "prj_a fld_note kestrel margin", "prj_a fld_sla Priority",
		"prj_a fld_who dana@example.com", "prj_b fld_code ACME-2042", "prj_b fld_sla Gold",
	}, list(`SELECT concat_ws(' ', v.item_id, v.attribute_id, COALESCE(o.label, v.text_value)) FROM item_attribute_values v
	           LEFT JOIN attribute_options o ON o.id = v.text_value WHERE v.item_kind = 'project' ORDER BY 1`))
	assert.Equal(t, []string{"0"}, list(`SELECT COUNT(*) FROM item_attribute_values WHERE search_text LIKE '%kestrel%'`),
		"what only leads read is in no search text")

	require.NoError(t, Steps(db, -1), "undo 000323")
	assert.Equal(t, []string{"prj_a ACME-2041", "prj_b ACME-2042"},
		list(`SELECT concat_ws(' ', project_id, value) FROM project_field_values WHERE field_id = 'fld_code' ORDER BY 1`))
	assert.Equal(t, []string{"leads"}, list(`SELECT visibility FROM project_fields WHERE id = 'fld_note'`))
	assert.Equal(t, []string{"Gold", "Priority"}, list(`SELECT value FROM project_field_values WHERE field_id = 'fld_sla' ORDER BY 1`))
	require.NoError(t, Steps(db, 1), "apply 000323 again")
	assert.Equal(t, []string{"7"}, list(`SELECT COUNT(*) FROM item_attribute_values`))
}
