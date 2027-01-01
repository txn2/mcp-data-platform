//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3597: the Discussions of a project. A person starts and reads
// topics on the project's page, which a browser drives
// (ui/e2e/comments/discussions.spec.ts); an assistant through manage_feedback.
//
// The third criterion, the last release serving on the migrated database, needs
// two releases at once and is held by test/upgrade: the new release writes a
// topic while the last one lists and writes conversations of its own.
//
// Wire forms: title, body, query, show, thread_id and project_id are strings on
// manage_feedback, pinned and closed booleans, tags and attachments arrays of
// strings, tags also an empty one. The routes take the same as JSON objects.

const topicLife3597 = "a topic is started, answered, pinned, closed, opened, marked answered and deleted"

// topics3597 is a route under the topics of the project.
func (w *work3259) topics3597(rest string) string { return w.path("/topics" + rest) }

// start3597 starts a topic as c and gives its id.
func (w *work3259) start3597(t *testing.T, c *client, title, body string) string {
	t.Helper()
	status, out := c.rest(http.MethodPost, w.topics3597(""), jsonBody(t, map[string]any{"title": title, "body": body}))
	if status != http.StatusCreated || asString(out["id"]) == "" {
		t.Fatalf("starting %q: %d %v", title, status, out)
	}
	return asString(out["id"])
}

// TestIssue3597_ATopicInThePortal is criterion 1 as a Lead does it on the page.
func TestIssue3597_ATopicInThePortal(t *testing.T) {
	w := newWork3259(t, "Discussed")
	title := nonce("Which slate ")
	browser3724(t, keyOwner2892, topicLife3597, "DISCUSSIONS=/portal/projects/"+w.id+"/discussions", "TOPIC_TITLE="+title)
	if left := w.lead.got(w.topics3597("/list")); left["total"] != 0.0 {
		t.Errorf("after it was deleted the project still lists %v", left)
	}
}

// TestIssue3597_ATopicThroughTheTool is criterion 1 for an assistant: a Viewer's
// starts one, the Lead's finds and answers it, and each of the changes a person
// makes on the page is made by the tool and shown by the portal.
func TestIssue3597_ATopicThroughTheTool(t *testing.T) {
	w := newWork3259(t, "Assisted talk")
	w.member(t, emailPeer2892, "viewer")
	word := unique1568()
	do := func(c *client, args map[string]any) map[string]any {
		t.Helper()
		return c.call("manage_feedback", args)
	}
	started := do(w.peer, map[string]any{"action": "create", "project_id": w.id, "title": "Slate " + word, "tags": []any{"hero"}, "body": "The **dark** one?"})
	topic := asString(started["id"])
	if topic == "" {
		t.Fatalf("starting a topic answered %v", started)
	}
	list := asList(do(w.lead, map[string]any{"action": "list", "project_id": w.id, "query": "dark " + word, "show": "open", "tags": []any{"hero"}})["topics"])
	if len(list) != 1 || list[0]["id"] != topic {
		t.Fatalf("the Lead's assistant finds %v", list)
	}
	picture := w.picture3742(t)
	reply := asString(do(w.lead, map[string]any{"action": "reply", "thread_id": topic, "body": "This one.", "attachments": []any{picture}})["id"])
	do(w.lead, map[string]any{"action": "reply", "thread_id": topic, "body": "Or this.", "attachments": []any{picture}})
	events := asList(do(w.peer, map[string]any{"action": "get", "thread_id": topic})["events"])
	if len(events) != 3 || events[1]["id"] != reply || len(asList(events[1]["files"])) != 1 || len(asList(events[2]["files"])) != 1 {
		t.Fatalf("the topic as read: %v", events)
	}

	page := func() map[string]any { return w.lead.got(w.topics3597("/" + topic)) }
	do(w.peer, map[string]any{"action": "update", "thread_id": topic, "answer_event_id": reply})
	do(w.lead, map[string]any{"action": "update", "thread_id": topic, "pinned": true, "tags": []any{}})
	if now := page(); now["answer"] != reply || now["pinned"] != true || len(now["tags"].([]any)) != 0 {
		t.Errorf("answered, pinned and without tags: %v", now)
	}
	if _, refused, err := w.peer.callRaw("manage_feedback", map[string]any{"action": "update", "thread_id": topic, "pinned": false}); err != nil || page()["pinned"] != true {
		t.Errorf("a Viewer took the pin off: %q %v", refused, err)
	}
	do(w.peer, map[string]any{"action": "update", "thread_id": topic, "closed": true})
	if now := asMap(page()["closed"]); now["email"] != emailPeer2892 {
		t.Errorf("closed by %v", now)
	}
	if res, refused, err := w.lead.callRaw("manage_feedback", map[string]any{"action": "reply", "thread_id": topic, "body": "Late."}); err != nil || !res.IsError || !strings.Contains(refused, "closed") {
		t.Errorf("a closed topic took a reply: %q %v", refused, err)
	}
	do(w.lead, map[string]any{"action": "update", "thread_id": topic, "closed": false})
	do(w.lead, map[string]any{"action": "reply", "thread_id": topic, "body": "In time."})
	do(w.lead, map[string]any{"action": "delete", "thread_id": topic, "project_id": w.id})
	if status, out := w.peer.rest(http.MethodGet, w.topics3597("/"+topic), http.NoBody); status != http.StatusNotFound {
		t.Errorf("a deleted topic is still read: %d %v", status, out)
	}
}

