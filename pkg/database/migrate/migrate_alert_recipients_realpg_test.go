package migrate

import (
	"database/sql"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// alertRecipientsVersion is the migration under test: every alert takes one
// recipients object of people, personas and channels (#2909).
const alertRecipientsVersion = 289

// TestMigrationsAgainstRealPostgres_AlertRecipients writes each alert's
// settings in the shape v1.174 left them and reads them after 000289: every
// alert's people, channels and personas read back as they were, platform
// feedback's posting personas stay put, and the other settings are kept.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_AlertRecipients(t *testing.T) {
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
	require.NoError(t, Steps(db, alertRecipientsVersion-1), "migrate to the prior revision")

	before := map[string]string{
		"review_queue_alert":    `{"enabled":true,"cooldown_hours":24,"recipients":["a@example.com"],"channels":["ops"]}`,
		"approval_queue_alert":  `{"enabled":true,"recipients":[]}`,
		"connection_auth_alert": `{"enabled":true,"escalate_after_hours":12,"recipients":["b@example.com"]}`,
		"script_run_alert":      `{"channels":["ops","eng"]}`,
		"storage":               `{"channels":["ops"],"history_days":90}`,
		"webhook_alert":         `{"channels":[]}`,
		"appdb_health":          `{"channels":["db"],"interval_seconds":300}`,
		"api_changes":           `{"channels":["api"]}`,
		"platform_feedback":     `{"enabled":true,"channels":["ops"],"personas":["analyst"]}`,
		"general_feedback":      `{"personas":["admin"],"recipients":["c@example.com"],"channels":["ops"],"acknowledge_author":true}`,
		"smtp":                  `{"host":"mail.example.com"}`,
	}
	for section, value := range before {
		_, err := db.ExecContext(t.Context(), `INSERT INTO platform_settings (section, value) VALUES ($1, $2)`, section, value)
		require.NoError(t, err, section)
	}

	require.NoError(t, Steps(db, 1), "apply 000289")

	read := func(section string) map[string]any {
		t.Helper()
		var raw []byte
		require.NoError(t, db.QueryRowContext(t.Context(),
			`SELECT value FROM platform_settings WHERE section = $1`, section).Scan(&raw))
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}
	routing := func(people, personas, channels []any) map[string]any {
		return map[string]any{"people": people, "personas": personas, "channels": channels}
	}
	none := []any{}
	want := map[string]map[string]any{
		"review_queue_alert":    routing([]any{"a@example.com"}, none, []any{"ops"}),
		"approval_queue_alert":  routing(none, none, none),
		"connection_auth_alert": routing([]any{"b@example.com"}, none, none),
		"script_run_alert":      routing(none, none, []any{"ops", "eng"}),
		"storage":               routing(none, none, []any{"ops"}),
		"webhook_alert":         routing(none, none, none),
		"appdb_health":          routing(none, none, []any{"db"}),
		"api_changes":           routing(none, none, []any{"api"}),
		"platform_feedback":     routing(none, none, []any{"ops"}),
		"general_feedback":      routing([]any{"c@example.com"}, []any{"admin"}, []any{"ops"}),
	}
	for section, r := range want {
		got := read(section)
		assert.Equal(t, r, got["recipients"], "%s's recipients", section)
		_, hasChannels := got["channels"]
		assert.False(t, hasChannels, "%s keeps no channels list of its own", section)
	}
	assert.Equal(t, 24.0, read("review_queue_alert")["cooldown_hours"], "the other settings are kept")
	assert.Equal(t, 90.0, read("storage")["history_days"])
	assert.Equal(t, []any{"analyst"}, read("platform_feedback")["personas"], "who may post stays put")
	_, gfPersonas := read("general_feedback")["personas"]
	assert.False(t, gfPersonas, "General feedback's personas moved into its recipients")
	assert.Equal(t, true, read("general_feedback")["acknowledge_author"])
	assert.Equal(t, "mail.example.com", read("smtp")["host"], "a section that is not an alert is untouched")

	require.NoError(t, Steps(db, -1), "000289 goes down")
	review := read("review_queue_alert")
	assert.Equal(t, []any{"a@example.com"}, review["recipients"])
	assert.Equal(t, []any{"ops"}, review["channels"])
	general := read("general_feedback")
	assert.Equal(t, []any{"admin"}, general["personas"])
	assert.Equal(t, []any{"c@example.com"}, general["recipients"])
	assert.Equal(t, []any{"ops", "eng"}, read("script_run_alert")["channels"])

	require.NoError(t, Steps(db, 1), "and up again")
	assert.Equal(t, want["general_feedback"], read("general_feedback")["recipients"], "a second up carries the lists over again")
}
