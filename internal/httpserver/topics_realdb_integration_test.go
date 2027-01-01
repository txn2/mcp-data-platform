//go:build integration

package httpserver

// The wiring proof for #3597: the assembled platform on a real Postgres, driven
// by the MCP client and the portal's own routes. The topics of a project are
// written by everyone who can open it, in the portal and by an assistant, are
// told and found, and reach nobody else.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const portalAPI = "/api/v1/portal"

// ok is a route of the portal, which has to answer want.
func (p *person) ok(want int, method, path string, body any) map[string]any {
	p.d.t.Helper()
	status, out := p.http(method, portalAPI+path, body)
	require.Equal(p.d.t, want, status, "%s %s: %v", method, path, out)
	return out
}

func (p *person) read(path string) map[string]any {
	p.d.t.Helper()
	return p.ok(http.StatusOK, http.MethodGet, path, nil)
}

// said is everything a route or a tool answered, refusals too.
func (p *person) said(method, path string, body any) string {
	p.d.t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(context.Background(), method, p.d.base+portalAPI+path, strings.NewReader(string(raw)))
	require.NoError(p.d.t, err)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: bearer{p.key}}).Do(req)
	require.NoError(p.d.t, err)
	defer func() { _ = res.Body.Close() }()
	out, err := io.ReadAll(res.Body)
	require.NoError(p.d.t, err)
	return string(out)
}

func (p *person) told(tool string, args map[string]any) string {
	p.d.t.Helper()
	args["session_id"], args["purpose"] = p.sid, "Checking what this person can find."
	res, err := p.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	require.NoError(p.d.t, err)
	out, err := json.Marshal(res)
	require.NoError(p.d.t, err)
	return string(out)
}

// shop is a project sam leads, with dana as a Viewer.
func (d *deployment) shop(name string) string {
	d.t.Helper()
	id, _ := d.sam.project(name)
	d.sam.ok(http.StatusOK, http.MethodPost, "/projects/"+id+"/members", map[string]any{"members": []any{map[string]any{"email": "dana@example.com", "role": "viewer"}}})
	return id
}

// names is one field of every row of a list.
func names(list any, field string) []any {
	out := []any{}
	rows, _ := list.([]any)
	for _, row := range rows {
		out = append(out, at(row, field))
	}
	return out
}

// notices is what p's Notifications say, the newest first.
func (p *person) notices() []any {
	p.d.t.Helper()
	list := p.read("/notifications/list")
	rows, _ := list["items"].([]any)
	return rows
}

