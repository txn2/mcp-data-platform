//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3596: the discussion of a work item and of an epic. A person
// reads and writes it on the item's page, whose component calls the portal
// routes these criteria call; an agent through manage_feedback.
//
// Newest first and oldest first, the fold of long threads and of changes, the
// drafts, the preview and what the sanitizer lets through in the page are the
// component's own, and its tests hold them (ui/src/components/discussion).
//
// Wire forms: a comment and a reply are JSON objects whose body and format are
// strings; format is sent as markdown, as plain and left out. A reaction is a
// JSON object with the string reaction and the boolean on; following one with
// the boolean following. manage_feedback takes action, knowledge_page_id,
// thread_id and body as strings. The routes that read take their page in the
// query.

const threads3596 = "/api/v1/portal/threads"

// say3596 opens a comment on a page and gives its thread.
func say3596(t *testing.T, c *client, page, said string, more map[string]any) string {
	t.Helper()
	send := map[string]any{"target_type": "knowledge_page", "knowledge_page_id": page, "kind": "comment", "body": said, "format": "markdown"}
	for k, v := range more {
		send[k] = v
	}
	status, out := c.rest(http.MethodPost, threads3596, jsonBody(t, send))
	if !succeeded(status) {
		t.Fatalf("writing %q: %d %v", said, status, out)
	}
	return asString(out["id"])
}

// events3596 is everything said in a thread.
func events3596(t *testing.T, c *client, thread string) []map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, threads3596+"/"+thread+"/events", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading a thread: %d %v", status, out)
	}
	return rows(t, out, "data")
}

func ofPage3596(what, page string) string {
	return threads3596 + "/of-page" + what + "?per_page=200&knowledge_page_id=" + url.QueryEscape(page)
}

// things3596 is a work item and an epic of the project, by what they are.
func (w *work3259) things3596(t *testing.T, title string) map[string]map[string]any {
	t.Helper()
	epic := w.do(t, "epic_create", map[string]any{"title": title + " epic"})
	return map[string]map[string]any{"a work item": w.item(t, map[string]any{"title": title}), "an epic": epic}
}

// TestIssue3596_EachActionWorksForEachRole: a Lead, a Member and a Viewer each
// write, reply, react, resolve, open again, follow, stop following, edit and
// delete their own on a work item and on an epic; another person's comment is
// deleted by a Lead and by nobody else on the team.
func TestIssue3596_EachActionWorksForEachRole(t *testing.T) {
	w := newWork3259(t, "Discussion")
	for what, thing := range w.things3596(t, nonce("Order the tills ")) {
		page := asString(thing["id"])
		theirs := say3596(t, w.lead, page, "The first", nil)
		for _, role := range []struct {
			name string
			c    *client
			may  int
		}{{"lead", w.lead, http.StatusOK}, {"member", w.peer, http.StatusForbidden}, {"viewer", w.peer, http.StatusForbidden}} {
			t.Run(what+", a "+role.name, func(t *testing.T) {
				if role.name != "lead" {
					w.member(t, emailPeer2892, role.name)
				}
				c := role.c
				ok := func(method, path string, body map[string]any) map[string]any {
					t.Helper()
					status, out := c.rest(method, path, jsonBody(t, body))
					if !succeeded(status) {
						t.Fatalf("%s %s: %d %v", method, path, status, out)
					}
					return out
				}
				thread := say3596(t, c, page, "**Six** tills", nil)
				at := threads3596 + "/" + thread
				first := events3596(t, c, thread)[0]
				if first["format"] != "markdown" || first["body"] != "**Six** tills" {
					t.Errorf("the comment: %v", first)
				}
				message := at + "/events/" + asString(first["id"])
				ok(http.MethodPost, at+"/events", map[string]any{"body": "And a spare", "format": "markdown"})
				ok(http.MethodPatch, message, map[string]any{"body": "**Seven** tills"})
				if said := asJSON(ok(http.MethodGet, message+"/revisions", nil)); !strings.Contains(said, "**Six** tills") {
					t.Errorf("what it said before: %s", said)
				}
				if got := asJSON(ok(http.MethodPut, message+"/reaction", map[string]any{"reaction": "thumbs_up", "on": true})["reactions"]); !strings.Contains(got, "thumbs_up") {
					t.Errorf("a reaction: %s", got)
				}
				if got := asJSON(ok(http.MethodPut, message+"/reaction", map[string]any{"reaction": "thumbs_up", "on": false})["reactions"]); strings.Contains(got, "thumbs_up") {
					t.Errorf("a reaction taken back: %s", got)
				}
				if status, _ := c.rest(http.MethodPut, message+"/reaction", jsonBody(t, map[string]any{"reaction": "anything", "on": true})); status != http.StatusBadRequest {
					t.Errorf("a reaction of no set: %d", status)
				}
				ok(http.MethodPatch, threads3596+"/"+theirs, map[string]any{"status": "resolved"})
				ok(http.MethodPatch, threads3596+"/"+theirs, map[string]any{"status": "open"})
				if got := ok(http.MethodPut, ofPage3596("/following", page), map[string]any{"following": false}); got["following"] != false {
					t.Errorf("stop following: %v", got)
				}
				if got := ok(http.MethodPut, ofPage3596("/following", page), map[string]any{"following": true}); got["following"] != true {
					t.Errorf("follow: %v", got)
				}
				ok(http.MethodDelete, message, nil)
				if gone := events3596(t, c, thread)[0]; strings.Contains(asJSON(gone), "tills") {
					t.Errorf("a deleted comment still says %v", gone)
				}
				other := say3596(t, w.admin, page, "From somebody else", nil)
				status, _ := c.rest(http.MethodDelete, threads3596+"/"+other+"/events/"+asString(events3596(t, c, other)[0]["id"]), http.NoBody)
				if role.may == http.StatusOK != succeeded(status) {
					t.Errorf("deleting another person's comment: %d", status)
				}
			})
		}
	}
}

