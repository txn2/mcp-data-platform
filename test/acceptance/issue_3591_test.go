//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3591: a start date on epics and work items. A person sets it
// with the due date on the item, on the board and in the forms for a new item
// or epic, through the routes these criteria call; an agent through
// manage_project. How the two dates are chosen in the portal is
// ui/src/pages/projects/work's test, over the same routes.
//
// Wire forms: manage_project epic_create, epic_update, work_create and
// work_update take start and due as JSON strings, "" to clear one, and
// work_items as a JSON array of objects and as a string of JSON; timeline takes
// kinds as a JSON array. POST /api/v1/portal/projects/{id}/work and /epics and
// PATCH .../work/{ref} take a JSON object with start and due, both or one.

// dates3591 is the start and the due date an item or an epic answers with.
func dates3591(it map[string]any) [2]string {
	return [2]string{asString(it["start"]), asString(it["due"])}
}

// changes3591 is the changes of its dates in an item's history, as "action from > to".
func changes3591(t *testing.T, it map[string]any) []string {
	t.Helper()
	out := []string{}
	for _, c := range rows3187(t, it, "history") {
		if a := asString(c["action"]); strings.HasSuffix(a, "_dates") || strings.HasSuffix(a, "_start") || strings.HasSuffix(a, "_due") {
			out = append(out, a+" "+asString(c["from"])+" > "+asString(c["to"]))
		}
	}
	return out
}

// TestIssue3591_StartAndDueAreSetChangedAndClearedTogether: the start and the
// due date of an item and an epic are set, changed and cleared in one request on
// the routes and through the tool, each of which is one line of the history with
// both before and after, and one entry on the Timeline.
func TestIssue3591_StartAndDueAreSetChangedAndClearedTogether(t *testing.T) {
	w := newWork3259(t, "Dates")
	status, made := w.lead.rest(http.MethodPost, w.path("/work"), jsonBody(t, map[string]any{"title": "Order the tills", "start": "2027-02-01", "due": "2027-02-12"}))
	if status != http.StatusCreated || dates3591(made) != [2]string{"2027-02-01", "2027-02-12"} {
		t.Fatalf("a new item with both dates: %d %v", status, made)
	}
	ref := asString(made["reference"])
	status, moved := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"start": "2027-02-08", "due": "2027-02-19"}))
	if it, _ := moved["work_item"].(map[string]any); status != http.StatusOK || dates3591(it) != [2]string{"2027-02-08", "2027-02-19"} {
		t.Fatalf("both dates changed on the route: %d %v", status, moved)
	}
	w.do(t, "work_update", map[string]any{"ref": ref, "start": "2027-02-09", "due": "2027-02-26"})
	w.do(t, "work_update", map[string]any{"ref": ref, "start": "", "due": ""})
	got := w.get(t, w.lead, ref)
	want := []string{
		"work_dates  > 2027-02-01/2027-02-12", "work_dates 2027-02-01/2027-02-12 > 2027-02-08/2027-02-19",
		"work_dates 2027-02-08/2027-02-19 > 2027-02-09/2027-02-26", "work_dates 2027-02-09/2027-02-26 > ",
	}
	if dates3591(got) != [2]string{} || !slices.Equal(changes3591(t, got), want) {
		t.Errorf("the item has the dates %v and the history %q, want none and %q", dates3591(got), changes3591(t, got), want)
	}
	entries := rows3187(t, w.do(t, "timeline", map[string]any{"kinds": []any{"project"}}), "entries")
	if n := strings.Count(text2892(entries), `"action":"work_dates"`); n != len(want) {
		t.Errorf("the Timeline has %d entries for %d changes of both dates: %v", n, len(want), entries)
	}

	epic := w.do(t, "epic_create", map[string]any{"title": "Opening", "start": "2027-02-01", "due": "2027-03-01"})
	eref := asString(epic["reference"])
	w.do(t, "epic_update", map[string]any{"ref": eref, "start": "2027-02-02", "due": "2027-03-02"})
	status, back := w.lead.rest(http.MethodPatch, w.path("/work/"+eref), jsonBody(t, map[string]any{"start": "", "due": "2027-03-05"}))
	if e, _ := back["epic"].(map[string]any); status != http.StatusOK || dates3591(e) != [2]string{"", "2027-03-05"} {
		t.Errorf("an epic's dates on the route: %d %v", status, back)
	}
	ongoing := w.do(t, "epic_create", map[string]any{"title": "Support", "ongoing": true, "start": "2027-02-01"})
	if dates3591(ongoing) != [2]string{"2027-02-01", ""} {
		t.Errorf("an ongoing epic with a start answered %v", ongoing)
	}
	list := []any{map[string]any{"title": "One", "start": "2027-02-01"}, map[string]any{"title": "Two", "start": "2027-02-01", "due": "2027-02-01"}}
	for form, items := range map[string]any{"an array": list, "a string of JSON": asJSON(list)} {
		for i, r := range rows3187(t, w.do(t, "work_create", map[string]any{"work_items": items}), "results") {
			it, _ := r["work_item"].(map[string]any)
			if r["error"] != nil || asString(it["start"]) != "2027-02-01" {
				t.Errorf("work_items as %s, item %d: %v", form, i, r)
			}
		}
	}
}

