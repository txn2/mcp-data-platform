package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectHandlersVersion is the migration under test: what happens in a project
// starts an automation (#3740).
const projectHandlersVersion = 439

// TestMigrationsAgainstRealPostgres_ProjectHandlers takes a database of v1.201.0
// with runs over 000439 and back: what that release writes is taken as before, a
// run of the new kind stays after the way back, and the way up again is open.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_ProjectHandlers(t *testing.T) {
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
	require.NoError(t, Run(db), "every migration")
	before := func() {
		t.Helper()
		for {
			at, _, err := Version(db)
			require.NoError(t, err)
			if at < projectHandlersVersion {
				return
			}
			require.NoError(t, Steps(db, -1), "back to the revision before it")
		}
	}
	before()

	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err, q)
	}
	said := func(q string, args ...any) string {
		t.Helper()
		var s sql.NullString
		require.NoError(t, db.QueryRowContext(t.Context(), q, args...).Scan(&s))
		return s.String
	}
	script := said(`INSERT INTO scripts (name, source_code, owner_email) VALUES ('tell', 'x', 'ann@example.com') RETURNING id::text`)
	version := said(`INSERT INTO script_versions (script_id, version, source_code, author) VALUES ($1, 1, 'x', 'ann@example.com') RETURNING id::text`, script)
	run := func(id, trigger string) {
		t.Helper()
		exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind) VALUES ($1, $2, $3, 1, 'succeeded', $4)`, id, script, version, trigger)
	}
	exec(`INSERT INTO projects (id, name, status, created_by) VALUES ('prj_1', 'Website', 'active', 'ann@example.com'), ('prj_2', 'Shop', 'active', 'ann@example.com')`)
	exec(`UPDATE projects SET parent_id = 'prj_1' WHERE id = 'prj_2'`)
	exec(`INSERT INTO script_schedules (script_id, cron_spec, timezone) VALUES ($1, '0 7 * * *', 'UTC')`, script)
	exec(`INSERT INTO project_budget_changes (log_id, item_kind, item_id) VALUES ('agr_time', 'project', 'prj_1')`)
	run("sr_before", "schedule")

	require.NoError(t, Run(db), "apply 000439")
	// What v1.201.0 writes beside this release.
	run("sr_beside", "data")
	exec(`INSERT INTO project_budget_changes (log_id, item_kind, item_id) VALUES ('agr_time', 'project', 'prj_2')`)
	exec(`INSERT INTO project_budget_due (log_id, item_id, item_kind, first_at, last_at) VALUES ('agr_time', 'prj_1', 'project', NOW(), NOW())`)
	assert.Equal(t, ",", said(`SELECT string_agg(run_id, ',') FROM project_budget_changes`), "no run")
	assert.Equal(t, "schedule", said(`SELECT string_agg(kind, ',') FROM script_handlers`))

	handler := said(`INSERT INTO script_project_handlers (script_id, project_id, sub_projects, events) VALUES ($1, 'prj_1', TRUE, '{state,late}') RETURNING id::text`, script)
	exec(`INSERT INTO script_project_handlers (script_id, events, enabled) VALUES ($1, '{state}', FALSE)`, script)
	exec(`INSERT INTO script_project_handlers (script_id, project_id, events) VALUES ($1, 'prj_1', '{state}')`, script)
	for _, c := range []struct{ project, happened, want string }{
		{"prj_1", "{state}", "2"}, {"prj_2", "{state}", "1"}, {"prj_2", "{archived,late}", "1"}, {"prj_2", "{comment}", "0"}, {"prj_1", "{}", "0"}, {"prj_9", "{state}", "0"},
	} {
		assert.Equal(t, c.want, said(`SELECT COUNT(*)::text FROM project_handlers_for($1, $2)`, c.project, c.happened), "%v", c)
	}
	assert.Equal(t, handler+" late", said(`SELECT handler_id || ' ' || event FROM project_handlers_for('prj_2', '{archived,late,state}')`), "the first of what happened that it runs for")
	assert.Equal(t, "Every project,Website,Website", said(`SELECT string_agg(target, ',' ORDER BY target) FROM script_handlers WHERE kind = 'project'`))
	run("sr_new", "project")
	exec(`INSERT INTO script_project_runs (run_id, project_id, handler_id) VALUES ('sr_new', 'prj_1', $1)`, handler)
	exec(`DELETE FROM projects WHERE parent_id = 'prj_1'`)
	exec(`DELETE FROM projects WHERE id = 'prj_1'`)
	assert.Equal(t, "1", said(`SELECT COUNT(*)::text FROM script_project_handlers`), "the handlers of a project go with it")

	before()
	assert.Equal(t, "sr_before schedule,sr_beside data,sr_new tool", said(`SELECT string_agg(id || ' ' || trigger_kind, ',' ORDER BY id) FROM script_runs`))
	assert.Equal(t, "schedule", said(`SELECT string_agg(kind, ',') FROM script_handlers`))
	require.NoError(t, Run(db), "and up again")
	run("sr_again", "project")
}
