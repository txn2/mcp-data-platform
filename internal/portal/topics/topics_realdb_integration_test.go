//go:build integration

package topics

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
	"github.com/txn2/mcp-data-platform/internal/portal/discussion"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

const (
	lead    = "lead@example.com"
	member  = "member@example.com"
	viewer  = "viewer@example.com"
	outside = "outside@example.com"

	inP1 = "/api/v1/portal/projects/p1/topics"
)

type everybody struct{}

func (everybody) Get(_ context.Context, email string) (*user.User, error) {
	return &user.User{Email: email}, nil
}

type world struct {
	t   *testing.T
	db  *sql.DB
	mux *http.ServeMux
	svc *Service
	// roles is the team of p1, which a test takes people off.
	roles map[string]string
	// ids are the user ids of people who were given another one than before.
	ids map[string]string
	// leadsFail is why the Leads of a project cannot be read.
	leadsFail error
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db := testdb.New(t)
	w := &world{t: t, db: db, mux: http.NewServeMux(), roles: map[string]string{lead: "lead", member: "member", viewer: "viewer"}}
	w.run(`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Stores', 'x', 'OPS'), ('p2', 'Payroll', 'x', 'PAY')`)
	w.run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_email, project_id) VALUES
		('kp_item', 'kp_item', 'Order the tills', '', $1, 'p1'), ('kp_theirs', 'kp_theirs', 'Salaries', '', $1, 'p2')`, lead)
	w.run(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ('kp_item', 'p1', 'work_item', 42), ('kp_theirs', 'p2', 'work_item', 7)`)

	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		in := knowledgepage.ProjectAccess{Projects: []string{}}
		if u := access.GetUser(ctx); u != nil && w.roles[u.Email] != "" {
			in.Projects = []string{"p1"}
			if w.roles[u.Email] != "viewer" {
				in.Writes = []string{"p1"}
			}
		}
		return in
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })

	pages := knowledgepage.NewPostgresStore(db)
	checker := access.New(access.Config{PortalPermissions: func(roles []string) persona.PortalAccess {
		if slices.Contains(roles, "no-feedback") {
			return persona.PortalAccess{Feedback: new(bool)}
		}
		return persona.FullPortalAccess()
	}})
	reach := threadreach.New(threadreach.Config{Access: checker, KnowledgePages: pages, Directory: everybody{}})
	store, steps := threads.NewPostgresThreadStore(db), undo.New(db)
	said := discussion.New(discussion.Config{
		DB: db, Threads: store, Reach: reach,
		Leads: func(_ context.Context, u *access.User, _ string) bool { return w.roles[u.Email] == "lead" },
	})
	w.svc = New(Config{
		DB: db, Threads: store, Reach: reach, Discussion: said, Steps: steps,
		Leads: func(context.Context, string) ([]string, error) { return []string{"Lead@Example.com"}, w.leadsFail },
	})
	write := feedbackapi.New(feedbackapi.Config{
		Threads: store, KnowledgePages: pages, Access: checker, Reach: reach, Discussion: said,
		Undo: feedbackapi.Undo{Steps: steps, DB: db},
	})
	write.Register(w.mux)
	w.svc.Register(w.mux, write)
	steps.Mount(w.mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	return w
}

func (w *world) run(q string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(q, args...)
	require.NoError(w.t, err, q)
}

func (w *world) send(who, method, path, body string) *httptest.ResponseRecorder {
	w.t.Helper()
	r := httptest.NewRequestWithContext(w.t.Context(), method, path, strings.NewReader(body))
	if who != "" {
		id := "sub-" + who
		if w.ids[who] != "" {
			id = w.ids[who]
		}
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: id, Email: who}))
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	return rec
}

// ask sends a request as who, which must be answered with want, into out.
func (w *world) ask(want int, who, method, path string, body, out any) {
	w.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(w.t, err)
	rec := w.send(who, method, path, string(raw))
	require.Equal(w.t, want, rec.Code, "%s %s as %s: %s", method, path, who, rec.Body)
	if out != nil {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), out), rec.Body.String())
	}
}

func (w *world) start(who, title, body string, tags ...string) string {
	w.t.Helper()
	var made Topic
	w.ask(http.StatusCreated, who, http.MethodPost, inP1, NewTopic{Title: title, Body: body, Tags: tags}, &made)
	return made.ID
}

func (w *world) reply(who, topic, body string) string {
	w.t.Helper()
	var made threads.ThreadEvent
	w.ask(http.StatusCreated, who, http.MethodPost, "/api/v1/portal/threads/"+topic+"/events", map[string]any{"body": body}, &made)
	return made.ID
}

