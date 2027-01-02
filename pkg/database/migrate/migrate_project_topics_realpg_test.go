package migrate

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectTopicsVersion is the migration under test: the topics of a project's
// Discussions (#3597).
const projectTopicsVersion = 443

// TestMigrationsAgainstRealPostgres_ProjectTopics takes a database of v1.201.1
// with conversations over 000443 and back: what that release writes beside this
// one is taken as before, a topic is written, and the way back leaves the
// conversations and takes the topics.
//
// The file sorts before migrate_realpg_test.go, which runs last and hands the
// template database a clean schema at head (see migrate_output_key).
func TestMigrationsAgainstRealPostgres_ProjectTopics(t *testing.T) {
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
			if at < projectTopicsVersion {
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
	refused := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), q, args...)
		require.ErrorContains(t, err, "violates check constraint", q)
	}
	said := func(q string, args ...any) string {
		t.Helper()
		var s sql.NullString
		require.NoError(t, db.QueryRowContext(t.Context(), q, args...).Scan(&s))
		return s.String
	}
	// v1.201.1 writes a thread, its first message and its files so.
	const thread = `INSERT INTO portal_threads (id, kind, target_type, asset_id, collection_id, prompt_id, knowledge_page_id, title, author_id, author_email, status)
		VALUES ($1, 'comment', $2, $3, NULL, NULL, $4, '', 'u1', 'ann@example.com', 'open')`
	const event = `INSERT INTO portal_thread_events (id, thread_id, event_type, body, author_id, author_email) VALUES ('e_' || $1::text, $1, 'comment', 'What was said', 'u1', 'ann@example.com')`
	const upload = `INSERT INTO portal_thread_uploads (resource_id, page_id, uploaded_by) VALUES ($1, 'kp_1', 'ann@example.com')`
	const file = `INSERT INTO portal_thread_files (page_id, event_id, resource_id, name) VALUES ('kp_1', $1, $2, 'plan.pdf')`
	last := func(at string) {
		t.Helper()
		for _, c := range [][]any{{"general_" + at, "standalone", nil, nil}, {"asset_" + at, "asset", "a1", nil}, {"page_" + at, "knowledge_page", nil, "kp_1"}} {
			exec(thread, c...)
			exec(event, c[0])
		}
		exec(upload, "up_"+at)
		exec(file, "e_page_"+at, "file_"+at)
	}
	exec(`INSERT INTO projects (id, name, status, created_by) VALUES ('prj_1', 'Website', 'active', 'ann@example.com')`)
	exec(`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, size_bytes) VALUES ('a1', 'u1', 'Plan', 'text/html', 'b', 'k', 1)`)
	exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp_1', 'plan', 'Plan', 'x'), ('kp_2', 'work', 'Work', 'x')`)
	last("before")

	require.NoError(t, Run(db), "apply 000443")
	last("beside")
	refused(thread, "none", "asset", nil, nil)
	refused(thread, "two", "asset", "a1", "kp_1")
	const topic = `INSERT INTO portal_threads (id, kind, target_type, project_id, asset_id, title, tags, author_id, author_email) VALUES ($1, 'comment', 'project', $2, $3, $4, '{hero}', 'u1', 'ann@example.com')`
	exec(topic, "topic", "prj_1", nil, "Slate")
	exec(event, "topic")
	refused(topic, "no-title", "prj_1", nil, "")
	refused(topic, "no-project", nil, nil, "Slate")
	refused(topic, "an-asset-too", "prj_1", "a1", "Slate")
	exec(`INSERT INTO portal_thread_work (thread_id, page_id, event_id) VALUES ('topic', 'kp_2', 'e_topic')`)
	exec(`INSERT INTO project_topic_news (project_id, email, news) VALUES ('prj_1', 'ann@example.com', 'mine')`)
	exec(`INSERT INTO portal_thread_uploads (resource_id, project_id, uploaded_by) VALUES ('up_topic', 'prj_1', 'ann@example.com')`)
	exec(`INSERT INTO portal_thread_files (project_id, event_id, resource_id, name) VALUES ('prj_1', 'e_topic', 'file_topic', 'slate.png')`)
	refused(`INSERT INTO portal_thread_uploads (resource_id, page_id, project_id, uploaded_by) VALUES ('up_both', 'kp_1', 'prj_1', 'ann@example.com')`)
	// One of neither waits to be sent in General (#3768), which the way back takes along.
	exec(`INSERT INTO portal_thread_uploads (resource_id, uploaded_by) VALUES ('up_general', 'ann@example.com')`)
	exec(`INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key) VALUES ('m_general', 'general', 1, 1, 'ann@example.com', 'Hello', 'k')`)

	const kept = `asset_before,asset_beside,general_before,general_beside,page_before,page_beside`
	before()
	assert.Equal(t, kept, said(`SELECT string_agg(id, ',' ORDER BY id) FROM portal_threads`))
	assert.Equal(t, "file_before,file_beside", said(`SELECT string_agg(resource_id, ',' ORDER BY resource_id) FROM portal_thread_files`))
	assert.Equal(t, "up_before,up_beside", said(`SELECT string_agg(resource_id, ',' ORDER BY resource_id) FROM portal_thread_uploads`))
	last("again")

	require.NoError(t, Run(db), "and up again")
	exec(topic, "topic", "prj_1", nil, "Slate")
	exec(`DELETE FROM projects WHERE id = 'prj_1'`)
	assert.Equal(t, "0", said(`SELECT COUNT(*)::text FROM portal_threads WHERE target_type = 'project'`), "the topics of a project go with it")
}
