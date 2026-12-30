package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// durationVersion is the first of the two migrations of #3711.
const durationVersion = 428

// TestMigrationsAgainstRealPostgres_WorkAttributes pins the upgrade of #3711:
// the groups, the values and what the platform keeps of a work item are the
// same rows after it as before, no group is on an epic or a work item that was
// not put there, and the release before, which knows none of the new columns,
// still writes both.
func TestMigrationsAgainstRealPostgres_WorkAttributes(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err, "open test database")
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Run(db))
	for {
		at, _, err := Version(db)
		require.NoError(t, err)
		if at < durationVersion {
			break
		}
		require.NoError(t, Steps(db, -1), "down to the release before")
	}

	run := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err, q)
	}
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
	run(`INSERT INTO projects (id, name, created_by, work_key) VALUES ('prj_a', 'Alpha', 'o@example.com', 'A')`)
	run(`INSERT INTO attribute_groups (id, key, label, kinds, every_project) VALUES
		('agr_all', 'billing', 'Billing', '{project}', TRUE), ('agr_pages', 'filing', 'Filing', '{knowledge_page}', FALSE)`)
	run(`INSERT INTO attributes (id, group_id, key, label, type) VALUES ('atr_code', 'agr_all', 'code', 'Code', 'text'), ('atr_shelf', 'agr_pages', 'shelf', 'Shelf', 'text')`)
	page := func(id, kind string) {
		run(`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ($1, 'Page', 'prj_a', NULLIF($2, ''))`, id, kind)
	}
	page("kp_e", "epic")
	page("kp_w", "work_item")
	page("kp_p", "")
	run(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp_e', 'prj_a', 'epic', 11)`)
	run(`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) VALUES ('kp_w', 'prj_a', 'work_item', 12, 'kp_e')`)
	run(`INSERT INTO item_attribute_groups (item_kind, item_id, group_id) VALUES ('knowledge_page', 'kp_w', 'agr_project_work_item'), ('knowledge_page', 'kp_e', 'agr_project_epic'), ('knowledge_page', 'kp_p', 'agr_pages')`)
	value := `INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, match_text) VALUES ($1, $2, $3, $4, 0, $5, $5)`
	run(value, "v1", "project", "prj_a", "atr_code", "acme-2041")
	run(value, "v2", "knowledge_page", "kp_w", "atr_work_state", "ato_work_todo")
	run(value, "v3", "knowledge_page", "kp_p", "atr_shelf", "s-9")

	const (
		groups = `SELECT (to_jsonb(g) - 'every_epic' - 'every_work_item')::text FROM attribute_groups g ORDER BY id`
		attrs  = `SELECT to_jsonb(a)::text FROM attributes a ORDER BY id`
		values = `SELECT to_jsonb(v)::text FROM item_attribute_values v ORDER BY id`
		added  = `SELECT to_jsonb(i)::text FROM item_attribute_groups i ORDER BY item_kind, item_id, group_id`
	)
	before := map[string][]string{}
	for _, q := range []string{groups, attrs, values, added} {
		before[q] = list(q)
		require.NotEmpty(t, before[q])
	}
	require.NoError(t, Steps(db, 2), "the upgrade")
	for q, was := range before {
		assert.Equal(t, was, list(q), q)
	}
	assert.Equal(t, []string{"0"}, list(`SELECT COUNT(*) FROM attribute_groups WHERE every_epic OR every_work_item`))
	assert.Equal(t, []string{"0"}, list(`SELECT COUNT(*) FROM project_attribute_groups`))

	// The release before, beside this one.
	run(`UPDATE attribute_groups SET label = 'Billing 2', description = '', visibility = 'readers', kinds = '{project}', every_project = TRUE, updated_at = NOW() WHERE id = 'agr_all'`)
	run(`INSERT INTO attribute_groups (id, key, label, description, visibility, kinds, every_project, position, created_by) VALUES ('agr_new', 'new', 'New', '', 'readers', '{project}', FALSE, 9, 'o@example.com')`)
	run(`UPDATE item_attribute_values SET text_value = 'ato_work_closed', match_text = 'ato_work_closed' WHERE id = 'v2'`)

	// A value of a work item goes with its page, and an attribute may be a
	// length of time.
	run(`INSERT INTO attribute_groups (id, key, label, kinds, every_work_item) VALUES ('agr_plan', 'planning', 'Planning', '{work_item,epic,asset}', TRUE), ('agr_only', 'only', 'Only', '{work_item}', TRUE)`)
	run(`INSERT INTO attributes (id, group_id, key, label, type) VALUES ('atr_est', 'agr_plan', 'estimate', 'Estimate', 'duration')`)
	run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, number_value, match_text) VALUES ('v4', 'work_item', 'kp_w', 'atr_est', 0, 90, '90'), ('v5', 'epic', 'kp_e', 'atr_est', 0, 60, '60')`)
	run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, number_value, match_text) VALUES ('v6', 'asset', 'a1', 'atr_est', 0, 30, '30')`)
	run(`INSERT INTO project_attribute_groups (project_id, group_id, item_kind, is_on) VALUES ('prj_a', 'agr_plan', 'epic', TRUE)`)
	run(`DELETE FROM portal_knowledge_pages WHERE id = 'kp_w'`)
	assert.Equal(t, []string{"v1", "v3", "v5", "v6"}, list(`SELECT id FROM item_attribute_values WHERE id LIKE 'v_' ORDER BY id`))

	require.NoError(t, Steps(db, -2), "back to the release before")
	assert.Equal(t, []string{"whole_number min"}, list(`SELECT type || ' ' || unit FROM attributes WHERE id = 'atr_est'`))
	assert.Equal(t, []string{"{asset}"}, list(`SELECT kinds::text FROM attribute_groups WHERE id IN ('agr_plan', 'agr_only')`))
	assert.Equal(t, []string{"v1", "v3", "v6"}, list(`SELECT id FROM item_attribute_values WHERE id LIKE 'v_' ORDER BY id`))
	require.NoError(t, Steps(db, 2), "and up again")
}
