//go:build integration

package conversations

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNamingMeRealDB: a comment on a project's work that names somebody waits
// for them until they write in its conversation, and is nobody else's to see
// (#3742).
func TestNamingMeRealDB(t *testing.T) {
	f := newInbox(t)
	run := func(q string, args ...any) {
		t.Helper()
		_, err := f.db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	run(`INSERT INTO projects (id, name, work_key, created_by) VALUES ('prj', 'Acme website', 'WEB', 'lena@example.com')`)
	run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES
		('wi', 'wi', 'Booking form', 'x', 'prj'), ('old', 'old', 'Old form', 'x', 'prj'), ('about', 'about', 'About', 'x', 'prj')`)
	run(`INSERT INTO project_work (page_id, project_id, kind, number, archived_at) VALUES ('wi', 'prj', 'work_item', 42, NULL), ('old', 'prj', 'work_item', 7, NOW())`)
	run(`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email, visibility, requires_resolution, status) VALUES
		('w1', 'comment', 'knowledge_page', 'wi', 'lena', 'lena@example.com', 'internal', FALSE, 'open'),
		('w2', 'comment', 'knowledge_page', 'wi', 'lena', 'lena@example.com', 'internal', FALSE, 'resolved'),
		('w3', 'comment', 'knowledge_page', 'old', 'lena', 'lena@example.com', 'internal', FALSE, 'open'),
		('w4', 'comment', 'knowledge_page', 'about', 'lena', 'lena@example.com', 'internal', FALSE, 'open')`)
	say := func(id, thread, who, body, at string) {
		run(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, created_at, metadata)
			VALUES ($1, $2, 'comment', split_part($3, '@', 1), $3, $4, $5::timestamptz, $6::jsonb)`, id, thread, who, body, at,
			map[bool]string{true: `{"mentions": ["priya@example.com"]}`, false: `{}`}[who == "lena@example.com"])
	}
	say("n1", "w1", "lena@example.com", "@priya@example.com is a phone number needed?", "2026-05-01")
	say("n2", "w1", "marcus@example.com", "I think so", "2026-05-02")
	say("n3", "w1", "lena@example.com", "@priya@example.com and a postal code?", "2026-05-03")
	say("n4", "w2", "lena@example.com", "@priya@example.com settled", "2026-05-04")
	say("n5", "w3", "lena@example.com", "@priya@example.com archived", "2026-05-05")
	say("n6", "w4", "lena@example.com", "@priya@example.com who reads this page?", "2026-05-06")
	run(`UPDATE portal_thread_events SET metadata = '{"mentions": ["priya@example.com"]}' WHERE id = 'e7'`)

	naming := func(who string) NamingMe {
		t.Helper()
		var out NamingMe
		require.Equal(t, http.StatusOK, f.ask(who, http.MethodGet, namingPath, "", &out))
		return out
	}
	got := naming("priya")
	require.Len(t, got.Items, 2, "one for each conversation, without the resolved, the archived and the one of no project")
	assert.Equal(t, 2, got.Total)
	assert.Equal(t, "n6", got.Items[0].ID)
	assert.Equal(t, "page", got.Items[0].Kind)
	assert.Zero(t, got.Items[0].Number)
	last := got.Items[1]
	assert.Equal(t, "n3", last.ID, "the last one that names the caller")
	assert.Equal(t, []any{"w1", "work_item", "wi", "WEB", 42, "Booking form", "prj", "Acme website", "lena@example.com"},
		[]any{last.Thread, last.Kind, last.Page, last.ProjectKey, last.Number, last.Title, last.Project, last.ProjectName, last.Author})
	assert.Equal(t, "@priya@example.com and a postal code?", last.Body)

	assert.Empty(t, naming("lena").Items, "nobody is told of their own words")
	assert.Empty(t, naming("marcus").Items)
	assert.Empty(t, naming("guest").Items)

	require.Equal(t, http.StatusCreated, f.ask("priya", http.MethodPost, "/api/v1/portal/threads/w1/events", `{"body":"Yes, both."}`, nil))
	require.Len(t, naming("priya").Items, 1, "answered")
	assert.Equal(t, "n6", naming("priya").Items[0].ID)

	for message, thread := range map[string]string{"n3": "w1", "w2": "w2", "none": ""} {
		got, err := ThreadOf(t.Context(), f.db, message)
		require.NoError(t, err)
		assert.Equal(t, thread, got, message)
	}
}

// TestOpenOfPageRealDB: a page says how many of its conversations are not
// resolved, and lists those alone when asked.
func TestOpenOfPageRealDB(t *testing.T) {
	f := newInbox(t)
	_, err := f.db.Exec(`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email, visibility, requires_resolution, status)
		VALUES ('t-done', 'comment', 'knowledge_page', 'kp', 'lena', 'lena@example.com', 'internal', FALSE, 'resolved')`)
	require.NoError(t, err)
	var all, open PageTalk
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, ofPagePath+"?knowledge_page_id=kp", "", &all))
	assert.Equal(t, 2, all.Total)
	require.Len(t, all.Filters["open"], 1)
	assert.Equal(t, 1, all.Filters["open"][0].Count)
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, ofPagePath+"?knowledge_page_id=kp&f.open=yes", "", &open))
	require.Len(t, open.Items, 1)
	assert.Equal(t, "t-page", open.Items[0].ID)
	assert.Equal(t, http.StatusBadRequest, f.ask("priya", http.MethodGet, ofPagePath+"?knowledge_page_id=kp&f.open=maybe", "", nil))
}
