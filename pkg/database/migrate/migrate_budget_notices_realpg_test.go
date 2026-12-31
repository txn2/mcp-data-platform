package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// budgetNoticesVersion is the migration under test: notices about a budget are a
// category of their own, and each budget has the percentages people are told at
// (#3738).
const budgetNoticesVersion = 436

// TestMigrationsAgainstRealPostgres_BudgetNotices reads after 000436 what
// v1.201.0 left: a budget is told at 80% and 100%, a person with every kind of
// email off, or every kind in the daily digest, has the same for budgets, and
// anyone else has the default, which is no stored value.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_BudgetNotices(t *testing.T) {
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
			if at < budgetNoticesVersion {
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
	// Every kind there was in one mode, with what the person chose since on top.
	for _, p := range [][3]any{
		{"off@example.com", "off", "{}"}, {"daily@example.com", "daily", "{}"}, {"mixed@example.com", "off", `{"share": "immediate"}`},
	} {
		exec(`INSERT INTO user_notification_prefs (email, category_modes) SELECT $1, jsonb_object_agg(c, $2::text) || $3::jsonb
			FROM unnest(ARRAY['share', 'comment', 'mention', 'approval', 'alert', 'message',
				'script_run', 'connection_auth', 'review_queue', 'verification', 'channel']) AS c`, p[0], p[1], p[2])
	}
	exec(`INSERT INTO user_notification_prefs (email, category_modes) VALUES ('some@example.com', '{"share": "off"}')`)
	exec(`INSERT INTO attribute_groups (id, key, label, kinds, is_log) VALUES ('agr_time', 'log/time', 'Time', '{log_entry}', TRUE)`)
	exec(`INSERT INTO project_logs (group_id, on_kinds) VALUES ('agr_time', '{work_item}')`)

	said := func(q string, args ...any) string {
		t.Helper()
		var s sql.NullString
		require.NoError(t, db.QueryRowContext(t.Context(), q, args...).Scan(&s))
		return s.String
	}
	mode := func(email string) string {
		t.Helper()
		return said(`SELECT category_modes->>'budget' FROM user_notification_prefs WHERE email = $1`, email)
	}
	require.NoError(t, Run(db), "apply 000436")
	assert.Equal(t, "{80,100}", said(`SELECT tell::text FROM project_logs WHERE group_id = 'agr_time'`))
	assert.Equal(t, "off", mode("off@example.com"))
	assert.Equal(t, "daily", mode("daily@example.com"))
	for _, email := range []string{"mixed@example.com", "some@example.com"} {
		assert.Empty(t, mode(email), "%s chose kind by kind, so a new kind takes the default", email)
	}

	before()
	assert.Empty(t, mode("off@example.com"))
	require.NoError(t, Run(db), "and up again")
	assert.Equal(t, "off", mode("off@example.com"))
}
