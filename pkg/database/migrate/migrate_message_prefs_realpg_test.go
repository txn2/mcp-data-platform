package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// messagePrefsVersion is the migration under test: messages to people by name
// are a category of their own (#3044).
const messagePrefsVersion = 309

// TestMigrationsAgainstRealPostgres_MessagePrefs writes preferences in the
// shape v1.183 left them and reads them after 000309: a person with every
// kind of email off, or every kind in the daily digest, has the same for
// messages, and anyone else has the default, which is no stored value.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_MessagePrefs(t *testing.T) {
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
	require.NoError(t, Steps(db, messagePrefsVersion-1), "migrate to the prior revision")

	// Every kind there was in one mode, with what the person chose since on top.
	const every = `INSERT INTO user_notification_prefs (email, category_modes) SELECT $1, jsonb_object_agg(c, $2::text) || $3::jsonb
		FROM unnest(ARRAY['share', 'comment', 'mention', 'approval', 'alert',
			'script_run', 'connection_auth', 'review_queue', 'verification', 'channel']) AS c`
	for _, p := range [][3]any{
		{"off@example.com", "off", "{}"}, {"daily@example.com", "daily", "{}"}, {"mixed@example.com", "off", `{"share": "immediate"}`},
	} {
		_, err = db.ExecContext(t.Context(), every, p[0], p[1], p[2])
		require.NoError(t, err)
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO user_notification_prefs (email, category_modes) VALUES
		('some@example.com', '{"share": "off"}'),
		('none@example.com', '{}')`)
	require.NoError(t, err)

	mode := func(email string) string {
		t.Helper()
		var m sql.NullString
		require.NoError(t, db.QueryRowContext(t.Context(),
			`SELECT category_modes->>'message' FROM user_notification_prefs WHERE email = $1`, email).Scan(&m))
		return m.String
	}
	require.NoError(t, Steps(db, 1), "apply 000309")
	assert.Equal(t, "off", mode("off@example.com"))
	assert.Equal(t, "daily", mode("daily@example.com"))
	for _, email := range []string{"mixed@example.com", "some@example.com", "none@example.com"} {
		assert.Empty(t, mode(email), "%s chose kind by kind, so a new kind takes the default", email)
	}

	require.NoError(t, Steps(db, -1), "000309 goes down")
	assert.Empty(t, mode("off@example.com"))
	require.NoError(t, Steps(db, 1), "and up again")
	assert.Equal(t, "off", mode("off@example.com"))
}
