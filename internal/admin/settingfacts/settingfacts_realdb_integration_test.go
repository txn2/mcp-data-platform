//go:build integration

package settingfacts

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const scriptID, otherScript, version1 = "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2", "00000000-0000-0000-0000-0000000000b1"

func filled(t *testing.T, statements ...string) (Facts, *sql.DB) {
	t.Helper()
	db := testdb.New(t)
	for _, s := range statements {
		_, err := db.ExecContext(t.Context(), s)
		require.NoError(t, err, s)
	}
	return Facts{DB: db}, db
}

const scripts = `INSERT INTO scripts (id, name, display_name, is_form) VALUES
	('` + scriptID + `', 'daily-prices', 'Daily price update', false), ('` + otherScript + `', 'contact', 'Contact form', true)`

func TestRealDB_Email(t *testing.T) {
	f, _ := filled(t,
		`INSERT INTO notification_channels (name, kind) VALUES ('ops', 'slack'), ('list', 'email')`,
		`INSERT INTO notifications (recipient, category, channel, status, last_error, sent_at, created_at) VALUES
		 ('dana@example.com', 'share', '', 'sent', '', now() - interval '3 hours', now() - interval '3 hours'),
		 ('dana@example.com', 'share', '', 'failed', 'x', NULL, now() - interval '4 hours'),
		 ('dana@example.com', 'share', '', 'failed', 'gomail: 535 5.7.8 authentication failed for user', NULL, now() - interval '2 hours'),
		 ('', 'share', 'list', 'failed', 'dial tcp: connection refused', NULL, now() - interval '1 hours'),
		 ('', 'share', 'ops', 'failed', 'not an email', NULL, now()),
		 ('sam@example.com', 'share', '', 'pending', '', NULL, now()),
		 ('sam@example.com', 'share', '', 'failed', 'old', NULL, now() - interval '9 days')`,
		`INSERT INTO config_changelog (key, action, changed_by, kind, fields) VALUES
		 ('smtp', 'set', 'dana@example.com', 'setting', '{password}'), ('smtp', 'set', 'sam@example.com', 'setting', '{host}')`)
	got, err := f.Email(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, got.Sent)
	assert.Equal(t, 3, got.NotSent)
	assert.Equal(t, 2, got.NotSentInARow)
	assert.Equal(t, 1, got.Waiting)
	assert.Equal(t, "dana@example.com", got.PasswordChangedBy)
	assert.NotEmpty(t, got.Failure)
	assert.NotContains(t, got.Reason, "dial tcp", "the mail server's own words stay in the log")
}

func TestRealDB_ChannelsAndWhoTurnedEmailOff(t *testing.T) {
	f, _ := filled(t, scripts,
		`INSERT INTO notification_channels (name, kind) VALUES ('ops', 'slack'), ('list', 'email'), ('quiet', 'slack')`,
		`INSERT INTO platform_settings (section, value) VALUES ('script_run_alert', '{"recipients":{"people":[],"channels":["ops"]}}'), ('maps', '{"regions":[]}')`,
		`INSERT INTO notifications (recipient, category, channel, status, last_error, sent_at, created_at, payload) VALUES
		 ('', 'alert', 'ops', 'sent', '', now(), now() - interval '5 minutes', '{"document":{"source":{"script":"mcp:script:`+scriptID+`"}}}'),
		 ('', 'alert', 'ops', 'pending', '', NULL, now(), '{}'),
		 ('', 'alert', 'list', 'failed', '535 authentication failed for relay-user', NULL, now(), '{}')`,
		`INSERT INTO user_notification_prefs (email, category_modes) VALUES ('sam@example.com', '{"shares":"off"}'), ('dana@example.com', '{}')`)
	got, err := f.Channels(t.Context())
	require.NoError(t, err)
	by := map[string]Channel{}
	for _, c := range got {
		by[c.Name] = c
	}
	require.Len(t, by, 3)
	assert.Equal(t, 1, by["ops"].Waiting)
	assert.NotNil(t, by["ops"].LastDelivered)
	assert.Nil(t, by["ops"].NotDelivered)
	assert.Equal(t, []Use{{Kind: "script", ID: scriptID, Name: "Daily price update"}, {Kind: "setting", ID: "script_run_alert"}}, by["ops"].UsedBy)
	require.NotNil(t, by["list"].NotDelivered)
	assert.NotContains(t, by["list"].NotDelivered.Reason, "relay-user")
	assert.Empty(t, by["quiet"].UsedBy)

	off, err := f.EmailOff(t.Context())
	require.NoError(t, err)
	assert.NotContains(t, off, "dana@example.com")
}