// TestRealDB_ATopicFromItsStartToItsEnd: started by a Viewer, answered by an
// assistant, answered for good, pinned, closed, opened, made into work, changed,
// deleted, and each of those taken back.
func TestRealDB_ATopicFromItsStartToItsEnd(t *testing.T) {
	d := deploy(t)
	id := d.shop("Harbor Street")
	topics := "/projects/" + id + "/topics"

	made := d.dana.ok(http.StatusCreated, http.MethodPost, topics, map[string]any{"title": " Which\tslate ", "tags": []any{"Hero", "hero", "Q3"}, "body": "The **dark** one, or the [light](https://example.com)?"})
	topic, _ := made["id"].(string)
	assert.Equal(t, []any{"Which slate", "The dark one, or the light?", []any{"hero", "q3"}, "dana@example.com", 0.0, false, false}, []any{
		made["title"], made["excerpt"], made["tags"], at(made, "started", "email"), made["replies"], made["new"], made["pinned"],
	})
	for _, bad := range []map[string]any{{"body": "x"}, {"title": "x"}, {"title": strings.Repeat("x", 201), "body": "x"}, {"title": "x", "body": "x", "tags": []any{strings.Repeat("x", 51)}}} {
		d.dana.ok(http.StatusBadRequest, http.MethodPost, topics, bad)
	}

	// The Lead sees it is new, in the list, beside the tab and in the Inbox.
	list := d.sam.read(topics + "/list?f.show=open")
	assert.Equal(t, []any{topic}, names(list["items"], "id"))
	assert.Equal(t, true, at(list, "items", 0, "new"))
	assert.Equal(t, map[string]any{"open": 1.0, "new": 1.0}, d.sam.read("/projects/" + id + "/header")["topics"])
	inbox := d.sam.read("/threads/list?f.new=yes")
	require.Equal(t, []any{topic}, names(inbox["items"], "id"))
	assert.Equal(t, map[string]any{"type": "project", "id": id, "name": "Which slate"}, at(inbox, "items", 0, "about"))
	require.Eventually(t, func() bool { return len(d.sam.notices()) == 1 }, 20*time.Second, 100*time.Millisecond, "a Lead is told of a new topic")
	assert.Contains(t, fmt.Sprint(d.sam.notices()[0]), "/projects/"+id+"/discussions/"+topic)
	d.sam.ok(http.StatusOK, http.MethodPost, "/threads/"+topic+"/read", nil)
	assert.Equal(t, map[string]any{"open": 1.0, "new": 0.0}, d.sam.read("/projects/" + id + "/header")["topics"])

	// The Lead's assistant lists it, reads it and answers it.
	found := d.sam.call("manage_feedback", map[string]any{"action": "list", "project_id": id, "query": "slate DARK", "tags": []any{"hero"}})
	assert.Equal(t, []any{topic}, names(found["topics"], "id"))
	reply, _ := d.sam.call("manage_feedback", map[string]any{"action": "reply", "thread_id": topic, "body": "The dark one."})["id"].(string)
	require.NotEmpty(t, reply)
	got := d.sam.call("manage_feedback", map[string]any{"action": "get", "thread_id": topic})
	assert.Equal(t, []any{"The **dark** one, or the [light](https://example.com)?", "The dark one."}, names(got["events"], "body"))
	assert.Equal(t, true, at(got, "topic", "last", "assistant"))
	assert.Equal(t, map[string]any{"pin": true, "change": true}, at(got, "topic", "can"))
	require.Eventually(t, func() bool { return len(d.dana.notices()) == 1 }, 20*time.Second, 100*time.Millisecond, "whoever wrote in it is told of a reply")

	// Who started it marks the answer, and does not pin.
	one := topics + "/" + topic
	d.dana.ok(http.StatusForbidden, http.MethodPatch, one, map[string]any{"pinned": true})
	first, _ := at(d.dana.read(one), "events", 0, "id").(string)
	d.dana.ok(http.StatusBadRequest, http.MethodPatch, one, map[string]any{"answer": first})
	d.dana.ok(http.StatusOK, http.MethodPatch, one, map[string]any{"answer": reply})
	assert.Equal(t, reply, d.sam.read(one)["answer"])
	undo, _ := at(d.sam.ok(http.StatusOK, http.MethodPatch, one, map[string]any{"pinned": true, "title": "Slate"}), "undo", "id").(string)
	assert.Equal(t, []any{true, "Slate"}, []any{d.dana.read(one)["pinned"], d.dana.read(one)["title"]})
	d.dana.ok(http.StatusNotFound, http.MethodPost, "/undo/"+undo, nil)
	d.sam.ok(http.StatusOK, http.MethodPost, "/undo/"+undo, nil)
	assert.Equal(t, []any{false, "Which slate"}, []any{d.dana.read(one)["pinned"], d.dana.read(one)["title"]})

	// Closed, it is read and takes no reply by either way until it is open.
	undo, _ = at(d.dana.ok(http.StatusOK, http.MethodPatch, one, map[string]any{"closed": true}), "undo", "id").(string)
	assert.Equal(t, "dana@example.com", at(d.sam.read(one), "closed", "email"))
	d.sam.ok(http.StatusConflict, http.MethodPost, "/threads/"+topic+"/events", map[string]any{"event_type": "comment", "body": "late"})
	_, refused := d.sam.try("manage_feedback", map[string]any{"action": "reply", "thread_id": topic, "body": "late"})
	assert.Contains(t, refused, "closed")
	assert.Empty(t, d.sam.read(topics + "/list?f.show=open")["items"])
	assert.Equal(t, []any{topic}, names(d.sam.read(topics + "/list?f.show=closed")["items"], "id"))
	d.dana.ok(http.StatusOK, http.MethodPost, "/undo/"+undo, nil)
	assert.Nil(t, d.sam.read(one)["closed"])
	assert.Len(t, d.sam.read(one)["events"], 2, "closing it by mistake left nothing behind")
	d.sam.call("manage_feedback", map[string]any{"action": "resolve", "thread_id": topic, "project_id": id})
	d.sam.call("manage_feedback", map[string]any{"action": "update", "thread_id": topic, "closed": false})
	assert.Len(t, d.sam.read(one)["events"], 4, "closed and opened again, on its timeline")

	// The audit log has that the tool changed it, and not the words.
	d.sam.call("manage_feedback", map[string]any{"action": "update", "thread_id": topic, "tags": []any{"qzkept"}})
	require.Eventually(t, func() bool {
		return d.count(`SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_feedback' AND parameters->>'thread_id' = $1 AND parameters->>'tags' = '[REDACTED]'`, topic) == 1
	}, 20*time.Second, 100*time.Millisecond)
	assert.Zero(t, d.count(`SELECT count(*) FROM audit_logs WHERE audit_logs::text LIKE '%qzkept%'`))

	// The general routes do not change a topic behind its own.
	for _, change := range []map[string]any{{"visibility": "shared"}, {"status": "resolved"}} {
		for _, who := range []*person{d.dana, d.sam, d.root} {
			who.ok(http.StatusBadRequest, http.MethodPatch, "/threads/"+topic, change)
		}
	}
	d.sam.ok(http.StatusBadRequest, http.MethodPost, "/threads/"+topic+"/validation-request", nil)
	assert.Contains(t, d.sam.told("manage_feedback", map[string]any{"action": "resolve", "thread_id": topic}), "with project_id")
	d.root.ok(http.StatusBadRequest, http.MethodPost, "/threads/"+topic+"/insight", nil)
	assert.Zero(t, d.count(`SELECT count(*) FROM memory_records`), "what a team said is not put before the reviewers of knowledge")
	assert.Equal(t, 1, d.count(`SELECT count(*) FROM portal_threads WHERE id = $1 AND visibility = 'internal' AND status = 'open'`, topic))
	d.dana.ok(http.StatusConflict, http.MethodDelete, "/threads/"+topic+"/events/"+first, nil)

	// A work item made from the reply; a Viewer makes none.
	ref := d.sam.item(id, "Order the slate")
	d.dana.ok(http.StatusForbidden, http.MethodPut, one+"/work/"+ref, map[string]any{"event": reply})
	d.sam.call("manage_feedback", map[string]any{"action": "update", "thread_id": topic, "work_ref": ref, "event_id": reply})
	assert.Equal(t, []any{map[string]any{"reference": ref, "title": "Order the slate", "state": "todo", "event": reply}}, d.dana.read(one)["work"])
	other, _ := d.sam.project("Elsewhere")
	foreign := d.sam.item(other, "Not of this project")
	d.sam.ok(http.StatusNotFound, http.MethodPut, one+"/work/"+foreign, map[string]any{"event": reply})
	d.sam.ok(http.StatusNotFound, http.MethodGet, "/projects/"+other+"/topics/"+topic, nil)

	// Found by the portal's search and an assistant's, for as long as it is there.
	hits := d.dana.read("/search/results?q=" + url.QueryEscape("dark slate"))
	require.NotEmpty(t, hits["items"])
	assert.Equal(t, "https://portal.example.com/portal/projects/"+id+"/discussions/"+topic, at(hits, "items", 0, "path"))
	assert.Contains(t, d.dana.told("search", map[string]any{"intent": "dark slate"}), topic)

	// Who is told what is each person's own choice.
	assert.Equal(t, map[string]any{"news": "mine", "others": 1.0}, d.dana.read(topics+"/following"))
	assert.Equal(t, map[string]any{"news": "mine", "others": 0.0}, d.sam.ok(http.StatusOK, http.MethodPut, topics+"/following", map[string]any{"news": "mine"}))
	d.dana.ok(http.StatusCreated, http.MethodPost, topics, map[string]any{"title": "Second", "body": "x"})
	d.sam.call("manage_feedback", map[string]any{"action": "update", "project_id": id, "news": "all"})
	d.dana.ok(http.StatusCreated, http.MethodPost, topics, map[string]any{"title": "Third", "body": "x"})
	require.Eventually(t, func() bool { return strings.Contains(fmt.Sprint(d.sam.notices()), "Third") }, 20*time.Second, 100*time.Millisecond)
	assert.NotContains(t, fmt.Sprint(d.sam.notices()), "Second")

	undo, _ = at(d.dana.ok(http.StatusOK, http.MethodDelete, one, nil), "undo", "id").(string)
	d.sam.ok(http.StatusNotFound, http.MethodGet, one, nil)
	assert.NotContains(t, d.dana.said(http.MethodGet, "/search/results?q="+url.QueryEscape("dark slate"), nil), topic)
	d.dana.ok(http.StatusOK, http.MethodPost, "/undo/"+undo, nil)
	d.sam.read(one)
	gone := d.dana.call("manage_feedback", map[string]any{"action": "delete", "thread_id": topic, "project_id": id})
	assert.Equal(t, true, gone["deleted"])
	d.sam.ok(http.StatusNotFound, http.MethodGet, one, nil)
}

