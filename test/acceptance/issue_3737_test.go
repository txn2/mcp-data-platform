//go:build integration

package acceptance

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3737: a Lead closes the days of a logbook on a project, up to
// and with one, under Details > Logbooks, or an agent does with manage_project.
// Nobody then adds, changes, deletes or restores an entry of those days, nor
// moves one there, whichever way it is sent.
//
// Wire forms: the portal's GET takes up_to in the query, its PUT a JSON object
// whose up_to is a string and expected an integer, and its DELETE no body;
// manage_project's log_close takes project, log and day as strings and expected
// as an integer, left out and sent, and log_open project and log as strings;
// log_add's values is sent as an object and as a string of JSON, and entries as
// an array and as a string of JSON.

const (
	lastDay3737 = "2026-11-30"
	openDay3737 = "2026-12-01"
	refused3737 = "is closed up to November 30, 2026 by "
)

// closedPath3737 is the route of a logbook's closed days on a project.
func closedPath3737(project, log string) string {
	return "/projects/" + project + "/logs/" + log + "/closed"
}

// close3737 closes a logbook on a project as the page does: it reads what the
// close covers, and names that number.
func close3737(t *testing.T, c *client, project, log, day string) map[string]any {
	t.Helper()
	held := portal3712(t, c, closedPath3737(project, log)+"?up_to="+day)
	return ask3711(t, c, http.StatusOK, http.MethodPut, closedPath3737(project, log), map[string]any{"up_to": day, "expected": held["entries"]})
}

// closedOn3737 is up to which day a list of logbooks says one is closed, "" for
// an open one.
func closedOn3737(logs any, log string) string {
	return asString(at3712(logged3712(logs, log), "closed", "up_to"))
}

// entry3737 records one entry of an hour in the portal and answers its id.
func entry3737(t *testing.T, c *client, kind, id, log, day string) string {
	t.Helper()
	made := add3712(t, c, http.StatusCreated, on3712(kind, id, log, map[string]any{"hours": "1h"}, map[string]any{"day": day, "key": unique1579()}))
	return asString(at3712(made, "entries", 0, "id"))
}

// count3737 is how many entries of a logbook a project holds.
func count3737(t *testing.T, c *client, project, log string) float64 {
	t.Helper()
	_, n := totals3712(t, c, "project", project, log)
	return n
}

// TestIssue3737_AClosedDayTakesNoEntryHoweverItIsSent covers criterion 1: after
// a close up to November 30 an entry for that day is refused, and one for
// December 1 is saved, from the portal, the API, manage_project, an import by key
// and a script; the refusal names the day and who closed it.
func TestIssue3737_AClosedDayTakesNoEntryHoweverItIsSent(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Website care")
	it := w.item(t, map[string]any{"title": "Answer the questions"})
	id, ref := asString(it["id"]), asString(it["reference"])
	entry3737(t, w.peer, "work_item", id, log, lastDay3737)
	if got := closedOn3737(close3737(t, w.lead, w.id, log, lastDay3737)["logs"], log); got != lastDay3737 {
		t.Fatalf("closed up to %q", got)
	}

	hour := map[string]any{"hours": "1h"}
	source := `def main():
    """Records one hour."""
    day = run.params["day"]
    platform.result(platform.call("manage_project", {"command": "log_add", "ref": "` + ref + `", "log": "` + log + `", "day": day, "again": True, "values": {"hours": "1h"}}))
`
	_, script := w.lead.automation("acc3737", source, map[string]any{"day": openDay3737}, map[string]any{
		"params": []any{map[string]any{"name": "day", "type": "string", "default": openDay3737}},
	})
	args := func(day string, more map[string]any) map[string]any {
		out := map[string]any{"command": "log_add", "project": w.id, "ref": ref, "log": log, "day": day, "again": true, "values": hour}
		maps.Copy(out, more)
		if more["entries"] != nil {
			delete(out, "values")
		}
		return out
	}
	tool := func(c *client, more map[string]any) func(day string) (bool, string) {
		return func(day string) (bool, string) {
			res, text, err := c.callRaw("manage_project", args(day, more))
			return err == nil && !res.IsError, text
		}
	}
	ways := map[string]func(day string) (saved bool, text string){
		"the portal, a Member": func(day string) (bool, string) {
			status, out := w.peer.rest(http.MethodPost, "/api/v1/portal/log-entries", jsonBody(t, map[string]any{"again": true, "entries": []any{on3712("work_item", id, log, hour, map[string]any{"day": day})}}))
			return status == http.StatusCreated, asJSON(out)
		},
		"the portal, a Lead": func(day string) (bool, string) {
			status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/log-entries", jsonBody(t, map[string]any{"again": true, "entries": []any{on3712("project", w.id, log, hour, map[string]any{"day": day})}}))
			return status == http.StatusCreated, asJSON(out)
		},
		"manage_project":                   tool(w.peer, nil),
		"manage_project, values in a text": tool(w.peer, map[string]any{"values": asJSON(hour)}),
		"an import by key": tool(w.lead, map[string]any{"entries": []any{
			map[string]any{"ref": ref, "key": unique1579(), "values": hour}, map[string]any{"ref": ref, "key": unique1579(), "values": hour, "day": openDay3737},
		}}),
		"an import in a text": tool(w.lead, map[string]any{"entries": asJSON([]any{map[string]any{"ref": ref, "key": unique1579(), "values": hour}})}),
		"a script": func(day string) (bool, string) {
			_, text, err := w.lead.callRaw("run_script", map[string]any{"name": script, "wait_seconds": 60, "args": map[string]any{"day": day}})
			return err == nil && strings.Contains(text, `"succeeded"`), text
		},
	}
	for name, send := range ways {
		before := count3737(t, w.lead, w.id, log)
		if saved, text := send(lastDay3737); saved || !strings.Contains(text, refused3737) {
			t.Errorf("%s, %s: saved %v: %.600s", name, lastDay3737, saved, text)
		}
		if n := count3737(t, w.lead, w.id, log); n != before {
			t.Errorf("%s: a refused entry was kept: %v entries, %v before", name, n, before)
		}
		if saved, text := send(openDay3737); !saved {
			t.Errorf("%s, %s: %.600s", name, openDay3737, text)
		}
	}
	if got := closedOn3737(ask3711(t, w.lead, http.StatusOK, http.MethodDelete, closedPath3737(w.id, log), nil)["logs"], log); got != "" {
		t.Errorf("opened, it is closed up to %s", got)
	}
	entry3737(t, w.peer, "work_item", id, log, lastDay3737)
}

