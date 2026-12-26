//go:build integration

package conversations

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
)

func (f inbox) exec(statement string) {
	f.t.Helper()
	_, err := f.db.Exec(statement)
	require.NoError(f.t, err, statement)
}

func (f inbox) describe(who string, entries ...waiting.Entry) []*Detail {
	f.t.Helper()
	role := "analyst"
	if who == "guest" {
		role = "guest"
	}
	u := &access.User{UserID: who, Email: who + "@example.com", Roles: []string{role}}
	ctx := portalperm.WithAccess(access.ContextWithUser(context.Background(), u), rights(u.Roles))
	require.NoError(f.t, f.api.Describe(httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody), u, entries))
	out := make([]*Detail, len(entries))
	for i, e := range entries {
		if d, ok := e.Conversation.(Detail); ok {
			out[i] = &d
		}
	}
	return out
}

func feedbackAbout(id string) waiting.Entry {
	return waiting.Entry{Kind: waiting.KindFeedback, ID: id, Thread: id}
}

// TestDescribeRealDB holds what the rows of Waiting for you show (#3306): the
// message whole, who replied last, who asked, and who has not approved; and
// that a person is shown no conversation they cannot open.
func TestDescribeRealDB(t *testing.T) {
	f := newInbox(t)
	f.exec(`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission, revoked) VALUES
		('s2', 'mine', 'tok2', 'priya', 'Alex@example.com', 'viewer', FALSE), ('s3', 'mine', 'tok3', 'priya', 'left@example.com', 'viewer', TRUE),
		('s4', 'mine', 'tok4', 'priya', 'priya@example.com', 'viewer', FALSE)`)
	f.exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, created_at) VALUES
		('a1', 't-open', 'approval', 'priya', 'priya@example.com', 'fine', '2026-06-01'),
		('r1', 't-mine', 'comment', 'marcus', 'marcus@example.com', '@priya week 49?', '2026-06-01'),
		('r2', 't-mine', 'comment', 'priya', 'priya@example.com', 'yes', '2026-06-02')`)

	got := f.describe("priya", feedbackAbout("t-mine"), waiting.Entry{Kind: waiting.KindApproval, ID: "apr_1"},
		waiting.Entry{Kind: waiting.KindMention, ID: "7", Thread: "t-mine", Message: "r1"}, feedbackAbout("t-theirs"), feedbackAbout("g-1"))
	first := got[0]
	require.NotNil(t, first)
	assert.Equal(t, "Which week does this start with?", first.Said)
	assert.Equal(t, About{Type: "asset", ID: "mine", Name: "Weekly sales by store"}, first.About)
	assert.True(t, first.MustClose)
	assert.Equal(t, 2, first.Answers)
	assert.Equal(t, "r2", first.Newest)
	assert.Equal(t, "marcus@example.com", first.Reply.By, "the newest message by somebody else")
	assert.Equal(t, "@priya week 49?", first.Reply.Said)
	assert.Equal(t, &SignOff{Approved: 1, People: 3, Missing: []string{"alex@example.com", "guest@example.com"}}, first.SignOff)
	assert.Nil(t, first.Asked)
	assert.Nil(t, got[1])
	require.NotNil(t, got[2])
	assert.Equal(t, "@priya week 49?", got[2].Said, "a mention quotes the message that names the reader")
	assert.Nil(t, got[2].SignOff)
	assert.Nil(t, got[3], "a conversation about somebody else's asset")
	require.NotNil(t, got[4], "a General post")
	assert.Nil(t, got[4].SignOff)

	f.exec(`UPDATE portal_threads SET validation_state = 'pending' WHERE id IN ('t-open', 't-mine')`)
	f.exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, created_at) VALUES
		('v1', 't-mine', 'validation_request', 'priya', 'priya@example.com', '2026-06-03')`)
	confirm := f.describe("lena", waiting.Entry{Kind: waiting.KindValidation, ID: "t-page", Thread: "t-page"})
	require.NotNil(t, confirm[0])
	assert.Nil(t, confirm[0].Asked, "nobody asks")
	f.exec(`UPDATE portal_shares SET shared_with_email = 'lena@example.com' WHERE id = 's2'`)
	confirm = f.describe("lena", waiting.Entry{Kind: waiting.KindValidation, ID: "t-mine", Thread: "t-mine"})
	require.NotNil(t, confirm[0])
	assert.Equal(t, "Which week does this start with?", confirm[0].Said, "what the reader wrote")
	assert.Equal(t, "yes", confirm[0].Reply.Said)
	require.NotNil(t, confirm[0].Asked)
	assert.Equal(t, "priya@example.com", confirm[0].Asked.By)
	assert.Nil(t, confirm[0].SignOff, "who else can open it is not a viewer's to read")

	guest := f.describe("guest", feedbackAbout("t-mine"), feedbackAbout("t-open"))
	assert.Nil(t, guest[0], "an internal conversation")
	require.NotNil(t, guest[1])
	assert.Nil(t, guest[1].SignOff, "an external person is not told who else can open it")

	f.exec(`UPDATE portal_thread_events SET deleted_at = NOW(), deleted_by = 'marcus@example.com' WHERE id = 'r1'`)
	assert.Empty(t, f.describe("priya", waiting.Entry{Kind: waiting.KindMention, ID: "7", Thread: "t-mine", Message: "r1"})[0].Said)
	assert.Empty(t, f.describe("priya"))
}