// TestRealDB_ATopicReachesNobodyElse: planted words in a title, a tag, a first
// message and a reply, and every way a person reads what others wrote.
func TestRealDB_ATopicReachesNobodyElse(t *testing.T) {
	const planted = "qx7planted"
	d := deploy(t)
	id := d.shop("Payroll " + planted)
	topics := "/projects/" + id + "/topics"
	cleo := &person{d: d, key: d.tokens["cleo"]} // no tool is a client's
	d.sam.ok(http.StatusOK, http.MethodPost, "/projects/"+id+"/members", map[string]any{"members": []any{map[string]any{"email": "cleo@example.com", "role": "member"}}})
	made := d.sam.ok(http.StatusCreated, http.MethodPost, topics, map[string]any{
		"title": planted + " salaries", "tags": []any{planted}, "body": planted + " @kim(example.com) @dana(example.com) @cleo(example.com)",
	})
	topic, _ := made["id"].(string)
	event, _ := d.dana.ok(http.StatusCreated, http.MethodPost, "/threads/"+topic+"/events", map[string]any{"event_type": "comment", "body": planted + " my own"})["id"].(string)
	require.Eventually(t, func() bool { return strings.Contains(fmt.Sprint(d.dana.notices()), planted) }, 20*time.Second, 100*time.Millisecond, "named in it, and on the team")

	read := func(p *person) map[string]string {
		out := map[string]string{}
		for _, path := range []string{
			topics + "/list", topics + "/list?q=" + planted, topics + "/tags", topics + "/following", topics + "/" + topic, "/projects/" + id + "/header",
			"/threads/" + topic, "/threads/" + topic + "/events", "/threads/" + topic + "/conversation", "/threads/" + topic + "/chain",
			"/threads/" + topic + "/events/" + event + "/revisions", "/threads?project_id=" + id, "/threads?project_id=" + id + "&messages=true",
			"/threads/of-page/files?project_id=" + id, "/threads/list", "/threads/list?q=" + planted, "/threads/naming-me", "/threads/counts?target_type=project&ids=" + id,
			"/feedback/activity", "/worklist/mentions", "/worklist/practitioner", "/worklist/sme", "/waiting", "/notifications", "/notifications/list", "/notifications/list?q=" + planted,
			"/search?q=" + planted, "/search/results?q=" + planted, "/mention-candidates?target_type=project&target_id=" + id + "&q=",
		} {
			out[path] = p.said(http.MethodGet, path, nil)
		}
		for name, args := range map[string]map[string]any{
			"search": nil, "list": {"action": "list", "project_id": id}, "find": {"action": "list", "project_id": id, "query": planted}, "waiting": {"action": "list"},
			"get": {"action": "get", "thread_id": topic}, "reply": {"action": "reply", "thread_id": topic, "body": "x"},
			"update": {"action": "update", "thread_id": topic, "title": "x"}, "delete": {"action": "delete", "thread_id": topic, "project_id": id},
			"create": {"action": "create", "project_id": id, "title": "x", "body": "x"}, "news": {"action": "update", "project_id": id, "news": "all"},
		} {
			switch {
			case p.session == nil:
			case args == nil:
				out[name] = p.told("search", map[string]any{"intent": planted})
			default:
				out["manage_feedback "+name] = p.told("manage_feedback", args)
			}
		}
		out["react"] = p.said(http.MethodPut, "/threads/"+topic+"/events/"+event+"/reaction", map[string]any{"reaction": "👍"})
		out["change"] = p.said(http.MethodPatch, topics+"/"+topic, map[string]any{"closed": true})
		out["edit"] = p.said(http.MethodPatch, "/threads/"+topic+"/events/"+event, map[string]any{"body": "x"})
		out["remove"] = p.said(http.MethodDelete, "/threads/"+topic, nil)
		return out
	}
	// The question itself comes back in some answers; what was found does not.
	silent := func(p *person, who string) {
		t.Helper()
		for route, answer := range read(p) {
			assert.NotContains(t, strings.ReplaceAll(answer, `"query":"`+planted+`"`, ""), planted, "%s: %s", who, route)
			assert.NotContains(t, answer, "salaries", "%s: %s", who, route)
		}
		for _, path := range []string{"/threads/list", "/notifications/list", "/feedback/activity", "/worklist/mentions"} {
			answer := p.read(path)
			assert.Equal(t, 0.0, answer["total"], "%s: %s counts nothing", who, path)
		}
		assert.Equal(t, 0.0, p.read("/notifications/unread-count")["unread"], who)
	}
	// The same ways of a Viewer, who was named in it: what is silent below is
	// not silent because it says nothing to anybody.
	shown, says := read(d.dana), 0
	for _, route := range []string{
		topics + "/list", topics + "/tags", topics + "/" + topic, "/threads/" + topic, "/threads/" + topic + "/conversation",
		"/threads/list", "/threads/list?q=" + planted, "/feedback/activity", "/worklist/mentions", "/notifications/list", "/search/results?q=" + planted,
		"manage_feedback list", "manage_feedback find", "manage_feedback get", "search",
	} {
		says++
		assert.Contains(t, shown[route], planted, route)
	}
	require.Equal(t, 15, says)
	silent(d.kim, "of another team")
	silent(cleo, "of an external persona, named on the team")
	assert.Contains(t, d.dana.said(http.MethodGet, topics+"/list", nil), planted)
	assert.Contains(t, d.root.said(http.MethodGet, topics+"/list", nil), planted, "an administrator opens every project")
	before := d.count(`SELECT count(*) FROM portal_thread_events WHERE thread_id = $1`, topic)
	d.sam.ok(http.StatusNoContent, http.MethodDelete, "/projects/"+id+"/members?email=dana@example.com", nil)
	silent(d.dana, "taken off the team")
	assert.Equal(t, before, d.count(`SELECT count(*) FROM portal_thread_events WHERE thread_id = $1`, topic), "nobody of them wrote anything")
	assert.Zero(t, d.count(`SELECT count(*) FROM notifications WHERE recipient IN ('kim@example.com', 'cleo@example.com') AND payload::text LIKE '%'||$1||'%'`, planted), "and none was ever told")
}

