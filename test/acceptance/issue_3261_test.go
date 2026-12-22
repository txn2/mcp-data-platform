//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3261: My work across projects, how a project stands, and
// work as a search source. A person reads My work and its count in the
// navigation, and a project's standing on its Work tab, through the routes
// these criteria call; an agent through manage_project and search. My work at
// 390 px is ui/src/pages/work's test, over the same routes.
//
// Wire forms: manage_project my_work, work_list and standing take project,
// assignee and epic as JSON strings and late as a JSON boolean; work_items is
// sent as a JSON array of objects. search takes intent as a JSON string and
// sources as a JSON array of strings, with and without "work". GET
// /api/v1/portal/my-work and /my-work/count take no parameters; PATCH
// /api/v1/portal/projects/{id}/work/{ref} takes a JSON object; GET .../work
// takes q in the query; a thread and its reply are JSON objects.

// stood3261 is the open items of a list by state, and how many are late.
func stood3261(items []map[string]any) (late, blocked, doing, open int) {
	for _, it := range items {
		if it["state"] == "closed" {
			continue
		}
		open++
		if it["late"] == true {
			late++
		}
		switch it["state"] {
		case "blocked":
			blocked++
		case "doing":
			doing++
		}
	}
	return late, blocked, doing, open
}

// grouped3261 is the key of the My work group holding each reference.
func grouped3261(t *testing.T, mine map[string]any) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, g := range rows3187(t, mine, "groups") {
		for _, it := range rows3187(t, g, "items") {
			out[asString(it["project"])+"/"+asString(it["reference"])] = asString(g["key"])
		}
	}
	return out
}