func TestRealDB_Queues(t *testing.T) {
	f, _ := filled(t, scripts,
		`INSERT INTO approval_requests (id, subject_kind, script_id, purpose, version, source_sha256, requester_email, created_at, status) VALUES
		 ('a1', 'script_version', '`+scriptID+`', 'form_public', 4, 'x', 'dana@example.com', now() - interval '2 days', 'pending'),
		 ('a2', 'script_version', '`+otherScript+`', 'form_public', 1, 'x', 'dana@example.com', now(), 'pending'),
		 ('a3', 'script_version', '`+otherScript+`', 'form_public', 2, 'x', 'dana@example.com', now(), 'approved')`,
		`INSERT INTO access_requests (id, target_type, target_id, requester_id, requester_email, expires_at) VALUES
		 ('r1', 'asset', 'x', 'u', 'dana@example.com', now() + interval '1 day'), ('r2', 'asset', 'y', 'u', 'dana@example.com', now() - interval '1 day')`,
		`INSERT INTO connection_auth_alerts (connection_kind, connection_name, revoked_at, authorized_by) VALUES ('api', 'crm', now(), 'dana@example.com')`,
		`INSERT INTO alert_conditions (key, family, level, title, since, updated_at) VALUES
		 ('storage:database:used', 'storage', 'warning', 'Database is 82% full', now(), now()), ('webhook:x', 'webhook', 'critical', 'x', now(), now())`)
	ctx := t.Context()
	q, err := f.Approvals(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, q.Waiting)
	require.Len(t, q.First, 2)
	assert.Equal(t, "Daily price update", q.First[0].Name)
	assert.Equal(t, 4, q.First[0].Version)
	require.NotNil(t, q.Oldest)

	n, err := f.AccessRequests(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "a request that ran out does not wait")

	out, err := f.SignedOut(ctx)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, "dana@example.com", out[0].SignedInBy)

	over, err := f.Over(ctx, "storage")
	require.NoError(t, err)
	require.Len(t, over, 1)
	assert.Equal(t, "Database is 82% full", over[0].Title)
}

func TestRealDB_FailuresPostsReportsAndCatalogs(t *testing.T) {
	f, _ := filled(t, scripts,
		`INSERT INTO script_versions (id, script_id, version, source_code, author) VALUES ('`+version1+`', '`+scriptID+`', 1, 'x', 'dana@example.com')`,
		`INSERT INTO script_runs (id, script_id, script_version_id, status, trigger_kind, created_at, finished_at) VALUES
		 ('s1', '`+scriptID+`', '`+version1+`', 'failed', 'schedule', now(), now()),
		 ('s2', '`+scriptID+`', '`+version1+`', 'failed', 'schedule', now() - interval '9 days', now() - interval '9 days')`,
		`INSERT INTO portal_threads (id, kind, target_type, author_id, author_email, title, status) VALUES
		 ('t1', 'comment', 'standalone', 'u', 'dana@example.com', '', 'open'), ('t2', 'comment', 'standalone', 'u', 'dana@example.com', 'Answered', 'open')`,
		`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES
		 ('e1', 't1', 'comment', 'u', 'dana@example.com', 'The store list is missing two stores'), ('e2', 't2', 'comment', 'v', 'sam@example.com', 'Fixed')`,
		`INSERT INTO platform_feedback (id, trying_to, blocked_by, kind) VALUES ('p1', 'a', 'b', 'blocked')`,
		`INSERT INTO platform_feedback_reports (feedback_id, persona, reported_at) VALUES ('p1', 'analyst', now()), ('p1', 'analyst', now() - interval '1 day')`,
		`INSERT INTO api_catalogs (id, name, display_name) VALUES ('c1', 'shop', 'Shop API'), ('c2', 'crm', 'CRM')`,
		`INSERT INTO api_catalog_specs (catalog_id, spec_name, content, source_kind) VALUES ('c1', 'main', '{}', 'url')`,
		`INSERT INTO api_catalog_spec_watch (catalog_id, spec_name, refresh_interval_seconds) VALUES ('c1', 'main', 86400)`)
	ctx := t.Context()
	failed, err := f.Failures(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, failed.Runs, "a week is 7 days")
	assert.Equal(t, "Daily price update", failed.Automations[0].Name)

	posts, err := f.Posts(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, posts.Posts)
	assert.Equal(t, 1, posts.Unanswered)
	require.NotNil(t, posts.Newest)
	assert.Equal(t, "The store list is missing two stores", posts.Newest.Text)

	reports, err := f.Reports(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, reports.Reports)
	assert.Equal(t, 2, reports.Blocked)
	assert.Equal(t, []PersonaReports{{Persona: "analyst", Reports: 1}}, reports.Yesterday)

	catalogs, err := f.Catalogs(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, catalogs.Total)
	require.Len(t, catalogs.Checked, 1)
	assert.Equal(t, 86400, catalogs.Checked[0].EverySeconds)
}