// TestRealDB_ASubProjectsTopicsAreItsTeams: a person of the sub-project reads its
// topics and not those of the project above; the Lead above reads both.
func TestRealDB_ASubProjectsTopicsAreItsTeams(t *testing.T) {
	d := deploy(t)
	above, _ := d.sam.project("Stores")
	below, _ := d.sam.call("manage_project", map[string]any{"command": "create", "name": "Harbor Street", "parent": above})["id"].(string)
	require.NotEmpty(t, below)
	d.sam.ok(http.StatusOK, http.MethodPost, "/projects/"+below+"/members", map[string]any{"members": []any{map[string]any{"email": "dana@example.com", "role": "member"}}})
	for _, id := range []string{above, below} {
		d.sam.ok(http.StatusCreated, http.MethodPost, "/projects/"+id+"/topics", map[string]any{"title": "Rent", "body": "The rent."})
	}
	assert.Equal(t, 1.0, d.dana.read("/projects/" + below + "/topics/list")["total"])
	d.dana.ok(http.StatusNotFound, http.MethodGet, "/projects/"+above+"/topics/list", nil)
	assert.Equal(t, 1.0, d.dana.read("/threads/list")["total"])
	assert.Equal(t, 2.0, d.sam.read("/threads/list")["total"])
	assert.Len(t, d.dana.read("/search/results?q=rent&kind=feedback")["items"], 1)
}