// mailed3597 is how many messages to a person have the words in their subject.
func mailed3597(t *testing.T, to, words string) int {
	t.Helper()
	out := getJSON(t, mailpitBase()+"/api/v1/search?query="+url.QueryEscape(fmt.Sprintf("to:%s subject:%q", to, words)), "")
	return len(asList(out["messages"]))
}

// TestIssue3597_ATopicReachesNobodyElse is criterion 2. The planted words are in
// the title, a tag and the first message, which names everybody; each way to
// read is asked by a person never on the team, by one taken off it, and by one
// of an external persona who is on it, and first by a member, whom it answers.
func TestIssue3597_ATopicReachesNobodyElse(t *testing.T) {
	w := newWork3259(t, "Payroll")
	w.member(t, emailPeer2892, "member")
	_, outsideEmail, external := issue2257ExternalAccount(t, w.admin, "3597", map[string]any{"portal": map[string]any{"feedback": true}})
	// Nobody can add them, and somebody named before their persona was made
	// external is still there.
	if _, err := devDB(t).ExecContext(t.Context(), `INSERT INTO project_members (project_id, email, role, added_by) VALUES ($1, $2, 'member', $3)`, w.id, outsideEmail, devOwnerEmail); err != nil {
		t.Fatalf("naming a person of an external persona on the team: %v", err)
	}
	planted := "zq" + unique1568()
	status, made := w.lead.rest(http.MethodPost, w.topics3597(""), jsonBody(t, map[string]any{
		"title": planted + " salaries", "tags": []any{planted}, "body": planted + " " + mentionOf(emailPeer2892) + " " + mentionOf(outsideEmail),
	}))
	topic := asString(made["id"])
	if status != http.StatusCreated || topic == "" {
		t.Fatalf("starting the topic: %d %v", status, made)
	}
	waitFor(t, "the email that names the member", func() (bool, string) {
		return mailed3597(t, emailPeer2892, planted) == 1, "searching mailpit"
	})

	const portal = "/api/v1/portal"
	routes := []string{
		w.topics3597("/list"), w.topics3597("/tags"), w.topics3597("/" + topic), threads3596 + "/" + topic, threads3596 + "/" + topic + "/events",
		threads3596 + "/list?q=" + planted, portal + "/feedback/activity", portal + "/notifications/list?q=" + planted, portal + "/search/results?q=" + planted,
	}
	picker := portal + "/mention-candidates?target_type=project&target_id=" + w.id + "&q="
	tools := map[string]map[string]any{
		"search":                 {"intent": planted},
		"manage_feedback list":   {"action": "list", "project_id": w.id},
		"manage_feedback get":    {"action": "get", "thread_id": topic},
		"manage_feedback delete": {"action": "delete", "thread_id": topic, "project_id": w.id},
	}
	// The question comes back in some answers; what is found does not.
	clean := func(answer any) string { return strings.ReplaceAll(asJSON(answer), `"query":"`+planted+`"`, "") }
	silent := func(who string, get func(path string) (int, map[string]any), c *client) {
		t.Helper()
		for _, path := range routes {
			if status, out := get(path); strings.Contains(clean(out), planted) {
				t.Errorf("%s reads it at %s: %d %v", who, path, status, out)
			}
		}
		if _, out := get(picker); strings.Contains(asJSON(out), devOwnerEmail) {
			t.Errorf("%s is offered the project's people: %v", who, out)
		}
		if c == nil {
			return
		}
		for name, args := range tools {
			tool, _, _ := strings.Cut(name, " ")
			if _, answer, err := c.callRaw(tool, args); err != nil || strings.Contains(strings.ReplaceAll(answer, `"query":"`+planted+`"`, ""), planted) {
				t.Errorf("%s reads it through %s: %s %v", who, name, answer, err)
			}
		}
	}
	as := func(c *client) func(string) (int, map[string]any) {
		return func(path string) (int, map[string]any) { return c.rest(http.MethodGet, path, http.NoBody) }
	}
	for _, path := range routes {
		if status, out := as(w.peer)(path); status != http.StatusOK || !strings.Contains(clean(out), planted) {
			t.Errorf("a member does not read it at %s, so nobody else's silence there says anything: %d %v", path, status, out)
		}
	}
	silent("a person of no team", as(w.outside), w.outside)
	silent("a person of an external persona", func(path string) (int, map[string]any) { return external.do(t, http.MethodGet, path, nil) }, nil)
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	silent("a person taken off the team", as(w.peer), w.peer)

	// A second one names them again. The administrator, who opens every
	// project, is told: by then the others would have been.
	later := "zr" + unique1568()
	w.start3597(t, w.lead, later, mentionOf(emailPeer2892)+" "+mentionOf(outsideEmail)+" "+mentionOf(adminEmail3597(t, w.admin)))
	waitFor(t, "the notice of who may read it", func() (bool, string) {
		return len(inbox3596(t, w.admin, later)) == 1, "reading the Inbox"
	})
	if got := inbox3596(t, w.peer, later); len(got) != 0 {
		t.Errorf("a person taken off the team was told %v", got)
	}
	for _, to := range []string{emailPeer2892, outsideEmail} {
		if n := mailed3597(t, to, later); n != 0 {
			t.Errorf("%s was sent %d emails", to, n)
		}
	}
	if n := mailed3597(t, outsideEmail, planted); n != 0 {
		t.Errorf("a person of an external persona was sent %d emails", n)
	}
	if status, out := w.lead.rest(http.MethodGet, w.topics3597("/"+topic), http.NoBody); status != http.StatusOK {
		t.Errorf("one of them deleted it: %d %v", status, out)
	}
}