// TestIssue3737_AnEntryOfAClosedDayStaysAsItIs covers criterion 2: it is not
// changed, deleted, restored or moved to an open day, and an entry of an open day
// is not moved to a closed one; its page and its agent say that it is closed.
func TestIssue3737_AnEntryOfAClosedDayStaysAsItIs(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Shop fitting")
	it := w.item(t, map[string]any{"title": "Fit the shelves"})
	id := asString(it["id"])
	kept, late, gone := entry3737(t, w.peer, "work_item", id, log, lastDay3737), entry3737(t, w.peer, "work_item", id, log, openDay3737), entry3737(t, w.peer, "work_item", id, log, "2026-11-29")
	undo := asString(at3712(ask3711(t, w.peer, http.StatusOK, http.MethodDelete, "/log-entries/"+gone, nil), "undo", "id"))
	close3737(t, w.lead, w.id, log, lastDay3737)

	for who, c := range map[string]*client{"a Member": w.peer, "a Lead": w.lead} {
		for what, send := range map[string]struct {
			method, path string
			body         map[string]any
		}{
			"changed":               {http.MethodPatch, "/log-entries/" + kept, map[string]any{"values": map[string]any{"hours": "2h"}, "base_version": 1}},
			"moved to an open day":  {http.MethodPatch, "/log-entries/" + kept, map[string]any{"day": openDay3737, "base_version": 1}},
			"moved to a closed day": {http.MethodPatch, "/log-entries/" + late, map[string]any{"day": lastDay3737, "base_version": 1}},
			"deleted":               {http.MethodDelete, "/log-entries/" + kept, nil},
		} {
			if out := asJSON(ask3711(t, c, http.StatusBadRequest, send.method, send.path, send.body)); !strings.Contains(out, refused3737) {
				t.Errorf("%s, %s: %s", who, what, out)
			}
		}
		for command, args := range map[string]map[string]any{"log_update": {"entry": kept, "note": "Later"}, "log_remove": {"entry": kept}} {
			if text := w.refusal(t, c, command, args); !strings.Contains(text, refused3737) {
				t.Errorf("%s, %s: %s", who, command, text)
			}
		}
	}
	status, out := w.peer.rest(http.MethodPost, "/api/v1/portal/undo/"+undo, http.NoBody)
	if status == http.StatusOK || !strings.Contains(asJSON(out), refused3737) {
		t.Errorf("restored: %d %v", status, out)
	}
	if sums, n := totals3712(t, w.peer, "work_item", id, log); n != 2 || sums["hours"] != "2h" {
		t.Errorf("after all that: %v entries, %v", n, sums)
	}

	page := portal3712(t, w.lead, "/log-entries?kind=work_item&id="+id)
	told := tool3712(w.lead, "log_list", map[string]any{"project": w.id, "ref": it["reference"]})
	for where, list := range map[string]any{"the item's page": page["entries"], "log_list": told["entries"]} {
		for _, e := range asList(list) {
			if shut := e["id"] == kept; (e["closed"] == true) != shut || (e["can_change"] == true) == shut {
				t.Errorf("%s: the entry of %v is closed %v and can change %v", where, e["day"], e["closed"], e["can_change"])
			}
		}
	}
}