// TestOvertakenRealDB is somebody being faster (#3306): an answer, a status
// and a request to confirm are refused with what they did, and nothing is
// written; sent again without the id, they go through.
func TestOvertakenRealDB(t *testing.T) {
	f := newInbox(t)
	events := func() (n int) {
		require.NoError(t, f.db.QueryRow(`SELECT count(*) FROM portal_thread_events WHERE thread_id = 't-mine'`).Scan(&n))
		return n
	}
	require.Equal(t, 201, f.ask("priya", http.MethodPost, "/api/v1/portal/threads/t-mine/events", `{"body":"my own","after":"e1"}`, nil))
	require.Equal(t, 201, f.ask("priya", http.MethodPost, "/api/v1/portal/threads/t-mine/events", `{"body":"again","after":"e1"}`, nil), "one's own message is no news")
	f.exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body) VALUES ('m1', 't-mine', 'comment', 'marcus', 'marcus@example.com', 'It starts with week 49.')`)
	before := events()
	var faster struct {
		Type, Detail, Newest string
		ThreadStatus         string `json:"thread_status"`
		Event                struct {
			Author string `json:"author_email"`
			Body   string
		}
	}
	require.Equal(t, 409, f.ask("priya", http.MethodPost, "/api/v1/portal/threads/t-mine/events", `{"body":"Week 50","after":"e1"}`, &faster))
	assert.Equal(t, "marcus@example.com", faster.Event.Author)
	assert.Equal(t, "It starts with week 49.", faster.Event.Body)
	assert.Equal(t, "m1", faster.Newest)
	assert.Equal(t, "open", faster.ThreadStatus)
	assert.Contains(t, faster.Type, "changed-since")
	assert.Equal(t, 409, f.ask("priya", http.MethodPatch, "/api/v1/portal/threads/t-mine", `{"status":"resolved","after":"e1"}`, nil))
	assert.Equal(t, before, events(), "nothing was written")
	assert.Equal(t, 201, f.ask("priya", http.MethodPost, "/api/v1/portal/threads/t-mine/events", `{"body":"Week 50","after":"`+faster.Newest+`"}`, nil), "sent beside it")
	assert.Equal(t, 201, f.ask("priya", http.MethodPost, "/api/v1/portal/threads/t-mine/events", `{"body":"Week 51"}`, nil))
}

// TestUndoOfAChangeRealDB takes back a status, a request to confirm and a yes
// (#3306), each by the ticket its answer carries, and no longer once somebody
// else did something.
func TestUndoOfAChangeRealDB(t *testing.T) {
	f := newInbox(t)
	f.exec(`UPDATE portal_shares SET shared_with_email = 'lena@example.com' WHERE id = 's1'`)
	const thread = "/api/v1/portal/threads/t-mine"
	type answer struct {
		Undo *struct{ ID string }
	}
	state := func() [2]string {
		var s [2]string
		require.NoError(t, f.db.QueryRow(`SELECT status, validation_state FROM portal_threads WHERE id = 't-mine'`).Scan(&s[0], &s[1]))
		return s
	}
	change := func(who, method, path, body string) string {
		t.Helper()
		var a answer
		require.Equal(t, http.StatusOK, f.ask(who, method, path, body, &a))
		require.NotNil(t, a.Undo)
		return a.Undo.ID
	}
	undo := func(who, id string) int { return f.ask(who, http.MethodPost, "/api/v1/portal/undo/"+id, "", nil) }

	id := change("priya", http.MethodPatch, thread, `{"status":"resolved"}`)
	assert.Equal(t, http.StatusNotFound, undo("lena", id), "somebody else's change")
	assert.Equal(t, http.StatusOK, undo("priya", id))
	assert.Equal(t, [2]string{"open", "none"}, state())

	id = change("priya", http.MethodPost, thread+"/validation-request", "")
	assert.Equal(t, [2]string{"open", "pending"}, state())
	assert.Equal(t, http.StatusOK, undo("priya", id))
	assert.Equal(t, [2]string{"open", "none"}, state())

	asked := change("priya", http.MethodPost, thread+"/validation-request", "")
	yes := change("lena", http.MethodPost, thread+"/validation", `{"result":"validated"}`)
	assert.Equal(t, [2]string{"open", "validated"}, state())
	assert.Equal(t, http.StatusConflict, undo("priya", asked), "it was answered")
	assert.Equal(t, http.StatusOK, undo("lena", yes))
	assert.Equal(t, [2]string{"open", "pending"}, state())

	change("lena", http.MethodPost, thread+"/validation", `{"result":"validated"}`)
	again := change("priya", http.MethodPost, thread+"/validation-request", "")
	assert.Equal(t, http.StatusOK, undo("priya", again))
	assert.Equal(t, [2]string{"open", "validated"}, state(), "the yes to the first request stands")

	change("priya", http.MethodPost, thread+"/validation-request", "")
	var no answer
	require.Equal(t, http.StatusOK, f.ask("lena", http.MethodPost, thread+"/validation", `{"result":"disputed","reason":"East is still missing"}`, &no))
	assert.Nil(t, no.Undo, "a no opened it again for the others")
	assert.Equal(t, http.StatusConflict, f.ask("lena", http.MethodPost, thread+"/validation", `{"result":"validated"}`, nil))
	var kept sql.NullString
	require.NoError(t, f.db.QueryRow(`SELECT string_agg(before::text, '') FROM undo_steps`).Scan(&kept))
	assert.NotContains(t, kept.String, "East")
}