func adminEmail3597(t *testing.T, admin *client) string {
	t.Helper()
	email := asString(admin.got("/api/v1/portal/me")["email"])
	if email == "" {
		t.Fatal("the administrator has no address")
	}
	return email
}

// TestIssue3597_TwoThousandTopicsInUnderASecond is criterion 4: with four
// messages each, listed, filtered and searched as the page asks for them. They
// are written to the database, since 10,000 calls would only time the calls.
func TestIssue3597_TwoThousandTopicsInUnderASecond(t *testing.T) {
	w := newWork3259(t, "Much discussed")
	db, prefix := devDB(t), "acc3597-"+unique1568()+"-"
	for _, q := range []string{
		`INSERT INTO portal_threads (id, kind, target_type, project_id, title, tags, author_id, author_email, status, created_at, updated_at)
		 SELECT $1 || n, 'comment', 'project', $2, 'Topic ' || n, ARRAY['tag' || n % 20], $3, $3, CASE WHEN n % 4 = 0 THEN 'resolved' ELSE 'open' END, NOW() - n * INTERVAL '1 minute', NOW()
		   FROM generate_series(1, 2000) n`,
		`INSERT INTO portal_thread_events (id, thread_id, event_type, body, author_id, author_email, created_at)
		 SELECT $1 || n || '-' || m, t.id, 'comment', repeat('What was said about the delivery of the shelves. ', 10) || CASE WHEN n = 1777 AND m = 4 THEN 'zanzibar' ELSE '' END, $3, $3, t.created_at + m * INTERVAL '1 second'
		   FROM generate_series(1, 2000) n JOIN portal_threads t ON t.id = $1 || n AND t.project_id = $2, generate_series(1, 4) m`,
	} {
		if _, err := db.ExecContext(t.Context(), q, prefix, w.id, devOwnerEmail); err != nil {
			t.Fatalf("writing the topics: %v", err)
		}
	}
	for path, want := range map[string]float64{
		"/list": 2000, "/list?f.show=open&page=20": 1500, "/list?q=zanzibar": 1, "/list?q=shelves&f.tag=" + url.QueryEscape("tag3"): 100,
	} {
		var got map[string]any
		readWithin(t, path, time.Second, func() { got = w.lead.got(w.topics3597(path)) })
		if got["total"] != want {
			t.Errorf("%s lists %v, want %v", path, got["total"], want)
		}
	}
	found := asList(w.lead.call("manage_feedback", map[string]any{"action": "list", "project_id": w.id, "query": "zanzibar"})["topics"])
	if len(found) != 1 || found[0]["id"] != prefix+"1777" {
		t.Errorf("an assistant finds %v", found)
	}
}