// TestIssue3591_AStartAfterTheDueDateIsRefusedNamingBoth: whichever of the two
// is sent, on an item and an epic, by the route and by the tool; and a day that
// is none is refused too. Nothing changes.
func TestIssue3591_AStartAfterTheDueDateIsRefusedNamingBoth(t *testing.T) {
	w := newWork3259(t, "Order of dates")
	item := asString(w.item(t, map[string]any{"title": "Order the tills", "start": "2027-02-01", "due": "2027-02-12"})["reference"])
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Opening", "start": "2027-02-01", "due": "2027-02-12"})["reference"])
	for ref, command := range map[string]string{item: "work_update", epic: "epic_update"} {
		for _, tc := range []struct {
			send       map[string]any
			start, due string
		}{
			{map[string]any{"start": "2027-02-13"}, "2027-02-13", "2027-02-12"},
			{map[string]any{"due": "2027-01-31"}, "2027-02-01", "2027-01-31"},
			{map[string]any{"start": "2027-05-02", "due": "2027-05-01"}, "2027-05-02", "2027-05-01"},
		} {
			says := "The start date, " + tc.start + ", is after the due date, " + tc.due + "."
			status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, tc.send))
			if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), says) {
				t.Errorf("%s with %v on the route: %d %v, want %q", ref, tc.send, status, out, says)
			}
			if text := w.refusal(t, w.lead, command, map[string]any{"ref": ref, "start": tc.start, "due": tc.due}); !strings.Contains(text, says) {
				t.Errorf("%s with %v through the tool: %s, want %q", ref, tc.send, text, says)
			}
		}
		if text := w.refusal(t, w.lead, command, map[string]any{"ref": ref, "start": "next week"}); !strings.Contains(text, "start date is written as YYYY-MM-DD") {
			t.Errorf("a start that is no day: %s", text)
		}
		if got := dates3591(w.get(t, w.lead, ref)); got != [2]string{"2027-02-01", "2027-02-12"} {
			t.Errorf("a refused change left %s at %v", ref, got)
		}
	}
}

// TestIssue3591_AViewerReadsBothAndChangesNeither: a Viewer reads the start and
// the due date on the route and through the tool, and is refused a change of
// either.
func TestIssue3591_AViewerReadsBothAndChangesNeither(t *testing.T) {
	w := newWork3259(t, "Viewed dates")
	w.member(t, emailPeer2892, "viewer")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills", "start": "2027-02-01", "due": "2027-02-12"})["reference"])
	want := [2]string{"2027-02-01", "2027-02-12"}
	status, view := w.peer.rest(http.MethodGet, w.path("/work/"+ref), http.NoBody)
	if it, _ := view["work_item"].(map[string]any); status != http.StatusOK || dates3591(it) != want {
		t.Errorf("a Viewer reads on the route: %d %v", status, view)
	}
	if got := dates3591(w.get(t, w.peer, ref)); got != want {
		t.Errorf("a Viewer's agent reads %v", got)
	}
	for _, send := range []map[string]any{{"start": "2027-02-02"}, {"due": "2027-02-13"}, {"start": "", "due": ""}} {
		if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, send)); status != http.StatusForbidden {
			t.Errorf("a Viewer sent %v: %d %v", send, status, out)
		}
		send["ref"] = ref
		w.refusal(t, w.peer, "work_update", send)
	}
	if got := dates3591(w.get(t, w.lead, ref)); got != want {
		t.Errorf("a Viewer's refused change left %v", got)
	}
}

// TestIssue3591_AChangeFromAnOlderVersionIsRefused: as for the due date, saying
// who changed it since and how.
func TestIssue3591_AChangeFromAnOlderVersionIsRefused(t *testing.T) {
	w := newWork3259(t, "Two at once")
	w.member(t, emailPeer2892, "member")
	it := w.item(t, map[string]any{"title": "Order the tills", "due": "2027-02-12"})
	ref, opened := asString(it["reference"]), it["version"]
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"start": "2027-02-03", "base_version": opened})); status != http.StatusOK {
		t.Fatalf("the first change: %d %v", status, out)
	}
	status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"start": "2027-02-04", "base_version": opened}))
	says := asString(out["detail"])
	if status != http.StatusConflict || !strings.Contains(says, emailPeer2892) || !strings.Contains(says, "start date to 2027-02-03") {
		t.Errorf("a start from an older version: %d %v", status, out)
	}
	if text := w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "start": "2027-02-04", "base_version": opened}); !strings.Contains(text, emailPeer2892) {
		t.Errorf("through the tool: %s", text)
	}
	if got := dates3591(w.get(t, w.lead, ref)); got != [2]string{"2027-02-03", "2027-02-12"} {
		t.Errorf("the refused change left %v", got)
	}
}

// TestIssue3591_WhatHasNoStartStandsAsBefore: an item and an epic without a
// start, as every one of the last release is, open, list and count with no start
// said; and what is late is the due date alone, whatever the start.
func TestIssue3591_WhatHasNoStartStandsAsBefore(t *testing.T) {
	w := newWork3259(t, "Before starts")
	late := asString(w.item(t, map[string]any{"title": "Overdue", "due": day3261(-2)})["reference"])
	begun := asString(w.item(t, map[string]any{"title": "Begun long ago", "start": day3261(-90)})["reference"])
	if it := w.get(t, w.lead, late); it["start"] != nil || it["late"] != true {
		t.Errorf("an item without a start reads %v", it)
	}
	if it := w.get(t, w.lead, begun); it["late"] == true || it["due"] != nil {
		t.Errorf("a start that passed makes an item late, or gives it a due date: %v", it)
	}
	_, board := w.lead.rest(http.MethodGet, w.path("/work"), http.NoBody)
	n, _, open := stood3261(rows3187(t, board, "items"))
	totals, _ := w.do(t, "standing", nil)["totals"].(map[string]any)
	if n != 1 || open != 2 || number(t, totals, "late") != 1 || number(t, totals, "open") != 2 {
		t.Errorf("the board counts %d late of %d open, the standing %v", n, open, totals)
	}
	for _, e := range rows3187(t, board, "epics") {
		if e["start"] != nil {
			t.Errorf("the project's first epic has a start nobody set: %v", e)
		}
	}
}