func day3261(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") }

// TestIssue3261_MyWorkListsEveryProjectsWorkInItsGroup: with work assigned in
// three projects, My work lists all of it in the right group, and changing a
// state there moves the card on that project's board.
func TestIssue3261_MyWorkListsEveryProjectsWorkInItsGroup(t *testing.T) {
	want := map[string]string{}
	var first *work3259
	var doing string
	for i, name := range []string{"North", "South", "East"} {
		w := newWork3259(t, name)
		w.member(t, emailPeer2892, "member")
		if i == 0 {
			first = w
		}
		for group, args := range map[string]map[string]any{
			"late":          {"due": day3261(-3)},
			"due_this_week": {"due": day3261(3)},
			"doing":         {"state": "doing"},
			"blocked":       {"state": "blocked", "blocked_reason": "Waiting on the client"},
			"rest":          {"state": "todo", "due": day3261(60)},
		} {
			args["title"], args["assignee"] = name+" "+group, emailPeer2892
			ref := asString(w.item(t, args)["reference"])
			want[w.id+"/"+ref] = group
			if i == 0 && group == "rest" {
				doing = ref
			}
		}
	}
	status, mine := first.peer.rest(http.MethodGet, "/api/v1/portal/my-work", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("My work: %d %v", status, mine)
	}
	got := grouped3261(t, mine)
	for ref, group := range want {
		if got[ref] != group {
			t.Errorf("My work puts %s under %q, want %q", ref, got[ref], group)
		}
	}
	_, count := first.peer.rest(http.MethodGet, "/api/v1/portal/my-work/count", http.NoBody)
	if count["open"] != mine["count"] || count["due"] != mine["due"] || number(t, count, "due") < 3 {
		t.Errorf("the menu's count %v disagrees with My work %v", count, mine)
	}
	if status, out := first.peer.rest(http.MethodPatch, first.path("/work/"+doing), jsonBody(t, map[string]any{"state": "doing"})); status != http.StatusOK {
		t.Fatalf("changing the state on My work: %d %v", status, out)
	}
	_, board := first.lead.rest(http.MethodGet, first.path("/work?state=doing"), http.NoBody)
	if !strings.Contains(text2892(rows3187(t, board, "items")), `"reference":"`+doing+`"`) {
		t.Errorf("the board does not show %s in Doing: %v", doing, board)
	}
}

// TestIssue3261_AnAgentGetsTheCallersLateWorkInOneCall: an agent asked for the
// caller's late work gets it in one manage_project call, with the reference and
// project of each.
func TestIssue3261_AnAgentGetsTheCallersLateWorkInOneCall(t *testing.T) {
	w := newWork3259(t, "Late")
	w.member(t, emailPeer2892, "member")
	late := asString(w.item(t, map[string]any{"title": "Overdue", "assignee": emailPeer2892, "due": day3261(-1)})["reference"])
	w.item(t, map[string]any{"title": "Not yet", "assignee": emailPeer2892, "due": day3261(5)})
	list := rows3187(t, w.peer.call("manage_project", map[string]any{"command": "work_list", "assignee": "me", "late": true}), "work_items")
	found := false
	for _, it := range list {
		if it["late"] != true || asString(it["reference"]) == "" || asString(it["project_name"]) == "" {
			t.Errorf("a late-work row: %v", it)
		}
		found = found || (it["reference"] == late && it["project"] == w.id)
	}
	if !found {
		t.Errorf("the caller's late work leaves out %s: %v", late, list)
	}
}

// TestIssue3261_OneCallSaysHowAProjectStands: one call answers how a project
// stands, and its counts equal the board's, on the tool and the Work tab.
func TestIssue3261_OneCallSaysHowAProjectStands(t *testing.T) {
	w := newWork3259(t, "Standing")
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Launch", "due": day3261(10)})["reference"])
	w.do(t, "work_create", map[string]any{"work_items": []any{
		map[string]any{"title": "A", "state": "doing", "epic": epic},
		map[string]any{"title": "B", "state": "blocked", "blocked_reason": "Legal", "epic": epic},
		map[string]any{"title": "C", "due": day3261(-2)},
		map[string]any{"title": "D", "due": day3261(30), "epic": epic},
		map[string]any{"title": "E", "state": "closed", "outcome": "done"},
	}})
	_, board := w.lead.rest(http.MethodGet, w.path("/work"), http.NoBody)
	late, blocked, doing, open := stood3261(rows3187(t, board, "items"))
	tool := w.do(t, "standing", nil)
	_, portal := w.lead.rest(http.MethodGet, w.path("/standing"), http.NoBody)
	for where, st := range map[string]map[string]any{"standing": tool, "GET standing": portal} {
		totals, _ := st["totals"].(map[string]any)
		for name, n := range map[string]int{"late": late, "blocked": blocked, "doing": doing, "open": open} {
			if int(number(t, totals, name)) != n {
				t.Errorf("%s says %s %v, the board %d", where, name, totals[name], n)
			}
		}
		if len(rows3187(t, st, "late")) != late || len(rows3187(t, st, "blocked")) != blocked || len(rows3187(t, st, "closed_lately")) != 1 {
			t.Errorf("%s lists: %v", where, st)
		}
		if !strings.Contains(text2892(st["at_risk"]), `"title":"D"`) {
			t.Errorf("%s does not hold D, due after its epic, at risk: %v", where, st["at_risk"])
		}
	}
}

// TestIssue3261_SearchFindsWorkOnlyWhenNamed: search with the source named
// finds a work item by a phrase in its discussion and by its reference, with
// its state, assignee and project; search for the phrase without the source
// returns no work item among the knowledge pages.
func TestIssue3261_SearchFindsWorkOnlyWhenNamed(t *testing.T) {
	w := newWork3259(t, "Search")
	phrase := "acc3261heron" + unique1579()
	it := w.item(t, map[string]any{"title": "Repaint the gate", "state": "doing", "assignee": devOwnerEmail})
	ref, id := asString(it["reference"]), asString(it["id"])
	if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": "The " + phrase + " colour was chosen.",
	})); status != http.StatusCreated {
		t.Fatalf("a reply on the item: %d %v", status, out)
	}
	hits := func(sources []any, intent string) (string, []map[string]any) {
		args := map[string]any{"intent": intent, "limit": 50, "purpose": "Checking where work items are answered in search."}
		if sources != nil {
			args["sources"] = sources
		}
		out := w.lead.call("search", args)
		work := []map[string]any{}
		for _, g := range rows3187(t, out, "groups") {
			if g["source"] == "work" {
				work = append(work, rows3187(t, g, "hits")...)
			}
		}
		return text2892(out), work
	}
	for what, intent := range map[string]string{"a phrase of its discussion": phrase, "its reference": ref} {
		_, work := hits([]any{"work"}, intent)
		if len(work) == 0 || work[0]["ref"] != id {
			t.Fatalf("search by %s found %v", what, work)
		}
		text := asString(work[0]["text"])
		for _, part := range []string{ref, "doing", devOwnerEmail, "Search"} {
			if !strings.Contains(text, part) {
				t.Errorf("the hit by %s does not show %q: %q", what, part, text)
			}
		}
	}
	for _, sources := range [][]any{nil, {"knowledge_pages"}} {
		if text, work := hits(sources, phrase); len(work) != 0 || strings.Contains(text, id) {
			t.Errorf("search with sources %v answers the work item: %s", sources, text)
		}
	}
}

