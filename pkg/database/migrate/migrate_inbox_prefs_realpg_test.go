package migrate

import (
	"database/sql"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// inboxPrefsVersion is the migration under test: the Inbox keeps every
// notification and email preferences are per category (#2906).
const inboxPrefsVersion = 288

// TestMigrationsAgainstRealPostgres_InboxPrefs writes preferences and
// notifications in the shape v1.174 left them and reads them after 000288.
// Each person keeps what they chose: Mode Off is Off for every category,
// a switch turned off is Off for its category, Daily is Daily for every
// category that was on; every notification is shown from when it was
// written.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_InboxPrefs(t *testing.T) {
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
	require.NoError(t, Steps(db, inboxPrefsVersion-1), "migrate to the prior revision")

	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO user_notification_prefs (email, mode, shares_enabled, comments_enabled, mentions_enabled)
	      VALUES ('off@example.com', 'off', TRUE, TRUE, TRUE),
	             ('daily@example.com', 'daily', TRUE, FALSE, TRUE),
	             ('now@example.com', 'immediate', FALSE, TRUE, TRUE)`)
	exec(`INSERT INTO notifications (recipient, category, payload, status, created_at)
	      VALUES ('now@example.com', 'share', '{}', 'sent', NOW() - INTERVAL '3 days')`)

	require.NoError(t, Steps(db, 1), "apply 000288")

	modes := func(email string) map[string]string {
		t.Helper()
		var raw []byte
		require.NoError(t, db.QueryRowContext(t.Context(),
			`SELECT category_modes FROM user_notification_prefs WHERE email = $1`, email).Scan(&raw))
		out := map[string]string{}
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}
	off := modes("off@example.com")
	assert.Len(t, off, 10, "every category is stored")
	for c, m := range off {
		assert.Equal(t, "off", m, "Mode Off is Off for %s", c)
	}
	_, hasAccount := off["account"]
	assert.False(t, hasAccount, "account email is always sent and is not stored")

	daily := modes("daily@example.com")
	assert.Equal(t, "off", daily["comment"], "a switch turned off is Off for its category")
	assert.Equal(t, "daily", daily["share"])
	assert.Equal(t, "daily", daily["alert"], "Daily is Daily for every category that was on")

	now := modes("now@example.com")
	assert.Equal(t, "off", now["share"])
	assert.Equal(t, "immediate", now["comment"])
	assert.Equal(t, "immediate", now["channel"])

	var shownFromWritten bool
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT visible_at = created_at FROM notifications WHERE recipient = 'now@example.com'`).Scan(&shownFromWritten))
	assert.True(t, shownFromWritten, "a notification written before is shown from when it was written")
	exec(`INSERT INTO notifications (recipient, category, payload, status) VALUES ('off@example.com', 'share', '{}', 'inbox')`)

	require.NoError(t, Steps(db, -1), "000288 goes down")
	var mode string
	var shares, comments bool
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT mode, shares_enabled, comments_enabled FROM user_notification_prefs WHERE email = 'daily@example.com'`).
		Scan(&mode, &shares, &comments))
	assert.Equal(t, "daily", mode)
	assert.True(t, shares)
	assert.False(t, comments)
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT mode FROM user_notification_prefs WHERE email = 'off@example.com'`).Scan(&mode))
	assert.Equal(t, "off", mode)

	require.NoError(t, Steps(db, 1), "and up again")
	assert.Equal(t, "off", modes("daily@example.com")["comment"], "a second up keeps the choices")
}
