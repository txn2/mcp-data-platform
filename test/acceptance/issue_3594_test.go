//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3594: a project's Timeline has what is planned, on both sides
// of today. The page draws GET .../timeline/planned over the activity it had and
// lists what is next above it; how the rows look, what a screen reader hears of
// each and that the link to the work without dates lists exactly that work is
// ui/src/pages/projects/timeline/planned.test.tsx. An agent asks manage_project
// timeline for a time that ends ahead.
//
// Wire forms: GET .../timeline/planned takes from and to as days and as times,
// kind, what and who repeated, q as text, wrong and include_sub_projects as true
// and tz as a name, all in the query; manage_project timeline takes from and to
// as JSON strings, a day or a time, kinds as a JSON array, as that array in a
// string and as one word, limit as a JSON integer and cursor as a string;
// work_create takes work_items as a JSON array and as that array in a string.

// ahead3594 is a day n days from today.
func ahead3594(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }

// planned3594 is what a client is told is planned from a day to another, both
// counted from today.
func planned3594(w *work3259, c *client, from, to int, filter string) map[string]any {
	return c.got(w.path("/timeline/planned?from=" + ahead3594(from) + "&to=" + ahead3594(to) + filter))
}

// lines3594 is the epics and work items of an answer, by title.
func lines3594(t *testing.T, planned map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, l := range rows3187(t, planned, "lines") {
		out[asString(l["title"])] = l
	}
	return out
}

// entries3594 is every entry of the tool's timeline, page after page.
func entries3594(t *testing.T, w *work3259, c *client, args map[string]any) []map[string]any {
	t.Helper()
	all, cursor := []map[string]any{}, ""
	for range 50 {
		send := map[string]any{"command": "timeline", "project": w.id}
		maps.Copy(send, args)
		if cursor != "" {
			send["cursor"] = cursor
		}
		page := c.call("manage_project", send)
		all = append(all, rows3187(t, page, "entries")...)
		if cursor = asString(page["next_cursor"]); cursor == "" {
			return all
		}
	}
	t.Fatal("the timeline has no last page")
	return nil
}

// names3594 is what the entries ahead are named and the actions of the past ones,
// in their order.
func names3594(entries []map[string]any) (ahead, past []string) {
	for _, e := range entries {
		if e["planned"] == true {
			ahead = append(ahead, asString(e["name"]))
		} else {
			past = append(past, asString(e["action"]))
		}
	}
	return ahead, past
}

// opening3594 is a project with an epic that is late, an item of it under way, one
// that is closed, one without dates, and a date of the project.
func opening3594(t *testing.T) (w *work3259, epic, tills string) {
	t.Helper()
	w = newWork3711(t, "Harbor Street")
	epic = asString(w.do(t, "epic_create", map[string]any{"title": "Fit out the store", "start": ahead3594(-9), "due": ahead3594(-1)})["reference"])
	tills = asString(w.item(t, map[string]any{"title": "Order the tills", "epic": epic, "start": ahead3594(-3), "due": ahead3594(6), "assignee": emailPeer2892})["reference"])
	w.item(t, map[string]any{"title": "Paint the walls", "epic": epic, "start": ahead3594(-8), "due": ahead3594(-4), "state": "closed", "outcome": "done"})
	w.item(t, map[string]any{"title": "A bike rack"})
	w.do(t, "date_set", map[string]any{"name": "Supplier closed", "first": ahead3594(4), "last": ahead3594(8)})
	return w, epic, tills
}

