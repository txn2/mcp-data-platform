//go:build integration

package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

type inbox struct {
	t   *testing.T
	db  *sql.DB
	mux *http.ServeMux
	api *API
}

// ask sends a request as who, whose role is their persona: "guest" is an
// external one.
func (f inbox) ask(who, method, path, body string, into any) int {
	f.t.Helper()
	role := "analyst"
	if who == "guest" {
		role = "guest"
	}
	ctx := access.ContextWithUser(context.Background(), &access.User{UserID: who, Email: who + "@example.com", Roles: []string{role}})
	ctx = portalperm.WithAccess(ctx, rights([]string{role}))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	if into != nil {
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	return rec.Code
}

func (f inbox) list(who, path string) Page {
	f.t.Helper()
	var p Page
	require.Equal(f.t, http.StatusOK, f.ask(who, http.MethodGet, path, "", &p))
	return p
}

func (f inbox) recent(who, query string) []string {
	return idsOf(f.list(who, recentPath+"?"+query).Items)
}

func idsOf(items []Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	slices.Sort(out)
	return out
}

func rights(roles []string) persona.PortalAccess {
	if slices.Contains(roles, "guest") {
		return persona.PortalAccess{External: true}
	}
	return persona.FullPortalAccess()
}

func newInbox(t *testing.T) inbox {
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO users (email, first_name, last_name, conversations_from) VALUES
			('priya@example.com', 'Priya', 'Nair', '2026-01-01'), ('lena@example.com', 'Lena', 'Weber', '2026-01-01'), ('guest@example.com', 'Gus', 'Hall', '2026-01-01')`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
			('mine', 'priya', 'priya@example.com', 'Weekly sales by store', 'text/html', 'b', 'k'),
			('gone', 'priya', 'priya@example.com', 'Returns by region', 'text/html', 'b', 'k'),
			('theirs', 'marcus', 'marcus@example.com', 'Payroll', 'text/html', 'b', 'k')`,
		`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'gone'`,
		`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('s1', 'mine', 'tok1', 'priya', 'guest@example.com', 'viewer')`,
		`INSERT INTO prompts (id, name, display_name, owner_email, scope) VALUES
			('11111111-1111-1111-1111-111111111111', 'weekly', 'Weekly summary', 'Priya@example.com', 'personal'),
			('22222222-2222-2222-2222-222222222222', 'shipped', 'Shipped', '', 'global')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp', 'how-we-count', 'How we count sales', 'x')`,
		`INSERT INTO portal_threads (id, kind, target_type, asset_id, prompt_id, knowledge_page_id, author_id, author_email, visibility, requires_resolution, status) VALUES
			('t-mine', 'question', 'asset', 'mine', NULL, NULL, 'lena', 'lena@example.com', 'internal', TRUE, 'open'),
			('t-open', 'comment', 'asset', 'mine', NULL, NULL, 'priya', 'priya@example.com', 'shared', FALSE, 'open'),
			('t-gone', 'correction', 'asset', 'gone', NULL, NULL, 'marcus', 'marcus@example.com', 'internal', TRUE, 'wont_fix'),
			('t-theirs', 'question', 'asset', 'theirs', NULL, NULL, 'marcus', 'marcus@example.com', 'shared', TRUE, 'open'),
			('t-prompt', 'rating', 'prompt', NULL, '11111111-1111-1111-1111-111111111111', NULL, 'lena', 'lena@example.com', 'internal', FALSE, 'open'),
			('t-shipped', 'comment', 'prompt', NULL, '22222222-2222-2222-2222-222222222222', NULL, 'lena', 'lena@example.com', 'internal', FALSE, 'open'),
			('t-page', 'question', 'knowledge_page', NULL, NULL, 'kp', 'lena', 'lena@example.com', 'internal', FALSE, 'open'),
			('g-1', 'question', 'standalone', NULL, NULL, NULL, 'lena', 'lena@example.com', 'internal', TRUE, 'open'),
			('g-2', 'comment', 'standalone', NULL, NULL, NULL, 'lena', 'lena@example.com', 'shared', TRUE, 'resolved')`,
		`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, rating, created_at) VALUES
			('e1', 't-mine', 'comment', 'lena', 'lena@example.com', 'Which week does this start with?', NULL, '2026-05-01'),
			('e2', 't-open', 'comment', 'priya', 'priya@example.com', 'Numbers are from Monday.', NULL, '2026-05-02'),
			('e3', 't-gone', 'comment', 'marcus', 'marcus@example.com', 'East is missing a store.', NULL, '2026-05-03'),
			('e4', 't-theirs', 'comment', 'marcus', 'marcus@example.com', 'Is the east bonus in here?', NULL, '2026-05-04'),
			('e5', 't-prompt', 'rating', 'lena', 'lena@example.com', '', 4, '2025-12-01'),
			('e6', 't-shipped', 'comment', 'lena', 'lena@example.com', 'everyone has this one', NULL, '2026-05-05'),
			('e7', 't-page', 'comment', 'lena', 'lena@example.com', 'Is a gift card a sale?', NULL, '2026-05-06'),
			('e7b', 't-page', 'comment', 'priya', 'priya@example.com', 'No, 100% when it is used.', NULL, '2026-05-07'),
			('e7c', 't-page', 'comment', 'lena', 'lena@example.com', 'a word she took back', NULL, '2026-05-08'),
			('e8', 'g-1', 'comment', 'lena', 'lena@example.com', 'Who can add a store to the store list?', NULL, '2026-05-01'),
			('e9', 'g-2', 'comment', 'lena', 'lena@example.com', 'The new charts are easier to read', NULL, '2026-05-02')`,
		`UPDATE portal_thread_events SET deleted_at = NOW(), deleted_by = 'lena@example.com' WHERE id = 'e7c'`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	f := inbox{t: t, db: db, mux: http.NewServeMux()}
	assets, colls := portalstore.NewPostgresAssetStore(db, nil), portalstore.NewPostgresCollectionStore(db, nil)
	shares, pages := portalstore.NewPostgresShareStore(db), knowledgepage.NewPostgresStore(db)
	checker := access.New(access.Config{Assets: assets, Collections: colls, Shares: shares, PortalPermissions: rights})
	reach := threadreach.New(threadreach.Config{Access: checker, Assets: assets, Collections: colls, KnowledgePages: pages})
	steps := undo.New(db)
	store := threads.NewPostgresThreadStore(db)
	feedbackapi.New(feedbackapi.Config{
		Threads: store, Assets: assets, Collections: colls, Shares: shares, KnowledgePages: pages, Access: checker, Reach: reach,
		Undo: feedbackapi.Undo{Steps: steps, DB: db},
	}).Register(f.mux)
	pass := func(h http.Handler) http.Handler { return h }
	steps.Mount(f.mux, undo.Portal{SignedIn: pass, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	f.api = &API{DB: db, Threads: store, Reach: reach}
	f.api.Mount(f.mux, pass)
	return f
}

// TestRecentRealDB: a person sees, finds and counts the conversations about
// what they can open and no others (#3307).
func TestRecentRealDB(t *testing.T) {
	f := newInbox(t)
	p := f.list("priya", recentPath)
	assert.Equal(t, []string{"t-gone", "t-mine", "t-open", "t-page", "t-prompt"}, idsOf(p.Items))
	assert.Equal(t, 5, p.Total)
	assert.Equal(t, "t-page", p.Items[0].ID, "the one written in last is first, a message taken back aside")
	count := map[string]int{}
	for name, v := range p.Filters {
		count[name] = v[0].Count
	}
	assert.Equal(t, map[string]int{"new": 2, "must": 1, "mine": 2}, count)

	by := map[string]Item{}
	for _, it := range p.Items {
		by[it.ID] = it
	}
	assert.Equal(t, About{Type: "asset", ID: "mine", Name: "Weekly sales by store"}, by["t-mine"].About)
	assert.True(t, by["t-mine"].MustClose && by["t-mine"].New)
	assert.Equal(t, "Which week does this start with?", by["t-mine"].Excerpt)
	assert.True(t, by["t-gone"].About.Gone)
	assert.False(t, by["t-gone"].MustClose, "it is settled")
	assert.Equal(t, 1, by["t-page"].Answers)
	assert.False(t, by["t-open"].New, "nobody else wrote in it")
	assert.Equal(t, 4, by["t-prompt"].Rating)
	assert.False(t, by["t-prompt"].New, "said before the person was here")

	assert.Equal(t, []string{"t-page"}, f.recent("priya", "q=gift"))
	assert.Equal(t, "No, 100% when it is used.", f.list("priya", recentPath+"?q=100%25").Items[0].Excerpt, "the message with the words")
	assert.Equal(t, []string{"t-mine"}, f.recent("priya", "q=weber+question+store"), "a name, a kind and an item")
	assert.Equal(t, []string{"t-mine"}, f.recent("priya", "q=lena@example.com+store"), "the whole address of who wrote")
	assert.Empty(t, f.recent("priya", "q=example.com"), "everybody's address ends so (#3734)")
	assert.Empty(t, f.recent("priya", "q=took+back"), "a deleted message is not found")
	assert.Empty(t, f.recent("priya", "q=payroll"))
	assert.Empty(t, f.recent("priya", "q=bonus"), "somebody else's is not found")
	assert.Equal(t, http.StatusBadRequest, f.ask("priya", http.MethodGet, recentPath+"?f.new=maybe", "", nil))

	assert.Equal(t, []string{"t-open"}, f.recent("guest", ""), "a guest sees what was opened to them")
	assert.Equal(t, 1, f.list("guest", recentPath).Total)
	assert.Equal(t, []string{"t-page"}, f.recent("zoe", ""), "a page everyone reads")
	assert.Equal(t, 0, f.list("zoe", recentPath).Filters["new"][0].Count, "nothing is new to an address nobody knows")
}

// TestReadRealDB: opening a conversation makes it known until someone else
// writes again, and one the caller cannot open is not there.
func TestReadRealDB(t *testing.T) {
	f := newInbox(t)
	one := func(id string) string { return "/api/v1/portal/threads/" + id }
	assert.Equal(t, []string{"t-gone", "t-mine"}, f.recent("priya", "f.new=yes"))
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodPost, one("t-mine")+"/read", "", nil))
	assert.Equal(t, []string{"t-gone"}, f.recent("priya", "f.new=yes"))
	var sent struct {
		Status string `json:"thread_status"`
	}
	require.Equal(t, http.StatusCreated, f.ask("priya", http.MethodPost, one("t-mine")+"/events", `{"body":"It starts on Monday."}`, &sent))
	assert.Equal(t, "open", sent.Status, "somebody must close it")
	require.Equal(t, http.StatusCreated, f.ask("guest", http.MethodPost, one("t-open")+"/events", `{"body":"Thanks"}`, &sent))
	assert.Equal(t, "answered", sent.Status)
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodPost, one("t-open")+"/read", "", nil))
	assert.Equal(t, []string{"t-gone"}, f.recent("priya", "f.new=yes"), "their own answer is not new to them")
	_, err := f.db.Exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, created_at)
		VALUES ('late', 't-mine', 'comment', 'lena', 'lena@example.com', 'Thank you', NOW() + interval '1 second')`)
	require.NoError(t, err)
	assert.Equal(t, []string{"t-gone", "t-mine"}, f.recent("priya", "f.new=yes"))

	var c Conversation
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, one("t-gone")+"/conversation", "", &c))
	assert.True(t, c.About.Gone)
	require.Len(t, c.Events, 1)
	assert.Equal(t, http.StatusNotFound, f.ask("priya", http.MethodPost, one("t-gone")+"/events", `{"body":"more"}`, nil), "closed to new answers")
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, one("t-page")+"/conversation", "", &c))
	require.Len(t, c.Events, 3)
	assert.NotNil(t, c.Events[2].DeletedAt)
	assert.Empty(t, c.Events[2].Body)
	for who, id := range map[string]string{"priya": "t-theirs", "guest": "t-mine", "zoe": "t-gone", "lena": "no-such"} {
		assert.Equal(t, http.StatusNotFound, f.ask(who, http.MethodGet, one(id)+"/conversation", "", nil), id)
		assert.Equal(t, http.StatusNotFound, f.ask(who, http.MethodPost, one(id)+"/read", "", nil), id)
	}
}

// TestOfPageRealDB (#3320): the conversations about a page come whole in one
// answer, and only to someone who opens the page and reads each of them.
func TestOfPageRealDB(t *testing.T) {
	f := newInbox(t)
	const path = "/api/v1/portal/threads/of-page?knowledge_page_id="
	_, err := f.db.Exec(`INSERT INTO portal_threads (id, target_type, knowledge_page_id, kind, title, status, author_id, author_email)
		SELECT 't-second', target_type, knowledge_page_id, 'comment', 'Second', 'open', 'lena', 'lena@example.com' FROM portal_threads WHERE id = 't-page'`)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, created_at)
		VALUES ('second', 't-second', 'comment', 'lena', 'lena@example.com', 'And the signs?', NOW() + interval '1 second')`)
	require.NoError(t, err)

	var got PageTalk
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, path+"kp", "", &got))
	require.Len(t, got.Items, 2)
	assert.Equal(t, 2, got.Total)
	assert.Equal(t, []string{"t-second", "t-page"}, []string{got.Items[0].ID, got.Items[1].ID}, "the one written in last is first")
	assert.Equal(t, "And the signs?", got.Items[0].Events[0].Body)

	var one Conversation
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, "/api/v1/portal/threads/t-page/conversation", "", &one))
	assert.Equal(t, one.Events, got.Items[1].Events, "each as its own answer gives it")
	require.Len(t, got.Items[1].Events, 3)
	assert.Empty(t, got.Items[1].Events[2].Body, "a deleted message keeps its place without its words")

	got = PageTalk{}
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, path+"kp&per_page=1&page=2", "", &got))
	require.Len(t, got.Items, 1)
	assert.Equal(t, "t-page", got.Items[0].ID)
	assert.Equal(t, http.StatusBadRequest, f.ask("priya", http.MethodGet, path, "", nil))
	assert.Equal(t, http.StatusNotFound, f.ask("priya", http.MethodGet, path+"no-such", "", nil))

	// An external person reads the shared ones, and learns of no other.
	got = PageTalk{}
	require.Equal(t, http.StatusOK, f.ask("guest", http.MethodGet, path+"kp", "", &got))
	assert.Empty(t, got.Items)
	assert.Zero(t, got.Total+got.All)
	_, err = f.db.Exec(`UPDATE portal_threads SET visibility = 'shared' WHERE id = 't-second'`)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, f.ask("guest", http.MethodGet, path+"kp", "", &got))
	require.Len(t, got.Items, 1)
	assert.Equal(t, "t-second", got.Items[0].ID)
	assert.Equal(t, 1, got.All)

	// A project's work item is not there for someone who is not on the project.
	_, err = f.db.Exec(`INSERT INTO projects (id, name, created_by) VALUES ('prj_h', 'Harbor Street', 'priya@example.com')`)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE portal_knowledge_pages SET project_id = 'prj_h', work_kind = 'work_item' WHERE id = 'kp'`)
	require.NoError(t, err)
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		if access.GetUser(ctx).UserID == "priya" {
			return knowledgepage.ProjectAccess{Projects: []string{"prj_h"}}
		}
		return knowledgepage.ProjectAccess{}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	got = PageTalk{}
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, path+"kp", "", &got))
	assert.Len(t, got.Items, 2)
	for _, who := range []string{"guest", "marcus"} {
		assert.Equal(t, http.StatusNotFound, f.ask(who, http.MethodGet, path+"kp", "", nil), who)
	}
}

// TestGeneralRealDB: the General posts, and the ones like a text (#3308).
func TestGeneralRealDB(t *testing.T) {
	f := newInbox(t)
	p := f.list("zoe", generalPath)
	assert.Equal(t, []string{"g-1", "g-2"}, idsOf(p.Items))
	assert.Equal(t, 1, p.Filters["open"][0].Count)
	assert.Equal(t, 1, p.Filters["must"][0].Count)
	assert.Equal(t, []string{"g-1"}, idsOf(f.list("zoe", generalPath+"?f.open=yes&q=Lena").Items))
	assert.Equal(t, []string{"g-2"}, idsOf(f.list("guest", generalPath).Items))

	alike := func(who, text string) []string {
		var got Alike
		require.Equal(t, http.StatusOK, f.ask(who, http.MethodGet, generalPath+"/alike?text="+strings.ReplaceAll(text, " ", "+"), "", &got))
		return idsOf(got.Items)
	}
	assert.Equal(t, []string{"g-1"}, alike("zoe", "how do I add stores to a list"))
	assert.Empty(t, alike("zoe", "a store that is closed on Sundays"), "one word in common is not enough")
	assert.Equal(t, []string{"g-2"}, alike("zoe", "charts"))
	assert.Empty(t, alike("zoe", "who is it"))
	assert.Empty(t, alike("guest", "who can add a store to the list"))
	assert.Equal(t, http.StatusBadRequest, f.ask("zoe", http.MethodGet, generalPath+"/alike?text="+strings.Repeat("a", 2001), "", nil))
}

// TestTakeBackADeleteRealDB: whoever deleted a thread or a message brings it
// back, nobody else, and not about something they can no longer open.
func TestTakeBackADeleteRealDB(t *testing.T) {
	f := newInbox(t)
	remove := func(who, path string) string {
		var got struct {
			Undo *undo.Ticket `json:"undo"`
		}
		require.Equal(t, http.StatusOK, f.ask(who, http.MethodDelete, path, "", &got), path)
		require.NotNil(t, got.Undo)
		return "/api/v1/portal/undo/" + got.Undo.ID
	}
	thread := remove("priya", "/api/v1/portal/threads/t-mine")
	assert.NotContains(t, f.recent("priya", ""), "t-mine")
	assert.Equal(t, http.StatusNotFound, f.ask("lena", http.MethodPost, thread, "", nil))
	assert.Equal(t, http.StatusOK, f.ask("priya", http.MethodPost, thread, "", nil))
	assert.Contains(t, f.recent("priya", ""), "t-mine")

	lone := remove("lena", "/api/v1/portal/threads/g-1/events/e8")
	assert.Equal(t, []string{"g-2"}, idsOf(f.list("zoe", generalPath).Items))
	assert.Equal(t, http.StatusOK, f.ask("lena", http.MethodPost, lone, "", nil))
	assert.Equal(t, "Who can add a store to the store list?", f.list("zoe", generalPath+"?f.must=yes").Items[0].Excerpt)

	stale := remove("priya", "/api/v1/portal/threads/t-open")
	_, err := f.db.Exec(`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'mine'`)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, f.ask("priya", http.MethodPost, stale, "", nil), "she cannot open what it is about any more")

	var kept int
	require.NoError(t, f.db.QueryRow(`SELECT count(*) FROM undo_steps WHERE before::text LIKE '%store list%' OR before::text LIKE '%Monday%'`).Scan(&kept))
	assert.Zero(t, kept, "a step holds no words")
}

// TestTakeBackWithLessAccessRealDB: an editor who can only view by now does not
// bring back what they removed of somebody else's, nor a status they changed.
// What they wrote themselves they still do.
func TestTakeBackWithLessAccessRealDB(t *testing.T) {
	f := newInbox(t)
	may := func(permission string) {
		_, err := f.db.Exec(`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('s2', 'mine', 'tok2', 'priya', 'lena@example.com', $1)
			ON CONFLICT (id) DO UPDATE SET permission = EXCLUDED.permission`, permission)
		require.NoError(t, err)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodDelete, "/api/v1/portal/threads/t-open", ""},
		{http.MethodDelete, "/api/v1/portal/threads/t-open/events/e2", ""},
		{http.MethodPatch, "/api/v1/portal/threads/t-open", `{"status":"acknowledged"}`},
	} {
		may("editor")
		var got struct {
			Undo *undo.Ticket `json:"undo"`
		}
		require.Equal(t, http.StatusOK, f.ask("lena", c.method, c.path, c.body, &got), c)
		require.NotNil(t, got.Undo, c)
		back := "/api/v1/portal/undo/" + got.Undo.ID
		may("viewer")
		assert.Equal(t, http.StatusForbidden, f.ask("lena", http.MethodPost, back, "", nil), c)
		may("editor")
		assert.Equal(t, http.StatusOK, f.ask("lena", http.MethodPost, back, "", nil), c)
	}
	may("viewer")
	var own struct {
		Undo *undo.Ticket `json:"undo"`
	}
	require.Equal(t, http.StatusOK, f.ask("lena", http.MethodDelete, "/api/v1/portal/threads/t-mine", "", &own))
	assert.Equal(t, http.StatusOK, f.ask("lena", http.MethodPost, "/api/v1/portal/undo/"+own.Undo.ID, "", nil), "her own question")
}

// TestMessageLimitRealDB: 20,000 characters, counted as a person counts them.
func TestMessageLimitRealDB(t *testing.T) {
	f := newInbox(t)
	long := func(n int) string {
		return `{"body":"` + strings.Repeat("ü", n) + `","kind":"comment","target_type":"standalone"}`
	}
	assert.Equal(t, http.StatusCreated, f.ask("lena", http.MethodPost, "/api/v1/portal/threads", long(20000), nil))
	assert.Equal(t, http.StatusBadRequest, f.ask("lena", http.MethodPost, "/api/v1/portal/threads", long(20001), nil))
	assert.Equal(t, http.StatusBadRequest, f.ask("lena", http.MethodPost, "/api/v1/portal/threads/g-1/events", long(20001), nil))
	event := "/api/v1/portal/threads/g-1/events/e8"
	assert.Equal(t, http.StatusBadRequest, f.ask("lena", http.MethodPatch, event, long(20001), nil))
	_, err := f.db.Exec(`UPDATE portal_thread_events SET body = repeat('ü', 30000) WHERE id = 'e8'`)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, f.ask("lena", http.MethodPatch, event, long(30000), nil), "a longer one from before is saved unchanged")
	assert.Equal(t, http.StatusBadRequest, f.ask("lena", http.MethodPatch, event, long(29999), nil))
}

// marked gives every message a file named after it, or fails.
type marked struct {
	threads.Discussion
	err   error
	calls int
}

func (m *marked) Fill(_ *http.Request, events []threads.ThreadEvent) error {
	m.calls++
	for i := range events {
		events[i].Files = []threads.EventFile{{Name: "of " + events[i].ID}}
	}
	return m.err
}

// TestMessagesCarryTheirFilesRealDB (#3595): a conversation and the talk of a
// page come with the files of each message, read once for all of them.
func TestMessagesCarryTheirFilesRealDB(t *testing.T) {
	f := newInbox(t)
	_, err := f.db.Exec(`INSERT INTO portal_threads (id, target_type, knowledge_page_id, kind, title, status, author_id, author_email)
		SELECT 't-second', target_type, knowledge_page_id, 'comment', 'Second', 'open', 'lena', 'lena@example.com' FROM portal_threads WHERE id = 't-page'`)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, created_at)
		VALUES ('second', 't-second', 'comment', 'lena', 'lena@example.com', 'And the signs?', NOW() + interval '1 second')`)
	require.NoError(t, err)
	d := &marked{}
	f.api.Discussion = d
	const talk = "/api/v1/portal/threads/of-page?knowledge_page_id=kp"
	const one = "/api/v1/portal/threads/t-page/conversation"

	var got PageTalk
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, talk, "", &got))
	require.Len(t, got.Items, 2)
	assert.Equal(t, 1, d.calls)
	for _, c := range got.Items {
		require.NotEmpty(t, c.Events)
		for _, e := range c.Events {
			assert.Equal(t, c.ID, e.ThreadID)
			assert.Equal(t, "of "+e.ID, e.Files[0].Name)
		}
	}
	var c Conversation
	require.Equal(t, http.StatusOK, f.ask("priya", http.MethodGet, one, "", &c))
	assert.Equal(t, "of e7", c.Events[0].Files[0].Name)

	d.err = errors.New("the library is away")
	for _, path := range []string{talk, one} {
		var problem map[string]any
		assert.Equal(t, http.StatusInternalServerError, f.ask("priya", http.MethodGet, path, "", &problem))
		assert.NotContains(t, problem["detail"], "library is away")
	}
}
