//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3592: the dates of a project, one day or a range. A person
// adds, changes and deletes them under Dates on the Details tab, whose sheet is
// ui/src/pages/projects/dates's test, over the routes these criteria call; an
// agent through manage_project dates, date_set and date_remove, and reads the
// coming ones in get.
//
// Wire forms: manage_project date_set takes date, name, first, last, note and
// link as JSON strings, "" to clear last, note or link, and base_version as a
// JSON integer; dates, date_remove and get take project and date as JSON
// strings. POST /api/v1/portal/projects/{id}/dates and PATCH .../dates/{date}
// take a JSON object with the same names, link by its reference, by its id and
// as kind:id; DELETE takes no body.

// dates3592 is the dates a client sees on a project, by name.
func dates3592(t *testing.T, c *client, projectID string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, d := range rows3187(t, c.call("manage_project", map[string]any{"command": "dates", "project": projectID}), "dates") {
		out[asString(d["name"])] = d
	}
	return out
}

// undone3592 takes back a change the route answered with, and gives its status.
func undone3592(c *client, answer map[string]any) int {
	step, _ := answer["undo"].(map[string]any)
	status, _ := c.rest(http.MethodPost, "/api/v1/portal/undo/"+asString(step["id"]), http.NoBody)
	return status
}

func days3592(d map[string]any) string { return asString(d["first"]) + ">" + asString(d["last"]) }

// TestIssue3592_ADayAndARangeAreAddedChangedDeletedAndRestored: in the portal and
// through the tool, each change on the Timeline.
func TestIssue3592_ADayAndARangeAreAddedChangedDeletedAndRestored(t *testing.T) {
	w := newWork3259(t, "Opening")
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Fit out the store"})["reference"])

	status, day := w.lead.rest(http.MethodPost, w.path("/dates"), jsonBody(t, map[string]any{"name": "Opening day", "first": "2027-04-01", "link": epic}))
	link, _ := day["link"].(map[string]any)
	if status != http.StatusCreated || days3592(day) != "2027-04-01>" || link["reference"] != epic {
		t.Fatalf("a day added in the portal: %d %v", status, day)
	}
	path := w.path("/dates/" + asString(day["id"]))
	status, moved := w.lead.rest(http.MethodPatch, path, jsonBody(t, map[string]any{"last": "2027-04-03", "base_version": day["version"]}))
	if status != http.StatusOK || days3592(moved) != "2027-04-01>2027-04-03" || moved["name"] != "Opening day" {
		t.Fatalf("the day made a range: %d %v", status, moved)
	}
	status, stale := w.lead.rest(http.MethodPatch, path, jsonBody(t, map[string]any{"name": "Late", "base_version": day["version"]}))
	if status != http.StatusConflict {
		t.Errorf("a change from an older version: %d %v", status, stale)
	}
	if status := undone3592(w.lead, moved); status != http.StatusOK || days3592(dates3592(t, w.lead, w.id)["Opening day"]) != "2027-04-01>" {
		t.Errorf("Undo of the change answered %d", status)
	}
	status, gone := w.lead.rest(http.MethodDelete, path, http.NoBody)
	if status != http.StatusOK || dates3592(t, w.lead, w.id)["Opening day"] != nil {
		t.Fatalf("the day deleted: %d %v", status, gone)
	}
	if status := undone3592(w.lead, gone); status != http.StatusOK || dates3592(t, w.lead, w.id)["Opening day"] == nil {
		t.Errorf("Undo of the delete answered %d", status)
	}

	made := w.do(t, "date_set", map[string]any{"name": "Supplier closed", "first": "2027-03-10", "last": "2027-03-20", "note": "Nothing is delivered."})
	id := asString(made["id"])
	if id == "" || days3592(made) != "2027-03-10>2027-03-20" || made["undo"] != nil {
		t.Fatalf("date_set answered %v", made)
	}
	changed := w.do(t, "date_set", map[string]any{"date": id, "last": "", "note": "", "base_version": made["version"]})
	if days3592(changed) != "2027-03-10>" || changed["note"] != nil || changed["name"] != "Supplier closed" {
		t.Errorf("date_set of a date answered %v", changed)
	}
	w.do(t, "date_remove", map[string]any{"date": id})
	if dates3592(t, w.lead, w.id)["Supplier closed"] != nil {
		t.Error("date_remove left the date")
	}
	if back := w.do(t, "date_set", map[string]any{"date": id, "first": "2027-03-11"}); days3592(back) != "2027-03-11>" {
		t.Errorf("date_set of a date just deleted answered %v", back)
	}

	entries := text2892(rows3187(t, w.do(t, "timeline", map[string]any{"kinds": []any{"project"}, "limit": 100}), "entries"))
	for action, n := range map[string]int{"date_added": 2, "date_changed": 4, "date_removed": 2, "date_restored": 2} {
		if got := strings.Count(entries, `"action":"`+action+`"`); got != n {
			t.Errorf("the Timeline has %d entries %s, want %d: %s", got, action, n, entries)
		}
	}
	if !strings.Contains(entries, "Opening day") {
		t.Errorf("no entry names the date: %s", entries)
	}
}