// TestIssue3594_ARangeThatSpansTodayHasBothSides: the same days answer what
// changed and what is planned, on the page's routes and in the tool's one list.
func TestIssue3594_ARangeThatSpansTodayHasBothSides(t *testing.T) {
	w, epic, tills := opening3594(t)
	got := planned3594(w, w.lead, -7, 7, "")
	lines := lines3594(t, got)
	if len(lines) != 3 || lines["Order the tills"]["reference"] != tills || lines["Order the tills"]["epic"] != lines["Fit out the store"]["id"] {
		t.Fatalf("a week on each side has the work %v", lines)
	}
	if e := lines["Fit out the store"]; e["late"] != true || asString(e["reference"]) != epic || number2588(asMap(e["counts"])["closed"]) != 1 || number2588(asMap(e["counts"])["total"]) != 2 {
		t.Errorf("an epic past its due date with one of two items closed is %v", e)
	}
	if item := lines["Order the tills"]; item["late"] != false || days3594(item) != ahead3594(-3)+">"+ahead3594(6) || !strings.HasSuffix(asString(item["path"]), "/work/"+tills) {
		t.Errorf("an item under way is %v", item)
	}
	dates := rows3187(t, got, "dates")
	if len(dates) != 1 || dates[0]["name"] != "Supplier closed" || number2588(got["undated"]) != 1 {
		t.Errorf("it has the dates %v and %v without dates", dates, got["undated"])
	}
	below := project2892(t, w.lead, "Permits", w.id)
	w.lead.call("manage_project", map[string]any{"command": "work_create", "project": below, "title": "Ask the city"})
	with := planned3594(w, w.lead, -7, 7, "&include_sub_projects=true")
	listed := w.lead.got("/api/v1/portal/work/list?f.due=undated&f.project=" + w.id + "&f.project=" + below)
	if number2588(with["undated"]) != 2 || number2588(listed["total"]) != 2 || !strings.Contains(asJSON(with["undated_in"]), below) {
		t.Errorf("with the sub-project %v items have no dates, in %v, and the list they lead to has %v", with["undated"], with["undated_in"], listed["total"])
	}
	for _, args := range []map[string]any{{"due_when": "undated"}, {"due_when": "undated", "include_sub_projects": true}} {
		got := w.do(t, "work_list", args)
		if want := map[bool]int{false: 1, true: 2}[args["include_sub_projects"] == true]; number2588(got["total"]) != want {
			t.Errorf("an agent asking for %v is told %v, want %d", args, got["total"], want)
		}
	}
	if n := len(lines3594(t, planned3594(w, w.lead, 20, 30, ""))); n != 0 {
		t.Errorf("a time in which nothing is planned has %d lines", n)
	}
	if list := w.lead.got(w.path("/timeline/lines?from=" + ahead3594(-7) + "&to=" + ahead3594(7))); len(asList(list["lines"])) == 0 {
		t.Errorf("the same days have no activity: %v", list)
	}

	ahead, past := names3594(entries3594(t, w, w.lead, map[string]any{"from": ahead3594(-7), "to": ahead3594(7)}))
	if want := []string{tills + " Order the tills", "Supplier closed"}; !slices.Equal(ahead, want) || !slices.Contains(past, "work_created") {
		t.Errorf("the tool lists ahead %q, want %q, and of the past %q", ahead, want, past)
	}
	if ahead, _ = names3594(entries3594(t, w, w.lead, map[string]any{})); len(ahead) != 0 {
		t.Errorf("a timeline with no end lists what is ahead: %q", ahead)
	}
}

func days3594(line map[string]any) string {
	return asString(line["start"]) + ">" + asString(line["due"])
}

// TestIssue3594_AChangedDueDateMovesTheBarAndLeavesTheRecord.
func TestIssue3594_AChangedDueDateMovesTheBarAndLeavesTheRecord(t *testing.T) {
	w, _, tills := opening3594(t)
	w.do(t, "work_update", map[string]any{"ref": tills, "due": ahead3594(12)})
	if l := lines3594(t, planned3594(w, w.lead, 0, 7, ""))["Order the tills"]; days3594(l) != ahead3594(-3)+">"+ahead3594(12) {
		t.Errorf("after the change the item is planned as %v", l)
	}
	entries := text2892(entries3594(t, w, w.lead, map[string]any{"actions": []any{"work_due"}}))
	if !strings.Contains(entries, ahead3594(6)) || !strings.Contains(entries, ahead3594(12)) {
		t.Errorf("the record of the change is %s", entries)
	}
	said := saying3735(asList(w.lead.got(w.path(lines3735))["lines"]), tills, "due")
	if len(said) == 0 {
		t.Error("no line of the activity says that the due date changed")
	}
}