// TestIssue3737_AnEntryOfThatMomentIsCountedOrRefused covers criterion 3: a
// close names the number of entries it was told of, on either replica; an entry
// recorded at the same moment is in that number, or it is refused.
func TestIssue3737_AnEntryOfThatMomentIsCountedOrRefused(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Depot")
	entry3737(t, w.peer, "project", w.id, log, lastDay3737)
	bases := []string{}
	for _, r := range replicas(t) {
		bases = append(bases, r.base)
	}
	peer, lead := connectAt(t, bases[0], keyPeer2892), connectAt(t, bases[len(bases)-1], keyOwner2892)
	type answer struct {
		status int
		body   map[string]any
	}
	for round := range 8 {
		held := portal3712(t, w.lead, closedPath3737(w.id, log)+"?up_to="+lastDay3737)["entries"]
		added, closed := make(chan answer, 1), make(chan answer, 1)
		go func() {
			status, out := peer.rest(http.MethodPost, "/api/v1/portal/log-entries", jsonBody(t, map[string]any{"again": true, "entries": []any{on3712("project", w.id, log, map[string]any{"hours": "1h"}, map[string]any{"day": lastDay3737})}}))
			added <- answer{status, out}
		}()
		go func() {
			status, out := lead.rest(http.MethodPut, "/api/v1/portal"+closedPath3737(w.id, log), jsonBody(t, map[string]any{"up_to": lastDay3737, "expected": held}))
			closed <- answer{status, out}
		}()
		entry, shut := <-added, <-closed
		n := count3737(t, w.lead, w.id, log)
		switch {
		case shut.status == http.StatusOK && entry.status == http.StatusBadRequest && n == held:
			ask3711(t, w.lead, http.StatusOK, http.MethodDelete, closedPath3737(w.id, log), nil)
		case shut.status == http.StatusConflict && entry.status == http.StatusCreated && shut.body["entries"] == n:
		default:
			t.Fatalf("round %d: the close of %v entries answered %d %v, the entry %d %v, and there are %v", round, held, shut.status, shut.body, entry.status, entry.body, n)
		}
	}

	// An agent is told the number first, and one that was added since is refused.
	told := tool3712(w.lead, "log_close", map[string]any{"project": w.id, "log": log, "day": lastDay3737})
	if day := at3712(tool3712(w.lead, "logs", map[string]any{"project": w.id}), "on", "closed", log, "up_to"); day != nil || asString(told["notice"]) == "" {
		t.Errorf("log_close without expected: %v", told)
	}
	entry3737(t, w.peer, "project", w.id, log, lastDay3737)
	if text := w.refusal(t, w.lead, "log_close", map[string]any{"log": log, "day": lastDay3737, "expected": told["entries"]}); !strings.Contains(text, fmt.Sprintf("there are %v entries", count3737(t, w.lead, w.id, log))) {
		t.Errorf("one more by now: %s", text)
	}
	if out := tool3712(w.lead, "log_close", map[string]any{"project": w.id, "log": log, "day": lastDay3737, "expected": count3737(t, w.lead, w.id, log)}); closedOn3737(out["logs"], log) != lastDay3737 {
		t.Errorf("the right number: %v", out)
	}
	if out := tool3712(w.lead, "log_open", map[string]any{"project": w.id, "log": log}); closedOn3737(out["logs"], log) != "" {
		t.Errorf("log_open: %v", out)
	}
}