func (w *world) whole(who, topic string) (out Whole) {
	w.t.Helper()
	w.ask(http.StatusOK, who, http.MethodGet, inP1+"/"+topic, nil, &out)
	return out
}

// change makes a change and is the id of what takes it back.
func (w *world) change(who, topic string, to map[string]any) string {
	w.t.Helper()
	var out Changed
	w.ask(http.StatusOK, who, http.MethodPatch, inP1+"/"+topic, to, &out)
	if out.Undo == nil {
		return ""
	}
	return out.Undo.ID
}

func (w *world) takeBack(want int, who, step string) {
	w.t.Helper()
	w.ask(want, who, http.MethodPost, strings.Replace(undo.Path, "{id}", step, 1), nil, nil)
}

func (w *world) list(who, query string) []string {
	w.t.Helper()
	var page Page
	w.ask(http.StatusOK, who, http.MethodGet, inP1+"/list?"+query, nil, &page)
	out := []string{}
	for _, it := range page.Items {
		out = append(out, it.Title)
	}
	return out
}

func TestATopicRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(viewer, "Which slate?", "The **grey** one or the blue one?", "Roof", "roof")
	other := w.start(member, "Rent", "It goes up in March.")
	assert.Equal(t, []string{"Rent", "Which slate?"}, w.list(member, ""), "the newest message first")

	answer := w.reply(member, id, "The grey one.")
	got := w.whole(viewer, id)
	assert.Equal(t, []string{"roof"}, got.Tags)
	assert.Equal(t, "The grey one or the blue one?", got.Excerpt)
	assert.Equal(t, 1, got.Replies)
	assert.Equal(t, member, got.Last.Email)
	assert.True(t, got.New)
	assert.Equal(t, Can{Change: true}, got.Can)
	assert.Equal(t, Can{Pin: true, Change: true}, w.whole(lead, id).Can)
	assert.Equal(t, Can{}, w.whole(member, id).Can)

	// Each change, and each taken back.
	w.change(lead, id, map[string]any{"pinned": true})
	assert.Equal(t, []string{"Which slate?", "Rent"}, w.list(member, ""))
	renamed := w.change(viewer, id, map[string]any{"title": "Grey or blue", "tags": []string{"slate"}})
	w.takeBack(http.StatusNotFound, lead, renamed)
	w.takeBack(http.StatusOK, viewer, renamed)
	assert.Equal(t, "Which slate?", w.whole(viewer, id).Title)
	assert.Empty(t, w.change(viewer, id, map[string]any{"title": "Which slate?"}), "what is so already changes nothing")

	w.change(viewer, id, map[string]any{"answer": answer})
	assert.Equal(t, answer, w.whole(member, id).Answer)
	closed := w.change(viewer, id, map[string]any{"closed": true})
	assert.Equal(t, viewer, w.whole(member, id).Closed.Email)
	assert.Equal(t, []string{"Which slate?"}, w.list(member, "f.show=closed"))
	assert.Equal(t, []string{"Rent"}, w.list(member, "f.show=open"))
	w.ask(http.StatusConflict, member, http.MethodPost, "/api/v1/portal/threads/"+id+"/events", map[string]any{"body": "late"}, nil)
	w.ask(http.StatusConflict, viewer, http.MethodPatch, inP1+"/"+id, map[string]any{"answer": nil}, nil)
	w.takeBack(http.StatusOK, viewer, closed)
	assert.Nil(t, w.whole(member, id).Closed)
	w.change(viewer, id, map[string]any{"answer": nil})
	assert.Empty(t, w.whole(member, id).Answer)

	pinned := w.change(lead, other, map[string]any{"pinned": true})
	w.roles[lead] = "member"
	w.takeBack(http.StatusForbidden, lead, pinned)
	w.roles[lead] = "lead"
	w.takeBack(http.StatusOK, lead, pinned)

	first := w.change(viewer, id, map[string]any{"title": "One"})
	w.change(lead, id, map[string]any{"title": "Two"})
	w.takeBack(http.StatusConflict, viewer, first)

	assert.Equal(t, []string{"Two"}, w.list(member, "q=grey"))
	assert.Equal(t, []string{"Two"}, w.list(member, "f.tag=roof"))
	assert.Equal(t, []string{"Two"}, w.list(member, "f.tag=%20Roof"), "a tag is found however it is typed")
	assert.Equal(t, []string{"Two"}, w.list(viewer, "f.show=mine"))
	var tags Tags
	w.ask(http.StatusOK, member, http.MethodGet, inP1+"/tags", nil, &tags)
	require.Len(t, tags.Tags, 1)
	assert.Equal(t, "roof", tags.Tags[0].Value)
	isOpen, isNew, err := Counted(t.Context(), w.db, "p1", member)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 0}, []int{isOpen, isNew}, "a member who wrote last in both has read them")

	w.ask(http.StatusForbidden, viewer, http.MethodDelete, inP1+"/"+other, nil, nil)
	var gone Changed
	w.ask(http.StatusOK, member, http.MethodDelete, inP1+"/"+other, nil, &gone)
	w.ask(http.StatusNotFound, member, http.MethodGet, inP1+"/"+other, nil, nil)
	w.takeBack(http.StatusOK, member, gone.Undo.ID)
	w.whole(member, other)

	// The same person under another id: whoever may delete it may bring it back.
	w.ids = map[string]string{member: "another-id"}
	w.ask(http.StatusOK, member, http.MethodDelete, inP1+"/"+other, nil, &gone)
	w.takeBack(http.StatusOK, member, gone.Undo.ID)
	w.whole(member, other)
}

func TestWhatATopicRefusesRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(member, "Rent", "It goes up in March.")
	first := w.whole(member, id).Events[0].ID
	for _, c := range []struct {
		want                    int
		who, method, path, body string
	}{
		{401, "", "GET", inP1 + "/list", ""},
		{404, outside, "GET", inP1 + "/list", ""},
		{404, outside, "GET", inP1 + "/" + id, ""},
		{404, outside, "POST", inP1, `{"title":"x","body":"x"}`},
		{404, member, "GET", "/api/v1/portal/projects/p2/topics/list", ""},
		{404, member, "GET", inP1 + "/none", ""},
		{400, member, "GET", inP1 + "/list?f.show=none", ""},
		{400, member, "POST", inP1, `{`},
		{400, member, "POST", inP1, `{"title":" ","body":"x"}`},
		{400, member, "POST", inP1, `{"title":"x","body":" "}`},
		{400, member, "PATCH", inP1 + "/" + id, `{`},
		{400, member, "PATCH", inP1 + "/" + id, `{"title":""}`},
		{400, member, "PATCH", inP1 + "/" + id, `{"tags":["` + strings.Repeat("x", 51) + `"]}`},
		{400, member, "PATCH", inP1 + "/" + id, `{"answer":"` + first + `"}`},
		{403, member, "PATCH", inP1 + "/" + id, `{"pinned":true}`},
		{403, viewer, "PATCH", inP1 + "/" + id, `{"title":"x"}`},
		{400, member, "PUT", inP1 + "/following", `{`},
		{400, member, "PUT", inP1 + "/following", `{"news":"none"}`},
		{400, member, "PUT", inP1 + "/" + id + "/work/OPS-42", `{`},
		{400, member, "PUT", inP1 + "/" + id + "/work/tills", `{}`},
		{403, viewer, "PUT", inP1 + "/" + id + "/work/OPS-42", `{}`},
		{404, member, "PUT", inP1 + "/" + id + "/work/PAY-7", `{}`},
		{404, member, "PUT", inP1 + "/" + id + "/work/OPS-42", `{"event":"none"}`},
	} {
		rec := w.send(c.who, c.method, c.path, c.body)
		assert.Equal(t, c.want, rec.Code, "%s %s %s as %q: %s", c.method, c.path, c.body, c.who, rec.Body)
	}
	assert.Error(t, w.svc.choose(t.Context(), caller{project: "p1"}, newsAll), "somebody without an address follows nothing")
}

func TestTheWorkOfATopicRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(viewer, "Tills", "Who orders the tills?")
	w.ask(http.StatusNoContent, member, http.MethodPut, inP1+"/"+id+"/work/OPS-42", WorkLink{}, nil)
	got := w.whole(viewer, id)
	require.Len(t, got.Work, 1)
	assert.Equal(t, "OPS-42", got.Work[0].Reference)
	assert.Equal(t, "Order the tills", got.Work[0].Title)
	assert.Equal(t, got.Events[0].ID, got.Work[0].Event)
	w.run(`UPDATE project_work SET project_id = 'p2', number = 8 WHERE page_id = 'kp_item'`)
	assert.Empty(t, w.whole(viewer, id).Work, "an item of another project is not told here")
}

