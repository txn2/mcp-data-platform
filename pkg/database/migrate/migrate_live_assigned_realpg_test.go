package migrate

import (
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// liveVersion and desktopAlertsVersion are the migrations under test: the triggers
// that tell an open page what changed (#3601), and the choices for desktop alerts
// with the type of notification for assigned work (#3752, #3756).
const (
	liveVersion          = 447
	desktopAlertsVersion = 448
)

// TestMigrationsAgainstRealPostgres_LiveAndAssigned reads what the two leave of
// v1.201.1: a person with every kind of email off, or in the daily digest, has the
// same for assigned work and anyone else the default; and what the release before
// writes while both run is told on the channel, with no text.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_LiveAndAssigned(t *testing.T) {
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
	before := func(version uint) {
		t.Helper()
		for {
			at, _, err := Version(db)
			require.NoError(t, err)
			if at < version {
				return
			}
			require.NoError(t, Steps(db, -1), "back to the revision before it")
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err, q)
	}
	mode := func(email string) string {
		t.Helper()
		var s sql.NullString
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT category_modes->>'assigned' FROM user_notification_prefs WHERE email = $1`, email).Scan(&s))
		return s.String
	}

	before(liveVersion)
	for _, p := range [][3]any{
		{"off@example.com", "off", "{}"}, {"daily@example.com", "daily", "{}"}, {"mixed@example.com", "off", `{"share": "immediate"}`},
	} {
		exec(`INSERT INTO user_notification_prefs (email, category_modes) SELECT $1, jsonb_object_agg(c, $2::text) || $3::jsonb
			FROM unnest(ARRAY['share', 'comment', 'mention', 'approval', 'alert', 'message', 'budget',
				'script_run', 'connection_auth', 'review_queue', 'verification', 'channel']) AS c`, p[0], p[1], p[2])
	}
	exec(`INSERT INTO user_notification_prefs (email, category_modes) VALUES ('some@example.com', '{"share": "off"}')`)
	require.NoError(t, Run(db), "apply both")
	assert.Equal(t, "off", mode("off@example.com"))
	assert.Equal(t, "daily", mode("daily@example.com"))
	for _, email := range []string{"mixed@example.com", "some@example.com"} {
		assert.Empty(t, mode(email), "%s chose kind by kind, so a new kind takes the default", email)
	}

	listener := pq.NewListener(dsn, time.Second, time.Minute, nil)
	defer func() { _ = listener.Close() }()
	require.NoError(t, listener.Listen("portal_live"))
	told := func() map[string]any {
		t.Helper()
		select {
		case n := <-listener.Notify:
			var out map[string]any
			require.NoError(t, json.Unmarshal([]byte(n.Extra), &out), n.Extra)
			return out
		case <-time.After(10 * time.Second):
			t.Fatal("nothing was told")
			return nil
		}
	}
	// As the release before writes them.
	exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp1', 'kp1', 'How we count sales', '')`)
	exec(`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) VALUES ('t1', 'comment', 'knowledge_page', 'kp1', 'sam', 'sam@example.com')`)
	exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES ('e1', 't1', 'comment', 'sam', 'sam@example.com', 'the price is agreed')`)
	assert.Equal(t, map[string]any{"on": "knowledge_page:kp1", "thread": "t1"}, told())
	exec(`INSERT INTO notifications (id, recipient, category, payload, status) VALUES (7, 'channel:news', 'channel', '{"message":"to a channel"}', 'inbox'),
		(8, 'dana@example.com', 'mention', '{"message":"to a person"}', 'inbox')`)
	assert.Equal(t, map[string]any{"to": "dana@example.com", "note": 8.0, "wait_ms": 0.0}, told())
	exec(`UPDATE notifications SET read_at = NOW()`)
	assert.Equal(t, map[string]any{"to": "dana@example.com"}, told())
	// The send worker's own bookkeeping is no news.
	exec(`UPDATE notifications SET attempts = attempts + 1, status = 'sent'`)
	exec(`INSERT INTO notifications (recipient, category, payload, status) VALUES ('dana@example.com', 'assigned', '{"assigned":{"call":"c1"}}', 'inbox')`)
	assert.Contains(t, told(), "note")

	before(desktopAlertsVersion)
	assert.Empty(t, mode("off@example.com"))
	var left int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM notifications WHERE category = 'assigned'`).Scan(&left))
	assert.Zero(t, left, "the release before cannot show them")
	before(liveVersion)
	exec(`UPDATE notifications SET read_at = NULL`)
	require.NoError(t, Run(db), "and up again")
	assert.Equal(t, "off", mode("off@example.com"))
}