// TestIssue3592_ALastDayBeforeTheFirstIsRefusedNamingBoth: when it is added and
// when it is changed, by the route and by the tool.
func TestIssue3592_ALastDayBeforeTheFirstIsRefusedNamingBoth(t *testing.T) {
	w := newWork3259(t, "Wrong ranges")
	const says = "The last day, 2027-03-01, is before the first, 2027-03-05."
	wrong := map[string]any{"name": "Audit", "first": "2027-03-05", "last": "2027-03-01"}
	status, out := w.lead.rest(http.MethodPost, w.path("/dates"), jsonBody(t, wrong))
	if status != http.StatusBadRequest || asString(out["detail"]) != says {
		t.Errorf("added in the portal: %d %v", status, out)
	}
	if text := w.refusal(t, w.lead, "date_set", wrong); !strings.Contains(text, says) {
		t.Errorf("added through the tool: %s", text)
	}
	made := w.do(t, "date_set", map[string]any{"name": "Audit", "first": "2027-03-05"})
	if text := w.refusal(t, w.lead, "date_set", map[string]any{"date": made["id"], "last": "2027-03-01"}); !strings.Contains(text, says) {
		t.Errorf("changed through the tool: %s", text)
	}
	if got := dates3592(t, w.lead, w.id); len(got) != 1 || days3592(got["Audit"]) != "2027-03-05>" {
		t.Errorf("after the refusals the project has %v", got)
	}
}

// TestIssue3592_ADateFromAboveNeedsTheProjectAbove: a reader of the sub-project
// alone sees its own dates and no word of the ones above; whoever opens both
// sees which project each is of and changes it there; and a Viewer changes none.
func TestIssue3592_ADateFromAboveNeedsTheProjectAbove(t *testing.T) {
	w := newWork3259(t, "Harbor Street")
	above := project2892(t, w.lead, "Store openings", "")
	w.do(t, "update", map[string]any{"parent": above})
	t.Cleanup(func() { w.do(t, "update", map[string]any{"parent": ""}) }) // so that both are deleted
	w.member(t, emailPeer2892, "viewer")
	soon := time.Now().UTC().AddDate(0, 0, 40).Format(time.DateOnly)
	top := w.lead.call("manage_project", map[string]any{"command": "date_set", "project": above, "name": "Yearly audit", "first": soon})
	own := w.do(t, "date_set", map[string]any{"name": "Opening day", "first": soon})

	seen := dates3592(t, w.lead, w.id)
	if len(seen) != 2 || !strings.HasPrefix(asString(seen["Yearly audit"]["project_name"]), "Store openings") || seen["Opening day"]["project"] != w.id {
		t.Errorf("whoever opens both sees %v", seen)
	}
	get := w.peer.call("manage_project", map[string]any{"command": "get", "project": w.id})
	status, route := w.peer.rest(http.MethodGet, w.path("/dates"), http.NoBody)
	for where, v := range map[string]any{"get": get["dates"], "the route": route, "dates": dates3592(t, w.peer, w.id)} {
		if text := text2892(v); !strings.Contains(text, "Opening day") || strings.Contains(text, "Yearly audit") || strings.Contains(text, above) {
			t.Errorf("a reader of the sub-project alone reads in %s: %s", where, text)
		}
	}
	if status != http.StatusOK || route["can_write"] != false {
		t.Errorf("the route for a Viewer: %d %v", status, route)
	}
	if status, out := w.lead.rest(http.MethodPatch, w.path("/dates/"+asString(top["id"])), jsonBody(t, map[string]any{"name": "Audit"})); status != http.StatusNotFound {
		t.Errorf("a date from above changed under the sub-project: %d %v", status, out)
	}
	for _, args := range []map[string]any{{"name": "Mine", "first": soon}, {"date": own["id"], "name": "Mine"}} {
		w.refusal(t, w.peer, "date_set", args)
	}
	w.refusal(t, w.peer, "date_remove", map[string]any{"date": own["id"]})
	if text := w.refusal(t, w.outside, "dates", nil); strings.Contains(text, "Opening day") || strings.Contains(text, "Harbor") {
		t.Errorf("somebody on no team is told: %s", text)
	}
}

