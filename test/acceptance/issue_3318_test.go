//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3318: everyone who can do work in the project is offered with their
// role; a work item or an epic made by mistake is taken back while nothing else
// happened to it; the archive filters on several values at once; and archiving is
// undone in one step.
//
// Wire forms: GET .../people takes q in the query; GET .../work/list takes archived as
// true and repeated f.epic, f.outcome and f.person; POST .../work, .../epics and
// .../work-archive take JSON objects; POST /api/v1/portal/undo/{id} takes no body.

func TestIssue3318_WhoWorkCanBeGivenTo(t *testing.T) {
	w := newWork3259(t, "People")
	w.member(t, emailPeer2892, "member")
	people := w.lead.got(w.path("/people"))
	roles := map[string]any{}
	for _, p := range rows(t, people, "people") {
		roles[asString(p["email"])] = p["role"]
	}
	if number2588(people["total"]) != 2 || roles[devOwnerEmail] != "lead" || roles[emailPeer2892] != "member" {
		t.Errorf("the people of the project: %v", people)
	}
	if one := w.lead.got(w.path("/people?q=" + emailPeer2892)); number2588(one["total"]) != 1 {
		t.Errorf("one of them by address: %v", one)
	}
	if status, _ := w.outside.rest(http.MethodGet, w.path("/people"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team: %d", status)
	}
}

func TestIssue3318_AMistakeIsTakenBackWhileNothingHappenedToIt(t *testing.T) {
	w := newWork3259(t, "Mistakes")
	made := func(rest, title string) map[string]any {
		t.Helper()
		status, out := w.lead.rest(http.MethodPost, w.path(rest), jsonBody(t, map[string]any{"title": title}))
		if status != http.StatusCreated {
			t.Fatalf("making %q: %d %v", title, status, out)
		}
		return out
	}
	for _, rest := range []string{"/work", "/epics"} {
		out := made(rest, "A mistake")
		if status, _ := takenBack3317(t, w.peer, out); status != http.StatusNotFound {
			t.Errorf("someone else taking it back: %d", status)
		}
		if status, said := takenBack3317(t, w.lead, out); status != http.StatusOK {
			t.Fatalf("taking it back: %d %v", status, said)
		}
		if status, _ := w.lead.rest(http.MethodGet, w.path("/work/"+asString(out["reference"])), http.NoBody); status != http.StatusNotFound {
			t.Errorf("after it was taken back: %d", status)
		}
	}
	out := made("/work", "Not a mistake")
	w.do(t, "work_update", map[string]any{"ref": out["reference"], "assignee": devOwnerEmail})
	if status, said := takenBack3317(t, w.lead, out); status != http.StatusConflict {
		t.Errorf("taking back what was worked on: %d %v", status, said)
	}
}

func TestIssue3318_TheArchiveTakesSeveralValuesAndComesBackAtOnce(t *testing.T) {
	w := newWork3259(t, "Archive")
	refs := []string{}
	for _, outcome := range []string{"done", "dropped"} {
		refs = append(refs, asString(w.item(t, map[string]any{"title": outcome, "state": "closed", "outcome": outcome})["reference"]))
	}
	refs = append(refs, asString(w.item(t, map[string]any{"title": "later", "state": "backlog"})["reference"]))
	status, out := w.lead.rest(http.MethodPost, w.path("/work-archive"), jsonBody(t, map[string]any{"refs": refs}))
	if status != http.StatusOK {
		t.Fatalf("archiving three: %d %v", status, out)
	}
	archive := w.path("/work/list?archived=true")
	both := w.lead.got(archive + "&f.outcome=done&f.outcome=dropped")
	if number2588(both["total"]) != 2 || number2588(both["all"]) != 3 || count3315(both, "outcome", "backlog") != 1 {
		t.Errorf("done and dropped together: %v", both)
	}
	if status, said := takenBack3317(t, w.lead, out); status != http.StatusOK {
		t.Fatalf("undoing the archiving: %d %v", status, said)
	}
	if left := w.lead.got(archive); number2588(left["all"]) != 0 {
		t.Errorf("still in the archive: %v", left)
	}
}