// TestIssue3737_AMemberSeesItAndDoesNotCloseIt covers criterion 4, and somebody
// outside the project is told nothing.
func TestIssue3737_AMemberSeesItAndDoesNotCloseIt(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Harbor office")
	it := w.item(t, map[string]any{"title": "Paint the door"})
	entry3737(t, w.peer, "work_item", asString(it["id"]), log, lastDay3737)
	close3737(t, w.lead, w.id, log, lastDay3737)
	path := closedPath3737(w.id, log)
	try := func(c *client, want int) {
		t.Helper()
		ask3711(t, c, want, http.MethodGet, path+"?up_to="+lastDay3737, nil)
		ask3711(t, c, want, http.MethodPut, path, map[string]any{"up_to": openDay3737, "expected": 1})
		ask3711(t, c, want, http.MethodDelete, path, nil)
		w.refusal(t, c, "log_close", map[string]any{"log": log, "day": openDay3737, "expected": 1})
		w.refusal(t, c, "log_close", map[string]any{"log": log, "day": openDay3737})
		w.refusal(t, c, "log_open", map[string]any{"log": log})
	}
	try(w.peer, http.StatusForbidden)
	try(w.outside, http.StatusNotFound)
	w.member(t, emailPeer2892, "viewer")
	try(w.peer, http.StatusForbidden)

	on := portal3712(t, w.peer, "/logged?kind=work_item&id="+asString(it["id"]))
	seen := map[string]string{
		"the project's details": closedOn3737(portal3712(t, w.peer, "/projects/"+w.id+"/logs")["logs"], log),
		"the work item":         asString(at3712(on, "closed", log, "up_to")),
		"an agent":              asString(at3712(tool3712(w.peer, "logs", map[string]any{"project": w.id}), "on", "closed", log, "up_to")),
	}
	for where, day := range seen {
		if day != lastDay3737 {
			t.Errorf("%s says closed up to %q", where, day)
		}
	}
	if r := report3714(t, w.peer, map[string]string{"log": log, "project": w.id, "from": "2026-11-01", "to": lastDay3737}); at3712(r, "closed", "period") != "whole" {
		t.Errorf("a report of November: closed %v", r["closed"])
	}
	part := report3714(t, w.peer, map[string]string{"log": log, "project": w.id})
	if at3712(part, "closed", "period") != "part" || at3712(part, "closed", "up_to") != lastDay3737 {
		t.Errorf("a report of all days: closed %v", part["closed"])
	}
	if r := report3714(t, w.peer, map[string]string{"log": log, "project": w.id, "from": openDay3737}); at3712(r, "closed", "period") != "none" {
		t.Errorf("a report of open days: closed %v", r["closed"])
	}

	// Who closed and opened it is in the project's history.
	ask3711(t, w.lead, http.StatusOK, http.MethodDelete, path, nil)
	said := []string{}
	for _, e := range asList(tool3712(w.peer, "timeline", map[string]any{"project": w.id, "actions": []any{"log_closed", "log_opened"}})["entries"]) {
		said = append(said, asString(e["summary"]))
	}
	if len(said) != 2 || !strings.HasPrefix(said[0], "Opened all days of Time") || !strings.HasPrefix(said[1], "Closed Time") || !strings.HasSuffix(said[1], "up to "+lastDay3737) {
		t.Errorf("the timeline says %q", said)
	}
}

// TestIssue3737_ClosedDaysCoverWhatIsBelowAndGoAlong covers criterion 5: a close
// covers the sub-projects, and a sub-project that moves under a project that is
// open keeps its entries, which stay closed until its own Lead opens them. An
// item goes to another project with the sub-project it is in: by itself it stays
// in its project, and changes its epic there without its entries being touched.
func TestIssue3737_ClosedDaysCoverWhatIsBelowAndGoAlong(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w, other := newWork3711(t, "Client"), newWork3711(t, "Another client")
	sub := &work3259{id: project2892(t, w.lead, "Client website", w.id), admin: w.admin, lead: w.lead, peer: w.peer, outside: w.outside}
	it := sub.item(t, map[string]any{"title": "Write the text"})
	id := asString(it["id"])
	kept := entry3737(t, w.peer, "work_item", id, log, lastDay3737)
	close3737(t, w.lead, w.id, log, lastDay3737)
	still := func(when string) {
		t.Helper()
		out := ask3711(t, w.peer, http.StatusBadRequest, http.MethodPatch, "/log-entries/"+kept, map[string]any{"note": "Later", "base_version": 1})
		if !strings.Contains(asJSON(out), refused3737) {
			t.Errorf("%s: %v", when, out)
		}
		if sums, n := totals3712(t, w.peer, "work_item", id, log); n != 1 || sums["hours"] != "1h" {
			t.Errorf("%s: %v entries, %v", when, n, sums)
		}
		if day := closedOn3737(portal3712(t, w.lead, "/projects/"+sub.id+"/logs")["logs"], log); day != lastDay3737 {
			t.Errorf("%s: closed up to %q", when, day)
		}
	}
	still("below the closed project")
	epic := sub.do(t, "epic_create", map[string]any{"title": "After launch"})
	sub.do(t, "work_update", map[string]any{"ref": it["reference"], "epic": epic["reference"]})
	still("in another epic")
	sub.do(t, "update", map[string]any{"parent": other.id})
	still("moved to another project")
	entry3737(t, other.peer, "project", other.id, log, lastDay3737)
	if n := count3737(t, w.lead, w.id, log); n != 0 {
		t.Errorf("the project it left counts %v entries", n)
	}
	ask3711(t, w.lead, http.StatusOK, http.MethodDelete, closedPath3737(sub.id, log), nil)
	ask3711(t, w.peer, http.StatusOK, http.MethodPatch, "/log-entries/"+kept, map[string]any{"note": "Later", "base_version": 1})
	if got := closedOn3737(portal3712(t, w.lead, "/projects/"+w.id+"/logs")["logs"], log); got != lastDay3737 {
		t.Errorf("the project it left is closed up to %q", got)
	}
}
