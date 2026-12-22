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

// Acceptance for epic #3240's portal list fix: feedback on a project's
// knowledge page is listed, offered and sent to the people who read that page,
// and counted for nobody else. Read as the project's Lead, a Member, a Viewer,
// an administrator, a person on no team, a person who left the team, and a
// person of an external persona.
//
// Wire forms: POST /api/v1/portal/threads and POST
// /api/v1/portal/threads/{id}/events take JSON objects whose body is a string
// naming people as @local(domain); GET /api/v1/portal/feedback/activity, GET
// /api/v1/portal/worklist/mentions and GET /api/v1/portal/mention-candidates
// take their parameters in the query. manage_project is sent its literal
// tools/call strings; no tool parameter changed.

// world3240 is a project with one knowledge page and the people around it.
type world3240 struct {
	admin                             *client
	project, page, thread             string
	first, later                      string
	lead, member, viewer              person2906
	left, outside, external, adminWeb externalSession
}

func (w *world3240) team(t *testing.T, email, role string) {
	t.Helper()
	w.lead.mcp.call("manage_project", map[string]any{"command": "set_member", "project": w.project, "email": email, "role": role})
}

func newWorld3240(t *testing.T) *world3240 {
	t.Helper()
	admin := connect(t)
	staff := newPersona2290(t, admin, "3240", nil)
	client := newPersona2290(t, admin, "3240ext", map[string]any{"external": true})
	w := &world3240{
		admin: admin, lead: newPerson2906(t, admin, staff, "3240lead"),
		member: newPerson2906(t, admin, staff, "3240member"), viewer: newPerson2906(t, admin, staff, "3240viewer"),
		left: newPerson2290(t, admin, staff, "3240left"), outside: newPerson2290(t, admin, staff, "3240out"),
		external: newPerson2290(t, admin, client, "3240ext"), adminWeb: admin3100(t, admin, "3240"),
	}
	w.project = project2892(t, w.lead.mcp, "Launch", "")
	w.team(t, w.member.email, "member")
	w.team(t, w.viewer.email, "viewer")
	w.team(t, w.left.email, "member")
	added := w.lead.mcp.call("manage_project", map[string]any{
		"command": "add_page", "project": w.project, "title": "Decisions " + unique1579(), "body": "We launch on a Tuesday.",
	})
	if w.page, _ = added["page_id"].(string); w.page == "" {
		t.Fatalf("add_page answered no id: %v", added)
	}
	stamp := time.Now().UnixNano()
	w.first, w.later = fmt.Sprintf("acc3240first%d", stamp), fmt.Sprintf("acc3240later%d", stamp)
	return w
}

// open opens a thread on the page as the Lead, naming everyone.
func (w *world3240) open(t *testing.T) {
	t.Helper()
	status, thread := w.lead.do(t, http.MethodPost, "/api/v1/portal/threads", map[string]any{
		"kind": "question", "target_type": "knowledge_page", "knowledge_page_id": w.page, "body": w.first + w.everyone(),
	})
	if w.thread, _ = thread["id"].(string); status != http.StatusCreated || w.thread == "" {
		t.Fatalf("opening a thread on the project's page: %d %v", status, thread)
	}
}

func (w *world3240) everyone() string {
	out := ""
	for _, e := range []string{w.member.email, w.viewer.email, w.left.email, w.outside.email, w.external.email} {
		out += " " + mentionOf(e)
	}
	return out
}

// lists are the pages a person's threads are listed on.
var lists3240 = []string{"/api/v1/portal/feedback/activity?limit=200", "/api/v1/portal/worklist/mentions?limit=200"}

// row3240 reports whether a list holds the thread, and its total.
func (w *world3240) row(t *testing.T, s externalSession, path string) (held bool, total int) {
	t.Helper()
	status, out := s.do(t, http.MethodGet, path, nil)
	if status != http.StatusOK {
		t.Fatalf("%s reading %s: %d %v", s.email, path, status, out)
	}
	n, _ := out["total"].(float64)
	for _, r := range asList(out["data"]) {
		held = held || r["id"] == w.thread
	}
	return held || strings.Contains(text2892(out), w.first) || strings.Contains(text2892(out), w.later), int(n)
}

// told is how many of a person's notifications, in the portal and in what is
// queued for their mailbox, carry the text.
func (w *world3240) told(t *testing.T, email, text string) int {
	t.Helper()
	var n int
	if err := devDB(t).QueryRow(`SELECT COUNT(*) FROM notifications o
		WHERE LOWER(o.recipient) = LOWER($1) AND to_jsonb(o)::text LIKE '%' || $2 || '%'`, email, text).Scan(&n); err != nil {
		t.Fatalf("reading what %s was sent: %v", email, err)
	}
	return n
}