// hostile3596 is a comment that would run something if it could.
const hostile3596 = "<script>alert(1)</script> <img src=x onerror=alert(2)> [open](javascript:alert(3)) ![chart](https://elsewhere.example.net/p.png)"

// TestIssue3596_NothingInACommentRuns: a script, an event handler and a
// javascript link of a comment are kept as they were typed, and neither the
// notice nor the email holds one that would run or a picture that would load.
func TestIssue3596_NothingInACommentRuns(t *testing.T) {
	w := newWork3259(t, "Hostile")
	w.member(t, emailPeer2892, "member")
	title := nonce("Hostile item ")
	page := asString(w.item(t, map[string]any{"title": title})["id"])
	thread := say3596(t, w.lead, page, mentionOf(emailPeer2892)+" "+hostile3596, nil)
	if got := events3596(t, w.peer, thread)[0]["body"]; !strings.Contains(asString(got), hostile3596) {
		t.Errorf("the comment as it is stored: %v", got)
	}
	var html string
	waitFor(t, "the email that names the peer", func() (bool, string) {
		id, ok := mailpitMessageWith(t, title)
		if !ok {
			return false, "searching mailpit"
		}
		html = strings.ToLower(asString(getJSON(t, mailpitBase()+"/api/v1/message/"+id, "")["HTML"]))
		return true, ""
	})
	// The words themselves are there, as text: what must not be is a tag, an
	// attribute or a link made of them.
	for _, bad := range []string{`<script`, `<[^>]*\sonerror=`, `(href|src)="\s*javascript:`, `src="https://elsewhere`} {
		if found := regexp.MustCompile(bad).FindString(html); found != "" {
			t.Errorf("the email holds %q", found)
		}
	}
	if len(inbox3596(t, w.peer, title)) == 0 {
		t.Error("the person named was not told in the Inbox")
	}
}

// inbox3596 is what a person was told of an item.
func inbox3596(t *testing.T, c *client, title string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, row := range rows(t, c.got("/api/v1/portal/notifications?per_page=200"), "data") {
		if strings.Contains(asString(row["item_title"]), title) {
			out = append(out, row)
		}
	}
	return out
}