// TestIssue3261_ADeletedReplyIsNotFoundBySearchingWork: a reply deleted from a
// work item's discussion no longer makes the item a hit, on search's work
// source or the board's text filter, so searching cannot tell what a deleted
// message said; the reply still standing does.
func TestIssue3261_ADeletedReplyIsNotFoundBySearchingWork(t *testing.T) {
	w := newWork3259(t, "Deleted")
	kept, gone := "acc3261kept"+unique1579(), "acc3261gone"+unique1579()
	id := asString(w.item(t, map[string]any{"title": "Order the signs"})["id"])
	status, thread := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": "The " + kept + " supplier.",
	}))
	if status != http.StatusCreated {
		t.Fatalf("a thread on the item: %d %v", status, thread)
	}
	threadID := asString(thread["id"])
	status, ev := w.lead.rest(http.MethodPost, "/api/v1/portal/threads/"+threadID+"/events", jsonBody(t, map[string]any{"body": "Not the " + gone + " one."}))
	if status != http.StatusCreated {
		t.Fatalf("a reply: %d %v", status, ev)
	}
	if status, out := w.lead.rest(http.MethodDelete, "/api/v1/portal/threads/"+threadID+"/events/"+asString(ev["id"]), http.NoBody); status >= 300 {
		t.Fatalf("deleting the reply: %d %v", status, out)
	}
	found := func(phrase string) (search, board bool) {
		out := w.lead.call("search", map[string]any{"intent": phrase, "sources": []any{"work"}, "limit": 50, "purpose": "Checking a deleted reply is not searched."})
		_, list := w.lead.rest(http.MethodGet, w.path("/work?q="+phrase), http.NoBody)
		return strings.Contains(text2892(out), id), strings.Contains(text2892(list), id)
	}
	if search, board := found(kept); !search || !board {
		t.Errorf("the standing reply finds the item: search %v, board %v", search, board)
	}
	if search, board := found(gone); search || board {
		t.Errorf("the deleted reply still finds the item: search %v, board %v", search, board)
	}
}

// TestIssue3261_LeavingTheTeamEndsWhatTheySee: a person taken off a project no
// longer sees its items in My work, in the count or in search, on the next
// request; the item stays on the board marked, and is listed for the
// project's leads.
func TestIssue3261_LeavingTheTeamEndsWhatTheySee(t *testing.T) {
	w := newWork3259(t, "Leaving")
	w.member(t, emailPeer2892, "member")
	title := "acc3261kestrel" + unique1579()
	it := w.item(t, map[string]any{"title": title, "assignee": emailPeer2892, "due": day3261(-1)})
	ref := asString(it["reference"])
	sees := func() []string {
		out := []string{}
		for _, route := range []string{"/api/v1/portal/my-work", "/api/v1/portal/my-work/count"} {
			_, body := w.peer.rest(http.MethodGet, route, http.NoBody)
			out = append(out, text2892(body))
		}
		_, text, _ := w.peer.callRaw("search", map[string]any{"intent": title, "sources": []any{"work"}, "purpose": "Checking what a person off the team still finds."})
		return append(out, text)
	}
	_, before := w.peer.rest(http.MethodGet, "/api/v1/portal/my-work/count", http.NoBody)
	if s := sees(); !strings.Contains(s[0], title) || !strings.Contains(s[2], title) {
		t.Fatalf("before leaving, My work and search do not hold the item: %v", s)
	}
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	s := sees()
	if strings.Contains(s[0], title) || strings.Contains(s[2], title) {
		t.Errorf("after leaving, the item is still shown: %v", s)
	}
	_, after := w.peer.rest(http.MethodGet, "/api/v1/portal/my-work/count", http.NoBody)
	if number(t, after, "open") != number(t, before, "open")-1 {
		t.Errorf("the count after leaving %v, before %v", after, before)
	}
	_, board := w.lead.rest(http.MethodGet, w.path("/work"), http.NoBody)
	marked := false
	for _, row := range rows3187(t, board, "items") {
		marked = marked || (row["reference"] == ref && row["assignee"] == emailPeer2892 && row["assignee_off_team"] == true)
	}
	if !marked {
		t.Errorf("the board does not keep %s marked: %v", ref, board)
	}
	if st := w.do(t, "standing", nil); !strings.Contains(text2892(st["off_team"]), ref) {
		t.Errorf("the Lead's standing does not list %s: %v", ref, st["off_team"])
	}
}

// TestIssue3261_MyWorkAnswersInUnderASecondAtScale: with 50 projects and 5,000
// work items, My work answers in under one second on the development stack.
func TestIssue3261_MyWorkAnswersInUnderASecondAtScale(t *testing.T) {
	// Creating 5,000 items takes about two minutes on a CI runner, longer than
	// a session's default deadline; only the reads below are timed.
	lead := connectAtFor(t, baseURL(), keyOwner2892, 10*time.Minute)
	for p := range 50 {
		id := project2892(t, lead, fmt.Sprintf("Scale %d", p), "")
		lead.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})
		for batch := range 2 {
			items := make([]any, 0, 50)
			for n := range 50 {
				it := map[string]any{"title": fmt.Sprintf("Item %d-%d-%d", p, batch, n), "due": day3261(n - 25)}
				if n%10 == 0 {
					it["assignee"] = emailPeer2892
				}
				items = append(items, it)
			}
			lead.call("manage_project", map[string]any{"command": "work_create", "project": id, "work_items": items})
		}
	}
	peer := connectAs(t, keyPeer2892)
	took := []time.Duration{}
	for range 5 {
		start := time.Now()
		status, out := peer.rest(http.MethodGet, "/api/v1/portal/my-work", http.NoBody)
		took = append(took, time.Since(start))
		if status != http.StatusOK || number(t, out, "count") < 500 {
			t.Fatalf("My work at scale: %d count %v", status, out["count"])
		}
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
	if median := took[len(took)/2]; median >= time.Second {
		t.Errorf("My work took %v (median of %v), want under 1s", median, took)
	}
}