// TestIssue3592_ADateStaysWithoutTheItemThatWasDeleted: a date about a page of
// the project stays when the page is deleted, without the link.
func TestIssue3592_ADateStaysWithoutTheItemThatWasDeleted(t *testing.T) {
	w := newWork3259(t, "Linked dates")
	id := asString(w.do(t, "add_page", map[string]any{"title": "Checklist", "body": "What the inspector asks for."})["page_id"])
	w.do(t, "date_set", map[string]any{"name": "Inspection", "first": "2027-04-01", "link": "page:" + id})
	link, _ := dates3592(t, w.lead, w.id)["Inspection"]["link"].(map[string]any)
	if link["id"] != id || link["title"] != "Checklist" {
		t.Fatalf("the date is about %v, want the page %s", link, id)
	}
	w.do(t, "page_remove", map[string]any{"page": id})
	if d := dates3592(t, w.lead, w.id)["Inspection"]; d == nil || d["link"] != nil {
		t.Errorf("after its page was deleted the date is %v", d)
	}
	if text := w.refusal(t, w.lead, "date_set", map[string]any{"name": "A", "first": "2027-04-01", "link": id}); !strings.Contains(text, "no epic, work item or page") {
		t.Errorf("a date about a deleted page: %s", text)
	}
}

// TestIssue3592_TwoHundredDatesAreReadAtOnce: the list of 200 dates and the
// planned part of the Timeline each answer all of them within two seconds. How
// they look is ui/e2e's.
func TestIssue3592_TwoHundredDatesAreReadAtOnce(t *testing.T) {
	w := newWork3259(t, "Many dates")
	first := time.Now().UTC()
	for i := range 200 {
		status, out := w.lead.rest(http.MethodPost, w.path("/dates"), jsonBody(t, map[string]any{"name": fmt.Sprintf("Delivery %d", i+1), "first": first.AddDate(0, 0, i).Format(time.DateOnly)}))
		if status != http.StatusCreated {
			t.Fatalf("date %d: %d %v", i+1, status, out)
		}
	}
	planned := w.path(fmt.Sprintf("/timeline/planned?from=%s&to=%s", first.Format(time.DateOnly), first.AddDate(0, 0, 200).Format(time.DateOnly)))
	for _, path := range []string{w.path("/dates"), planned} {
		readWithin(t, path, 2*time.Second, func() {
			status, out := w.lead.rest(http.MethodGet, path, http.NoBody)
			if n := len(rows3187(t, out, "dates")); status != http.StatusOK || n != 200 {
				t.Fatalf("%s: %d with %d dates", path, status, n)
			}
		})
	}
	if coming, _ := w.do(t, "get", nil)["dates"].(map[string]any); len(rows3187(t, coming, "coming")) != 20 || number(t, coming, "more") != 180 {
		t.Errorf("get answers the coming dates %v", coming)
	}
}