// TestIssue3596_APersonTakenOffTheTeamIsToldNothingMore: neither of a new
// comment, named in it or not, nor in their Inbox of the ones before.
func TestIssue3596_APersonTakenOffTheTeamIsToldNothingMore(t *testing.T) {
	w := newWork3259(t, "Leaving")
	w.member(t, emailPeer2892, "member")
	title := nonce("Leaving item ")
	page := asString(w.item(t, map[string]any{"title": title})["id"])
	say3596(t, w.peer, page, "I am on it", nil)
	thread := say3596(t, w.lead, page, "Thank you", nil)
	if got := inbox3596(t, w.peer, title); len(got) != 1 {
		t.Fatalf("a follower was told %v, want the one comment", got)
	}
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	say3596(t, w.lead, page, mentionOf(emailPeer2892)+" are you there?", nil)
	if got := inbox3596(t, w.peer, title); len(got) != 0 {
		t.Errorf("the Inbox of a person who left: %v", got)
	}
	for _, path := range []string{ofPage3596("", page), ofPage3596("/files", page), ofPage3596("/following", page), threads3596 + "/" + thread + "/events"} {
		if status, out := w.peer.rest(http.MethodGet, path, http.NoBody); status != http.StatusNotFound || strings.Contains(asJSON(out), title) {
			t.Errorf("%s: %d %v", path, status, out)
		}
	}
	if following := asJSON(w.lead.got(ofPage3596("/following", page))); strings.Contains(following, emailPeer2892) {
		t.Errorf("who follows still names them: %s", following)
	}
}

// TestIssue3596_FiveHundredCommentsOpenInUnderASecond: read as the page reads
// them, 200 at a time, and still each once and in order while more are written.
func TestIssue3596_FiveHundredCommentsOpenInUnderASecond(t *testing.T) {
	w := newWork3259(t, "Long talk")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	const many = 500
	for i := range many {
		say3596(t, w.lead, page, fmt.Sprintf("comment %03d", i), nil)
	}
	read := func(part int) []map[string]any {
		return rows(t, w.lead.got(fmt.Sprintf("%s&page=%d", ofPage3596("", page), part)), "items")
	}
	began := time.Now()
	var all []map[string]any
	for part := 1; part <= 3; part++ {
		all = append(all, read(part)...)
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("%d comments were read in %v", many, took)
	}
	if len(all) != many {
		t.Fatalf("read %d comments", len(all))
	}
	for i, c := range all {
		if want := fmt.Sprintf("comment %03d", many-1-i); !strings.Contains(asJSON(c["events"]), want) {
			t.Fatalf("place %d holds %v, want %q", i, c["events"], want)
		}
	}
	say3596(t, w.lead, page, "one more", nil)
	after := read(1)
	if !strings.Contains(asJSON(after[0]), "one more") || asString(after[1]["id"]) != asString(all[0]["id"]) {
		t.Errorf("a new comment is first and the rest stay in order: %v", after[:2])
	}
}

// TestIssue3596_ACommentFromBeforeTheUpgradeReadsAsItWas: a comment with no
// format, which is every one from before and any the release before writes
// beside this one, is plain text on an item and an epic; an agent's is Markdown.
func TestIssue3596_ACommentFromBeforeTheUpgradeReadsAsItWas(t *testing.T) {
	w := newWork3259(t, "Before")
	const said = "2 * 3 * 4 and a_b_c <br>\nthe next line"
	for what, thing := range w.things3596(t, "Order the tills") {
		page := asString(thing["id"])
		for format, want := range map[string]string{"": "plain", "plain": "plain", "markdown": "markdown"} {
			more := map[string]any{"format": format}
			got := events3596(t, w.lead, say3596(t, w.lead, page, said, more))[0]
			if got["format"] != want || got["body"] != said {
				t.Errorf("%s, format %q: %v", what, format, got)
			}
		}
		made := w.lead.call("manage_feedback", map[string]any{"action": "create", "knowledge_page_id": page, "body": "**Done**"})
		if got := events3596(t, w.lead, asString(made["id"]))[0]; got["format"] != "markdown" {
			t.Errorf("%s: an agent's comment: %v", what, got)
		}
	}
}