// TestRealDB_TwoThousandTopics are listed, searched and counted in under a
// second. Each is asked for up to three times: what else the machine does in that
// second is not the time of the list.
func TestRealDB_TwoThousandTopics(t *testing.T) {
	d := deploy(t)
	id := d.shop("Harbor Street")
	_, err := d.db.ExecContext(t.Context(), `INSERT INTO portal_threads (id, kind, target_type, project_id, title, tags, author_id, author_email, status, created_at, updated_at)
		SELECT 'many-' || n, 'comment', 'project', $1, 'Topic ' || n, ARRAY['tag' || n % 20], 'sub-kim', 'kim@example.com', CASE WHEN n % 3 = 0 THEN 'resolved' ELSE 'open' END, NOW() - n * INTERVAL '1 minute', NOW()
		  FROM generate_series(1, 2000) n`, id)
	require.NoError(t, err)
	_, err = d.db.ExecContext(t.Context(), `INSERT INTO portal_thread_events (id, thread_id, event_type, body, author_id, author_email, created_at)
		SELECT 'many-' || n || '-' || m, 'many-' || n, 'comment', repeat('What was said about the delivery of the shelves. ', 20) || CASE WHEN n = 1777 AND m = 9 THEN 'zanzibar' ELSE '' END, 'sub-kim', 'kim@example.com', NOW() - n * INTERVAL '1 minute' + m * INTERVAL '1 second'
		  FROM generate_series(1, 2000) n, generate_series(1, 10) m`)
	require.NoError(t, err)
	_, err = d.db.ExecContext(t.Context(), `ANALYZE portal_threads, portal_thread_events`)
	require.NoError(t, err)
	topics := "/projects/" + id + "/topics"
	d.dana.read(topics + "/list")
	quick := func(path string, read func()) {
		var took time.Duration
		for range 3 {
			start := time.Now()
			read()
			took = time.Since(start)
			t.Logf("%s: %s", path, took)
			if took < time.Second {
				return
			}
		}
		assert.Less(t, took, time.Second, path)
	}
	for path, total := range map[string]float64{
		topics + "/list": 2000, topics + "/list?f.show=open&page=20": 1334, topics + "/list?q=zanzibar": 1, topics + "/list?q=shelves&f.tag=tag3": 100,
		"/threads/list": 2000, "/threads/list?q=zanzibar": 1,
	} {
		quick(path, func() { assert.Equal(t, total, d.dana.read(path)["total"], path) })
	}
	for _, path := range []string{topics + "/tags", "/projects/" + id + "/header", "/search/results?q=zanzibar"} {
		quick(path, func() { d.dana.read(path) })
	}
}