// TestIssue3594_NothingPlannedChangesNothing: no rows, no dates, no days ahead for
// the presets, and a tool answer that is the history alone.
func TestIssue3594_NothingPlannedChangesNothing(t *testing.T) {
	w := newWork3259(t, "No plans")
	got := planned3594(w, w.lead, -30, 30, "")
	if len(rows3187(t, got, "lines")) != 0 || len(rows3187(t, got, "dates")) != 0 || number2588(got["undated"]) != 0 {
		t.Errorf("a project with no work has planned %v", got)
	}
	if offered := w.lead.got(w.path("/timeline/offered")); offered["planned_to"] != nil {
		t.Errorf("the presets go ahead to %v", offered["planned_to"])
	}
	whole := entries3594(t, w, w.lead, map[string]any{})
	if with := entries3594(t, w, w.lead, map[string]any{"to": ahead3594(30)}); text2892(with) != text2892(whole) {
		t.Errorf("a time that ends ahead changes the history from %v to %v", whole, with)
	}
	w.item(t, map[string]any{"title": "Order the tills", "due": ahead3594(12)})
	if offered := w.lead.got(w.path("/timeline/offered")); offered["planned_to"] != ahead3594(12) {
		t.Errorf("with an item due in 12 days the presets go ahead to %v", offered["planned_to"])
	}
}

// TestIssue3594_CountsMatchTheListOnBothSidesOfToday: the activity counts what it
// lists in days that go past today, each filter and the search keep the same
// planned work wherever it is asked for, and pages of the tool neither repeat nor
// leave out an entry.
func TestIssue3594_CountsMatchTheListOnBothSidesOfToday(t *testing.T) {
	w, _, tills := opening3594(t)
	days := "&from=" + ahead3594(-7) + "&to=" + ahead3594(7)
	if n, listed := changes3735(t, w, w.lead, days), len(asList(w.lead.got(w.path(lines3735 + days))["lines"])); n == 0 || n != listed {
		t.Errorf("%d changes are counted and %d listed", n, listed)
	}
	for filter, want := range map[string][]string{
		"&who=" + url.QueryEscape(emailPeer2892): {"Fit out the store", "Order the tills"},
		"&q=tills":                               {"Fit out the store", "Order the tills"},
		"&q=" + tills:                            {"Fit out the store", "Order the tills"},
		"&q=supplier":                            {},
		"&kind=work":                             {"Fit out the store", "Order the tills", "Paint the walls"},
		"&kind=site&kind=asset":                  {},
		"&what=work%3Aclose":                     {},
		"&wrong=true":                            {},
	} {
		got := planned3594(w, w.lead, -7, 7, filter)
		titles := []string{}
		for title := range lines3594(t, got) {
			titles = append(titles, title)
		}
		slices.Sort(titles)
		if !slices.Equal(titles, want) || number2588(got["undated"]) != 0 {
			t.Errorf("%s keeps %q and counts %v without dates, want %q and none", filter, titles, got["undated"], want)
		}
		if n := len(rows3187(t, got, "dates")); (n == 1) != (filter == "&q=supplier") {
			t.Errorf("%s keeps %d dates", filter, n)
		}
	}
	whole := entries3594(t, w, w.lead, map[string]any{"to": ahead3594(7)})
	if one := entries3594(t, w, w.lead, map[string]any{"to": ahead3594(7), "limit": 1}); text2892(one) != text2892(whole) {
		t.Errorf("one entry a page is %d entries, all at once %d", len(one), len(whole))
	}
	for _, kinds := range []any{[]any{"project"}, `["project"]`, "project"} {
		if ahead, _ := names3594(entries3594(t, w, w.lead, map[string]any{"to": ahead3594(7) + "T00:00:00Z", "kinds": kinds})); len(ahead) != 2 {
			t.Errorf("kinds %v keeps ahead %q", kinds, ahead)
		}
	}
	if status, out := w.lead.rest(http.MethodGet, w.path("/timeline/planned?from="+ahead3594(3)+"&to="+ahead3594(1)), http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a time that ends before it starts: %d %v", status, out)
	}
}

