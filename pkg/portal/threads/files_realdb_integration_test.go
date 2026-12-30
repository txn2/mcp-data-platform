//go:build integration

package threads

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestFormatRealDB: a comment with no format, written before the upgrade or by
// the release before beside this one, reads as its page showed it (#3596).
func TestFormatRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := &postgresThreadStore{db: db}
	run := func(q string, args ...any) {
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	run(`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Stores', 'x')`)
	for _, id := range []string{"kp_item", "kp_page"} {
		run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES ($1, $1, $1, '', 'p1')`, id)
	}
	run(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp_item', 'p1', 'work_item', 4)`)
	open := func(id, page, format string) {
		e := say(id+"-1", id, "lena")
		e.Format, e.Body = format, "a * b_c_d <br>\nnext"
		_, err := s.CreateThread(ctx, Thread{ID: id, Kind: ThreadKindComment, TargetType: "knowledge_page", KnowledgePageID: page, AuthorID: "lena", AuthorEmail: "lena@example.com"}, e)
		require.NoError(t, err)
	}
	for _, c := range []struct{ id, page, stored, read string }{
		{"old-item", "kp_item", "", FormatPlain},
		{"old-page", "kp_page", "", FormatMarkdown},
		{"new-item", "kp_item", FormatMarkdown, FormatMarkdown},
	} {
		open(c.id, c.page, c.stored)
		got, err := s.GetEvent(ctx, c.id, c.id+"-1")
		require.NoError(t, err)
		assert.Equal(t, c.read, got.Format, c.id)
		assert.Equal(t, "a * b_c_d <br>\nnext", got.Body, "the text is as it was typed")
	}
	edited, err := s.EditEvent(ctx, EventEdit{ThreadID: "old-item", EventID: "old-item-1", Body: "*still plain*", EditorEmail: "lena@example.com"})
	require.NoError(t, err)
	assert.Equal(t, FormatPlain, edited.Format, "an edit keeps how the comment reads")
}

// TestFilesRealDB: a message's files are kept with it in one write, and leave
// the list of uploads that wait to be posted (#3595).
func TestFilesRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := &postgresThreadStore{db: db}
	run := func(q string, args ...any) {
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	count := func(q string) int {
		var n int
		require.NoError(t, db.QueryRowContext(ctx, q).Scan(&n))
		return n
	}
	run(`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp1', 'kp1', 'Plan', '')`)
	run(`INSERT INTO portal_thread_uploads (resource_id, page_id, uploaded_by) VALUES ('r1', 'kp1', 'lena@example.com'), ('r9', 'kp1', 'lena@example.com')`)
	first := say("e1", "t1", "lena")
	first.Files = []EventFile{{ResourceID: "r1", Name: "plan.pdf"}, {ResourceID: "r2", Name: "costs.csv"}, {ResourceID: "r1", Name: "plan.pdf"}}
	_, err := s.CreateThread(ctx, Thread{ID: "t1", Kind: ThreadKindComment, TargetType: "knowledge_page", KnowledgePageID: "kp1", AuthorID: "lena", AuthorEmail: "lena@example.com"}, first)
	require.NoError(t, err)
	assert.Equal(t, 2, count(`SELECT count(*) FROM portal_thread_files WHERE page_id = 'kp1' AND event_id = 'e1' AND added_by = 'lena@example.com'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM portal_thread_uploads`), "the one that was not posted still waits")

	run(`DELETE FROM portal_threads WHERE id = 't1'`)
	assert.Equal(t, 2, count(`SELECT count(*) FROM portal_thread_files WHERE event_id IS NULL`), "the page still names what was attached to it")
	run(`DELETE FROM portal_knowledge_pages WHERE id = 'kp1'`)
	assert.Zero(t, count(`SELECT count(*) FROM portal_thread_files`)+count(`SELECT count(*) FROM portal_thread_uploads`))
}