// awaitTold waits for a person's notification carrying the text.
func (w *world3240) awaitTold(t *testing.T, email, text string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for w.told(t, email, text) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%s was never told of the message", email)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestIssue3240_APagesFeedbackIsListedForItsReaders: Recent holds the thread
// for the Lead, a Member, a Viewer and an administrator, and for a person off
// the team neither lists it nor counts it.
func TestIssue3240_APagesFeedbackIsListedForItsReaders(t *testing.T) {
	w := newWorld3240(t)
	_, before := w.row(t, w.outside, lists3240[0])
	w.open(t)
	for who, s := range map[string]externalSession{
		"the Lead": w.lead.externalSession, "a Member": w.member.externalSession,
		"a Viewer": w.viewer.externalSession, "an administrator": w.adminWeb,
	} {
		if held, _ := w.row(t, s, lists3240[0]); !held {
			t.Errorf("Recent does not list the page's thread for %s", who)
		}
	}
	if status, out := w.lead.do(t, http.MethodPatch, "/api/v1/portal/threads/"+w.thread, map[string]any{"visibility": "shared"}); status != http.StatusOK {
		t.Fatalf("sharing the thread: %d %v", status, out)
	}
	for who, s := range map[string]externalSession{"a person on no team": w.outside, "an external person": w.external} {
		held, total := w.row(t, s, lists3240[0])
		if held {
			t.Errorf("Recent lists the page's thread for %s", who)
		}
		if s.email == w.outside.email && total > before {
			t.Errorf("Recent counts the page's thread for %s: %d, then %d", who, before, total)
		}
	}
}

// TestIssue3240_AMentionReachesThePagesReaders: a message naming everyone is
// recorded as naming the team, told to the team, and to nobody else.
func TestIssue3240_AMentionReachesThePagesReaders(t *testing.T) {
	w := newWorld3240(t)
	w.open(t)
	_, detail := w.lead.do(t, http.MethodGet, "/api/v1/portal/threads/"+w.thread+"/events", nil)
	events := asList(detail["data"])
	if len(events) == 0 {
		t.Fatalf("the thread has no message: %v", detail)
	}
	named := eventMentions(events[0])
	for _, e := range []string{w.member.email, w.viewer.email, w.left.email} {
		if !strings.Contains(named, e) {
			t.Errorf("the message does not name %s, who reads the page: %s", e, named)
		}
		w.awaitTold(t, e, w.first)
	}
	for _, e := range []string{w.outside.email, w.external.email} {
		if strings.Contains(named, e) {
			t.Errorf("the message names %s, who does not read the page", e)
		}
		if n := w.told(t, e, w.first); n != 0 {
			t.Errorf("%s was sent %d notifications of a page they do not read", e, n)
		}
	}
}

// TestIssue3240_LeavingTheTeamEndsItsFeedback: a person who left the team no
// longer has the thread in Mentions or Recent, nor in either total, and hears
// of no later message; the Member and the Viewer still do.
func TestIssue3240_LeavingTheTeamEndsItsFeedback(t *testing.T) {
	w := newWorld3240(t)
	w.open(t)
	if held, total := w.row(t, w.left, lists3240[1]); !held || total != 1 {
		t.Fatalf("a Member's Mentions before they leave: held=%v total=%d", held, total)
	}
	w.lead.mcp.call("manage_project", map[string]any{"command": "remove_member", "project": w.project, "email": w.left.email})
	deadline := time.Now().Add(10 * time.Second)
	for {
		held, total := w.row(t, w.left, lists3240[1])
		if !held && total == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Mentions still holds the thread after they left: held=%v total=%d", held, total)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if held, _ := w.row(t, w.left, lists3240[0]); held {
		t.Errorf("Recent still lists the thread after they left")
	}
	if status, out := w.lead.do(t, http.MethodPost, "/api/v1/portal/threads/"+w.thread+"/events",
		map[string]any{"body": w.later + w.everyone()}); status != http.StatusCreated {
		t.Fatalf("a later message: %d %v", status, out)
	}
	for _, p := range []person2906{w.member, w.viewer} {
		w.awaitTold(t, p.email, w.later)
		if held, _ := w.row(t, p.externalSession, lists3240[1]); !held {
			t.Errorf("Mentions does not hold the thread for %s, who is on the team", p.email)
		}
	}
	for _, e := range []string{w.left.email, w.outside.email, w.external.email} {
		if n := w.told(t, e, w.later); n != 0 {
			t.Errorf("%s was sent %d notifications of the later message", e, n)
		}
	}
}

// TestIssue3240_ThePickerOffersThePagesReaders: the mention picker on the page
// offers its team, and refuses a person who does not read the page.
func TestIssue3240_ThePickerOffersThePagesReaders(t *testing.T) {
	w := newWorld3240(t)
	path := "/api/v1/portal/mention-candidates?target_type=knowledge_page&target_id=" + url.QueryEscape(w.page) + "&limit=100&q="
	offered := func(q string) string {
		status, out := w.lead.do(t, http.MethodGet, path+url.QueryEscape(q), nil)
		if status != http.StatusOK {
			t.Fatalf("the Lead's picker: %d %v", status, out)
		}
		return text2892(out)
	}
	for _, e := range []string{w.member.email, w.viewer.email, w.left.email} {
		if !strings.Contains(offered(e), e) {
			t.Errorf("the picker does not offer %s", e)
		}
	}
	for _, e := range []string{w.outside.email, w.external.email} {
		if strings.Contains(offered(e), e) {
			t.Errorf("the picker offers %s, who does not read the page", e)
		}
	}
	for _, s := range []externalSession{w.outside, w.external} {
		if status, out := s.do(t, http.MethodGet, path, nil); status != http.StatusForbidden {
			t.Errorf("%s opened the page's picker: %d %v", s.email, status, out)
		}
	}
}