// attach uploads a file for a message that is not posted yet.
func (p *person) attach(want int, place, name, content string) map[string]any {
	p.d.t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	require.NoError(p.d.t, form.WriteField("discussion", place))
	part, err := form.CreateFormFile("file", name)
	require.NoError(p.d.t, err)
	_, err = io.WriteString(part, content)
	require.NoError(p.d.t, err)
	require.NoError(p.d.t, form.Close())
	req, err := http.NewRequestWithContext(p.d.t.Context(), http.MethodPost, p.d.base+"/api/v1/resources", &buf)
	require.NoError(p.d.t, err)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := (&http.Client{Transport: bearer{p.key}}).Do(req)
	require.NoError(p.d.t, err)
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	require.Equal(p.d.t, want, res.StatusCode, "%v", out)
	return out
}

// TestRealDB_TheFilesOfATopic: a Viewer attaches one, which is kept in the
// project's library, is named in the topic, its list and its notice, and is
// nobody's of another team, its name included.
func TestRealDB_TheFilesOfATopic(t *testing.T) {
	d := deploy(t)
	id := d.shop("Harbor Street")
	topics, place := "/projects/"+id+"/topics", "project:"+id
	topic, _ := d.sam.ok(http.StatusCreated, http.MethodPost, topics, map[string]any{"title": "Slate", "body": "Which one?"})["id"].(string)
	d.kim.attach(http.StatusNotFound, place, "x.txt", "x")
	file, _ := d.dana.attach(http.StatusCreated, place, "samples.txt", "dark and light")["id"].(string)
	assert.Equal(t, 1, d.count(`SELECT count(*) FROM resources WHERE id = $1 AND scope = 'project' AND scope_id = $2 AND path = 'discussions'`, file, id))
	assert.Equal(t, 1, d.count(`SELECT count(*) FROM portal_thread_uploads WHERE resource_id = $1 AND project_id = $2 AND page_id IS NULL`, file, id))
	d.dana.ok(http.StatusCreated, http.MethodPost, "/threads/"+topic+"/events", map[string]any{"event_type": "comment", "body": "", "attachments": []string{file}})
	assert.Zero(t, d.count(`SELECT count(*) FROM portal_thread_uploads`))

	read := d.sam.read(topics + "/" + topic)
	assert.Equal(t, "samples.txt", at(read, "events", 1, "files", 0, "name"))
	assert.Equal(t, 1.0, at(d.sam.read(topics+"/list"), "items", 0, "files"))
	assert.Equal(t, "samples.txt", at(d.sam.call("manage_feedback", map[string]any{"action": "get", "thread_id": topic}), "events", 1, "files", 0, "name"))
	require.Eventually(t, func() bool { return strings.Contains(fmt.Sprint(d.sam.notices()), "samples.txt") }, 20*time.Second, 100*time.Millisecond)
	for _, path := range []string{topics + "/" + topic, "/threads/" + topic + "/events", "/threads/of-page/files?project_id=" + id} {
		assert.NotContains(t, d.kim.said(http.MethodGet, path, nil), "samples", path)
	}
	status, _ := d.kim.http(http.MethodGet, "/api/v1/resources/"+file, nil)
	assert.Equal(t, http.StatusNotFound, status)

	// A topic is started with a file alone.
	file, _ = d.dana.attach(http.StatusCreated, place, "samples.txt", "again")["id"].(string)
	made := d.dana.ok(http.StatusCreated, http.MethodPost, topics, map[string]any{"title": "Only a file", "attachments": []string{file}})
	assert.Equal(t, 1.0, made["files"])
	assert.Equal(t, 1, d.count(`SELECT count(*) FROM resources WHERE id = $1 AND filename = 'samples-2.txt'`, file), "a taken name is numbered")
}