// TestIssue3594_AViewerSeesTheSameRows: and somebody who does not open the project
// sees none, nor a date of a project above that they do not open.
func TestIssue3594_AViewerSeesTheSameRows(t *testing.T) {
	w, _, _ := opening3594(t)
	w.member(t, emailPeer2892, "viewer")
	filter := "&include_sub_projects=true"
	if lead, viewer := text2892(planned3594(w, w.lead, -30, 30, filter)), text2892(planned3594(w, w.peer, -30, 30, filter)); lead != viewer {
		t.Errorf("the lead sees %s and a Viewer %s", lead, viewer)
	}
	above := project2892(t, w.lead, "Store openings", "")
	w.lead.call("manage_project", map[string]any{"command": "date_set", "project": above, "name": "Yearly audit", "first": ahead3594(25)})
	w.do(t, "update", map[string]any{"parent": above})
	t.Cleanup(func() { w.do(t, "update", map[string]any{"parent": ""}) }) // so that both are deleted
	args := map[string]any{"to": ahead3594(30)}
	if lead := text2892(planned3594(w, w.lead, -30, 30, "")) + text2892(entries3594(t, w, w.lead, args)); strings.Count(lead, "Yearly audit") < 2 {
		t.Errorf("whoever opens the project above does not see its date: %s", lead)
	}
	viewer := text2892(planned3594(w, w.peer, -30, 30, "")) + text2892(entries3594(t, w, w.peer, args)) + text2892(w.peer.got(w.path("/timeline/offered")))
	for _, secret := range []string{"Yearly audit", "Store openings", above, ahead3594(25)} {
		if strings.Contains(viewer, secret) {
			t.Errorf("a reader of the sub-project alone is told %q", secret)
		}
	}
	if status, _ := w.outside.rest(http.MethodGet, w.path("/timeline/planned"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("somebody on no team is answered %d", status)
	}
}

// TestIssue3594_AThousandItemsAreReadInASecond: 60 epics with 1,000 items, all of
// them in the time asked for.
func TestIssue3594_AThousandItemsAreReadInASecond(t *testing.T) {
	const epics, items, batch = 60, 1000, 50
	w := newWork3259(t, "A large plan")
	refs := make([]string, epics)
	for i := range refs {
		refs[i] = asString(w.do(t, "epic_create", map[string]any{"title": fmt.Sprintf("Epic %d", i+1), "start": ahead3594(i - 30), "due": ahead3594(i)})["reference"])
	}
	for from := 0; from < items; from += batch {
		some := make([]any, batch)
		for i := range some {
			n := from + i
			some[i] = map[string]any{"title": fmt.Sprintf("Work item %d", n+1), "epic": refs[n%epics], "start": ahead3594(n%60 - 30), "due": ahead3594(n % 60)}
		}
		var send any = some
		if from == 0 {
			raw, err := json.Marshal(some)
			if err != nil {
				t.Fatal(err)
			}
			send = string(raw)
		}
		w.do(t, "work_create", map[string]any{"work_items": send})
	}
	for _, path := range []string{"/timeline/planned?from=" + ahead3594(-90) + "&to=" + ahead3594(90), "/timeline/offered"} {
		var got map[string]any
		readWithin(t, path, time.Second, func() { got = w.lead.got(w.path(path)) })
		if lines, ok := got["lines"].([]any); ok && len(lines) != epics+items {
			t.Errorf("%d lines are planned, want %d", len(lines), epics+items)
		}
	}
}
