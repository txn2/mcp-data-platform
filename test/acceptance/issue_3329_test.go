//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3329: My work shows what is given to a person in every project, what
// they closed in the last 14 days, and an item closed by mistake is opened again.
//
// Wire forms: GET /api/v1/portal/work/list takes q, sort and repeated f.person, f.state,
// f.closed and f.project in the query; PATCH .../work/{ref} takes a JSON object of
// strings.

func TestIssue3329_WhatIClosedLatelyCanBeOpenedAgain(t *testing.T) {
	w, other := newWork3259(t, "Mine"), newWork3259(t, "Mine too")
	w.member(t, emailPeer2892, "member")
	other.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills", "assignee": emailPeer2892})["reference"])
	other.item(t, map[string]any{"title": "Copy the keys", "assignee": emailPeer2892})
	here := "&f.project=" + w.id + "&f.project=" + other.id
	open := w.peer.got("/api/v1/portal/work/list?f.person=me&f.state=backlog&f.state=todo&f.state=blocked" + here)
	if number2588(open["total"]) != 2 || asMap(asMap(open["projects"])[w.id])["can_write"] != true {
		t.Errorf("what is mine in two projects: %v", open)
	}
	change := func(to map[string]any) {
		t.Helper()
		if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, to)); status != http.StatusOK {
			t.Fatalf("%v: %d %v", to, status, out)
		}
	}
	lately := func() int {
		return number2588(w.peer.got("/api/v1/portal/work/list?f.person=me&f.state=closed&f.closed=14d" + here)["total"])
	}
	change(map[string]any{"state": "closed", "outcome": "done"})
	if got := lately(); got != 1 {
		t.Errorf("closed lately = %d, want 1", got)
	}
	change(map[string]any{"state": "todo"})
	if got := lately(); got != 0 {
		t.Errorf("closed lately after opening it again = %d, want 0", got)
	}
	if out := w.outside.got("/api/v1/portal/work/list?q=" + ref); number2588(out["total"]) != 0 || number2588(out["all"]) != 0 && len(asMap(out["projects"])) != 0 {
		t.Errorf("someone on neither team: %v", out)
	}
}
