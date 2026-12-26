//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3316: the header of a project says how much of its work is open
// and late and who leads it, also from above; a Member leaves by themselves; and
// whoever could open a deleted project reads that it was deleted and by whom.
//
// Wire forms: GET .../header takes no parameter; DELETE .../members takes email in
// the query and no body.

func TestIssue3316_TheHeaderHasTheWorkAndTheLeads(t *testing.T) {
	w := newWork3259(t, "Openings")
	w.item(t, map[string]any{"title": "Order the tills", "due": "2026-01-05"})
	head := w.lead.got(w.path("/header"))
	if number2588(head["open"]) != 1 || number2588(head["late"]) != 1 || asMap(head["you"])["role"] != "lead" {
		t.Errorf("the header: %v", head)
	}
	child := project2892(t, w.lead, "Harbor", w.id)
	w.lead.call("manage_project", map[string]any{"command": "set_member", "project": child, "email": emailPeer2892, "role": "member"})
	below := w.lead.got("/api/v1/portal/projects/" + child + "/header")
	path := rows(t, below, "path")
	if len(path) != 1 || path[0]["id"] != w.id || len(rows(t, below, "leads")) == 0 {
		t.Errorf("the header of a sub-project: %v", below)
	}
	if above := rows(t, w.peer.got("/api/v1/portal/projects/"+child+"/header"), "path"); len(above) != 0 {
		t.Errorf("a project the reader cannot open is named above: %v", above)
	}
}

func TestIssue3316_AMemberLeavesByThemselves(t *testing.T) {
	w := newWork3259(t, "Leaving")
	w.member(t, emailPeer2892, "member")
	if you := asMap(w.peer.got(w.path("/header"))["you"]); you["named"] != true || you["only_lead"] == true {
		t.Errorf("a Member's own line: %v", you)
	}
	if status, out := w.peer.rest(http.MethodDelete, w.path("/members?email="+emailPeer2892), http.NoBody); !succeeded(status) {
		t.Fatalf("leaving: %d %v", status, out)
	}
	if status, _ := w.peer.rest(http.MethodGet, w.path("/header"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("the project after leaving it: %d", status)
	}
	if you := asMap(w.lead.got(w.path("/header"))["you"]); you["only_lead"] != true {
		t.Errorf("the only Lead is not told: %v", you)
	}
	if status, out := w.lead.rest(http.MethodDelete, w.path("/members?email="+devOwnerEmail), http.NoBody); status != http.StatusBadRequest {
		t.Errorf("the only Lead leaving: %d %v", status, out)
	}
}

func TestIssue3316_ADeletedProjectSaysSoToItsTeam(t *testing.T) {
	w := newWork3259(t, "Deleted")
	w.member(t, emailPeer2892, "viewer")
	if status, out := w.lead.rest(http.MethodDelete, w.path(""), http.NoBody); !succeeded(status) {
		t.Fatalf("deleting it: %d %v", status, out)
	}
	status, out := w.peer.rest(http.MethodGet, w.path("/header"), http.NoBody)
	if status != http.StatusGone || out["deleted_by"] != devOwnerEmail || asString(out["name"]) == "" {
		t.Errorf("what a Viewer of it reads: %d %v", status, out)
	}
	if status, out := w.outside.rest(http.MethodGet, w.path("/header"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("what anyone else reads: %d %v", status, out)
	}
}