func TestWhoIsToldOfATopicRealDB(t *testing.T) {
	w := newWorld(t)
	var got Following
	follow := func(who, news string) {
		t.Helper()
		w.ask(http.StatusOK, who, http.MethodPut, inP1+"/following", News{News: news}, &got)
	}
	w.ask(http.StatusOK, lead, http.MethodGet, inP1+"/following", nil, &got)
	assert.Equal(t, Following{News: News{News: newsAll}}, got, "a Lead is told until they choose")
	follow(viewer, newsAll)
	assert.Equal(t, 1, got.Others)
	topic := &threads.Thread{ID: w.start(member, "Rent", "It goes up."), ProjectID: "p1"}
	w.reply(viewer, topic.ID, "By how much?")
	told := func(opened bool) []string {
		t.Helper()
		out, err := w.svc.Told(t.Context(), topic, opened)
		require.NoError(t, err)
		slices.Sort(out)
		return out
	}
	assert.Equal(t, []string{lead, viewer}, told(true))
	assert.Equal(t, []string{member, viewer}, told(false), "a reply is told to whoever wrote")
	follow(lead, newsMine)
	assert.Equal(t, []string{viewer}, told(true))
	delete(w.roles, viewer)
	assert.Empty(t, told(true), "somebody taken off the team is told nothing")
	w.leadsFail = errors.New("the directory is away")
	_, err := w.svc.Told(t.Context(), topic, true)
	assert.ErrorIs(t, err, w.leadsFail)
}

func TestASearchOfTopicsRealDB(t *testing.T) {
	w := newWorld(t)
	w.start(member, "Rent", "It goes up in **March**.", "money")
	closed := w.start(member, "Slate", "Grey, from March.")
	w.change(member, closed, map[string]any{"closed": true})
	find := func(who, text string, roles ...string) []string {
		t.Helper()
		u := &access.User{UserID: "sub-" + who, Email: who, Roles: roles}
		found, err := w.svc.Find(access.ContextWithUser(t.Context(), u), u, text, 0)
		require.NoError(t, err)
		out := []string{}
		for _, f := range found {
			assert.Equal(t, "Stores", f.Project)
			assert.NotContains(t, f.Excerpt, "**")
			out = append(out, f.Title)
		}
		return out
	}
	assert.Equal(t, []string{"Slate", "Rent"}, find(viewer, "march"))
	assert.Equal(t, []string{"Rent"}, find(viewer, "march money"))
	assert.Empty(t, find(viewer, ""))
	assert.Empty(t, find(outside, "march"))
	assert.Empty(t, find(member, "march", "no-feedback"))
	assert.Equal(t, "/projects/p%2F1/discussions/t1", PagePath("p/1", "t1"))
}

// With any one table away every route that reads it answers that it failed, and
// says nothing of what the database said.
func TestTheDatabaseFailsRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.start(member, "Rent", "It goes up.")
	step := w.change(member, id, map[string]any{"title": "The rent"})
	type call struct{ method, path, body string }
	whole := call{"GET", inP1 + "/" + id, ""}
	link := call{"PUT", inP1 + "/" + id + "/work/OPS-42", "{}"}
	change := call{"PATCH", inP1 + "/" + id, `{"title":"x","closed":true}`}
	for table, calls := range map[string][]call{
		"portal_threads":       {whole, {"GET", inP1 + "/list", ""}, {"GET", inP1 + "/tags", ""}},
		"portal_thread_events": {whole, change, {"GET", inP1 + "/list", ""}, {"POST", inP1, `{"title":"x","body":"x"}`}},
		"portal_thread_files":  {whole},
		"portal_thread_work":   {whole, link},
		"project_topic_news":   {{"GET", inP1 + "/following", ""}, {"PUT", inP1 + "/following", `{"news":"all"}`}},
		"undo_steps":           {change},
	} {
		w.run(`ALTER TABLE ` + table + ` RENAME TO gone`)
		for _, c := range calls {
			rec := w.send(member, c.method, c.path, c.body)
			assert.Equal(t, http.StatusInternalServerError, rec.Code, "%s: %s %s: %s", table, c.method, c.path, rec.Body)
			assert.NotContains(t, rec.Body.String(), "relation", table)
		}
		w.run(`ALTER TABLE gone RENAME TO ` + table)
	}
	assert.Equal(t, "The rent", w.whole(member, id).Title, "a change that failed changed nothing")
	role := w.roles[member]
	delete(w.roles, member)
	w.takeBack(http.StatusForbidden, member, step)
	w.roles[member] = role

	// A topic is deleted as every thread is: also when the way back cannot be
	// kept, which the answer then does not offer.
	w.run(`ALTER TABLE undo_steps RENAME TO gone`)
	var out Changed
	w.ask(http.StatusOK, member, http.MethodDelete, inP1+"/"+id, nil, &out)
	assert.Nil(t, out.Undo)
}