func TestRealDB_SitesAndBotChecks(t *testing.T) {
	f, _ := filled(t, scripts,
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'shop', 'dana@example.com', 'dana@example.com')`,
		`INSERT INTO site_releases (id, site_id, number, file_count, total_bytes, manifest_sha256, created_by) VALUES
		 ('r1', 's1', 1, 12, 2048, 'x', 'dana@example.com'), ('r2', 's1', 2, 9, 4096, 'x', 'dana@example.com')`,
		`INSERT INTO site_retention_sweeps (mode, started_at, finished_at, releases) VALUES ('report', now(), now(), 3)`,
		`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit, bot_check)
		 VALUES ('`+otherScript+`', 'contact', '{POST}', 'bot_check', 30, 1, 1, 1, 1, 'default')`)
	got, err := f.Sites(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, got.Sites)
	assert.Equal(t, 12, got.LargestFiles)
	assert.EqualValues(t, 4096, got.LargestBytes)
	require.NotNil(t, got.LastCleanup)
	assert.Equal(t, 3, got.LastCleanup.Releases)

	uses, err := f.BotChecks(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string][]Use{"default": {{Kind: "form", ID: "contact", Name: "Contact form"}}}, uses)
}

func TestRealDB_KnowledgeIsThePendingSuggestions(t *testing.T) {
	f, db := filled(t)
	store := knowledge.NewMemoryInsightAdapter(memory.NewPostgresStore(db))
	for i, text := range []string{"The amount column is gross margin", "Stores close at 21:00", "Third", "Fourth"} {
		require.NoError(t, store.Insert(context.Background(), knowledge.Insight{
			ID: text, CapturedBy: "dana@example.com", Persona: "analyst", Source: "user", Category: "correction", InsightText: text,
			Confidence: "high", Status: knowledge.StatusPending,
		}))
		_, err := db.ExecContext(t.Context(), `UPDATE memory_records SET created_at = now() - make_interval(hours => $1) WHERE id = $2`, 9-i, text)
		require.NoError(t, err)
	}
	got, err := f.Knowledge(t.Context(), store)
	require.NoError(t, err)
	assert.Equal(t, 4, got.Waiting)
	require.Len(t, got.First, 3)
	assert.Equal(t, "dana@example.com", got.First[0].By)
	assert.Equal(t, "The amount column is gross margin", got.First[0].Name, "the oldest is first")
	assert.NotNil(t, got.Oldest)
}

func TestRealDB_Scanning(t *testing.T) {
	f, _ := filled(t, scripts,
		`UPDATE scripts SET source_code = 'def main(): return platform.scan(b"x")' WHERE id = '`+scriptID+`'`,
		`UPDATE scripts SET source_code = 'FORM = [{"name": "cv", "type": "file", "scan": True}]' WHERE id = '`+otherScript+`'`,
		`INSERT INTO scripts (name, source_code) VALUES ('only-says-so', '# platform.scan is not used here')`)
	got, err := f.Scanning(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Use{{Kind: "form", ID: otherScript, Name: "Contact form"}, {Kind: "script", ID: scriptID, Name: "Daily price update"}}, got)
}
