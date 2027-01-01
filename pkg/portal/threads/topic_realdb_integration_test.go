//go:build integration

package threads

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// topicStore is a store with the projects p1 and p2 and a topic of each,
// t1 and t2, that lena started and says "the slate sample" in.
func topicStore(t *testing.T) (*postgresThreadStore, *sql.DB) {
	t.Helper()
	db := testdb.New(t)
	s := &postgresThreadStore{db: db}
	_, err := db.Exec(`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Stores', 'x'), ('p2', 'Brand', 'x')`)
	require.NoError(t, err)
	for id, project := range map[string]string{"t1": "p1", "t2": "p2"} {
		first := say(id+"-1", id, "lena")
		first.Body = "Which floor: the slate sample or the oak one?"
		_, err := s.CreateThread(t.Context(), Thread{
			ID: id, Kind: ThreadKindComment, TargetType: targetTypeProject, ProjectID: project, Title: "Floor of the new store",
			Tags: []string{"floor", "design"}, AuthorID: "lena", AuthorEmail: "lena@example.com",
		}, first)
		require.NoError(t, err)
	}
	return s, db
}

// opens makes the caller of every read one who opens these projects.
func opens(t *testing.T, projects ...string) {
	t.Helper()
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: projects}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
}

func TestTopicRealDB(t *testing.T) {
	s, _ := topicStore(t)
	ctx := t.Context()
	got, err := s.GetThread(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, []string{"floor", "design"}, got.Tags)
	assert.Equal(t, "p1", got.ProjectID)
	assert.Equal(t, "p1", got.TargetID())
	assert.Equal(t, "project:p1", got.Place())
	assert.True(t, got.IsTopic())

	// A reply by somebody else leaves the topic open.
	_, err = s.AppendEvent(ctx, say("t1-2", "t1", "sam"))
	require.NoError(t, err)
	got, err = s.GetThread(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, ThreadStatusOpen, got.Status)

	// Its first message goes only with it; a reply is deleted, and back again.
	_, err = s.DeleteEvent(ctx, "t1", "t1-1", "lena@example.com")
	require.ErrorIs(t, err, ErrOpensTopic)
	gone, err := s.DeleteEvent(ctx, "t1", "t1-2", "sam@example.com")
	require.NoError(t, err)
	assert.False(t, gone)
	_, err = s.DeleteEvent(ctx, "t1", "t1-1", "lena@example.com")
	require.ErrorIs(t, err, ErrOpensTopic, "without a reply too")
	require.NoError(t, s.RestoreEvent(ctx, "t1", "t1-2", "sam@example.com"))

	// Closed, it takes nothing more until it is open again.
	closed, open := ThreadStatusResolved, ThreadStatusOpen
	require.NoError(t, s.UpdateThread(ctx, "t1", ThreadUpdate{Status: &closed}, "lena", "lena@example.com"))
	_, err = s.AppendEvent(ctx, say("t1-3", "t1", "sam"))
	require.ErrorIs(t, err, ErrTopicClosed)
	_, err = s.GetEvent(ctx, "t1", "t1-3")
	require.ErrorIs(t, err, ErrEventNotFound, "what was refused is not there")
	require.NoError(t, s.UpdateThread(ctx, "t1", ThreadUpdate{Status: &open}, "lena", "lena@example.com"))
	_, err = s.AppendEvent(ctx, say("t1-3", "t1", "sam"))
	require.NoError(t, err)

	// Knowledge learned from it leaves it open.
	linked, err := s.LinkInsight(ctx, []string{"t1"}, "ins_1", "sam", "sam@example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"t1"}, linked)
	got, err = s.GetThread(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, ThreadStatusOpen, got.Status)
}

// What was written in a project is found and counted by who opens it now, and
// by nobody else: whoever wrote it and left the team among them.
func TestTopicReachRealDB(t *testing.T) {
	s, _ := topicStore(t)
	ctx := t.Context()
	list := func(f ThreadFilter) (ids []string, total int) {
		t.Helper()
		got, total, err := s.ListThreads(ctx, f)
		require.NoError(t, err)
		for _, x := range got {
			ids = append(ids, x.ID)
		}
		return ids, total
	}
	for _, c := range []struct {
		name  string
		opens []string
		email string
		found []string
	}{
		{"a member of one project", []string{"p1"}, "sam@example.com", []string{"t1"}},
		{"who started both and is on one team", []string{"p2"}, "lena@example.com", []string{"t2"}},
		{"who started both and left", nil, "lena@example.com", nil},
		{"a person of another team", []string{"p9"}, "nia@example.com", nil},
	} {
		opens(t, c.opens...)
		own, err := s.SearchThreads(ctx, c.email, "slate sample", 10)
		require.NoError(t, err)
		assert.Empty(t, own, "%s: a topic is no feedback of who started it", c.name)
		ids, total := list(ThreadFilter{IncludeProjects: true, IncludeStandalone: true})
		assert.ElementsMatch(t, c.found, ids, c.name)
		assert.Len(t, c.found, total, "%s: the total says no more than the rows", c.name)
		ids, total = list(ThreadFilter{ProjectID: "p1"})
		assert.Len(t, ids, total, c.name)
		assert.NotContains(t, ids, "t2", c.name)
	}
}

// The release before this one writes on the same database during an upgrade.
// These are its statements, with the columns it names.
func TestLastReleaseWritesRealDB(t *testing.T) {
	_, db := topicStore(t)
	run := func(q string, args ...any) error {
		_, err := db.ExecContext(t.Context(), q, args...)
		return err //nolint:wrapcheck // the test reads it
	}
	require.NoError(t, run(`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp1', 'kp1', 'Plan', '')`))
	insert := `INSERT INTO portal_threads
		(id, kind, target_type, asset_id, collection_id, prompt_id, knowledge_page_id, anchor, target_version,
		 title, author_id, author_email, status, requires_resolution, validation_state, visibility)
		VALUES ($1, 'comment', $2, NULL, NULL, NULL, $3, NULL, NULL, '', 'lena', 'lena@example.com', 'open', FALSE, 'none', 'internal')`
	require.NoError(t, run(insert, "old-general", "standalone", nil))
	require.NoError(t, run(insert, "old-page", "knowledge_page", "kp1"))
	require.NoError(t, run(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES ('old-1', 'old-page', 'comment', 'lena', 'lena@example.com', 'x')`))
	require.NoError(t, run(`INSERT INTO portal_thread_uploads (resource_id, page_id, uploaded_by) VALUES ('r1', 'kp1', 'lena@example.com')`))
	require.NoError(t, run(`INSERT INTO portal_thread_files (page_id, event_id, resource_id, name, position, added_by) VALUES ('kp1', 'old-1', 'r1', 'plan.pdf', 0, 'lena@example.com')`))

	// What no release writes is still refused.
	require.Error(t, run(insert, "bad", "knowledge_page", nil))
	require.Error(t, run(insert, "bad", "project", nil))
	require.Error(t, run(`UPDATE portal_threads SET project_id = 'p1' WHERE id = 'old-page'`))
	require.Error(t, run(`UPDATE portal_threads SET title = '' WHERE id = 't1'`))
	require.Error(t, run(`INSERT INTO portal_thread_files (resource_id, name, position, added_by) VALUES ('r1', 'x', 0, 'x')`))

	// A project that is deleted takes its topics with it.
	require.NoError(t, run(`DELETE FROM projects WHERE id = 'p1'`))
	var left int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM portal_threads WHERE target_type = 'project'`).Scan(&left))
	assert.Equal(t, 1, left)
}
