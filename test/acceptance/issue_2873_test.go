//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #2873: a site request's email names what it asks for, in a
// sentence per purpose, never the form sentence ("version 55 of the form for
// use without signing in") a private site's promotion was sent; and a promote
// that serves the release a request still waits on withdraws that request, so
// nobody is left to clear it by hand.
//
// Notices are read from the administrators' notification history
// (GET /api/v1/admin/notifications), where each is written in the call that
// files or decides its request.
//
// Wire forms: POST /api/v1/portal/sites/{site}/promote takes a JSON object of
// strings; PUT .../environments/{name} takes requires_approval as a boolean;
// POST .../domains takes hostname and environment as strings and PUT
// .../domains/{host} public as a boolean; POST /api/v1/portal/approvals/{id}/decide
// takes decision as a string; manage_site promote takes command, site, from and
// to as strings, sent as literal tools/call params.

// issue2873Subjects are the notification history's subjects that contain
// text, by recipient.
func issue2873Subjects(t *testing.T, text string) map[string][]string {
	t.Helper()
	admin := connect(t)
	status, body := admin.rest(http.MethodGet, "/api/v1/admin/notifications?per_page=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the notification history: %d %v", status, body)
	}
	rows, _ := body["data"].([]any)
	out := map[string][]string{}
	for _, r := range rows {
		row, _ := r.(map[string]any)
		subject := fmt.Sprint(row["subject"])
		if strings.Contains(subject, text) {
			out[fmt.Sprint(row["recipient"])] = append(out[fmt.Sprint(row["recipient"])], subject+" ["+fmt.Sprint(row["category"])+"]")
		}
	}
	return out
}

// issue2873NoFormSentence fails when any notice naming the site reads as a
// form opened to people who are not signed in.
func issue2873NoFormSentence(t *testing.T, site string) {
	t.Helper()
	for to, subjects := range issue2873Subjects(t, site) {
		for _, s := range subjects {
			if strings.Contains(s, "of the form") || strings.Contains(s, "for use without signing in") {
				t.Errorf("%s was sent the form sentence about site %s: %s", to, site, s)
			}
		}
	}
}

// TestIssue2873_ASitePromotionsEmailNamesTheRelease: the owner of a private
// site promotes dev to a prod that requires approval; the administrators are
// asked to approve "release 1 of site <name> to be served in prod", and the
// owner's decision email names the same release.
func TestIssue2873_ASitePromotionsEmailNamesTheRelease(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2873-promote-")
	s.setEnv(t, s.key, "prod", map[string]any{"requires_approval": true})
	s.publish(t, s.key, "one")

	status, got := s.rest(t, s.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod", "reason": "acceptance 2873"})
	want2559(t, "the owner promoting to prod", status, http.StatusOK, got)
	if got["status"] != "awaiting_approval" {
		t.Fatalf("the promote did not wait on Approvals: %v", got["_raw"])
	}
	want := "asked for approval of release 1 of site " + s.name + " to be served in prod"
	asked := issue2873Subjects(t, want)
	if len(asked) == 0 {
		t.Fatalf("no administrator was asked %q; the history holds %v", want, issue2873Subjects(t, s.name))
	}
	for to, subjects := range asked {
		if strings.EqualFold(to, devOwnerEmail) {
			t.Errorf("the requester was asked to approve their own request")
		}
		for _, sub := range subjects {
			if !strings.HasSuffix(sub, "[approval]") {
				t.Errorf("the request to %s is not queued as an approval: %s", to, sub)
			}
		}
	}

	req, _ := got["approval"].(map[string]any)
	id, _ := req["id"].(string)
	status, decided := rest2559(t, keyAdmin2604, http.MethodPost, "/api/v1/portal/approvals/"+url.PathEscape(id)+"/decide", map[string]any{"decision": "deny"})
	want2559(t, "denying in the portal", status, http.StatusOK, decided)
	told := issue2873Subjects(t, "decided your request for approval of release 1 of site "+s.name+" to be served in prod")
	if len(told[devOwnerEmail]) != 1 {
		t.Errorf("the owner was not told of the decision on their release: %v", issue2873Subjects(t, s.name))
	}
	issue2873NoFormSentence(t, s.name)
}

// TestIssue2873_APublicAddressEmailSaysAnyone: making a domain of a prod that
// requires approval public asks the administrators to open "the address
// <host> of site <name>" to anyone, without signing in.
func TestIssue2873_APublicAddressEmailSaysAnyone(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2873-public-")
	s.setEnv(t, s.key, "prod", map[string]any{"requires_approval": true})
	host := "www." + s.name + ".example.test"
	status, got := s.rest(t, s.key, http.MethodPost, "/domains", map[string]any{"hostname": host, "environment": "prod"})
	want2559(t, "adding prod's domain", status, http.StatusCreated, got)
	if asked := s.domainAccess2604(t, s.key, host, map[string]any{"public": true}); asked["status"] != "awaiting_approval" {
		t.Fatalf("making prod's domain public did not wait: %v", asked["_raw"])
	}
	want := "asked for approval of the address " + host + " of site " + s.name + " to be opened to anyone, without signing in"
	if asked := issue2873Subjects(t, want); len(asked) == 0 {
		t.Fatalf("no administrator was asked %q; the history holds %v", want, issue2873Subjects(t, s.name))
	}
	issue2873NoFormSentence(t, s.name)
}

// TestIssue2873_ADirectPromoteWithdrawsTheWaitingRequest: the owner's agent
// asks to promote dev to prod and gets APPROVAL_REQUIRED, which emails the
// administrators the release; the owner then promotes in the portal. The
// release is served, and the agent's request no longer waits: it reads
// withdrawn, decided by the owner, saying the release was served without it.
func TestIssue2873_ADirectPromoteWithdrawsTheWaitingRequest(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2873-settle-")
	s.publish(t, s.key, "one")
	agent := connectAs(t, keyOwner2604)
	res, text, err := agent.callRaw("manage_site", map[string]any{"command": "promote", "site": s.name, "from": "dev", "to": "prod"})
	if err != nil || !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("the agent's promote to prod did not wait on a person: %v %s", err, text)
	}
	id := requestIn2643(t, text)
	if asked := issue2873Subjects(t, "asked for approval of release 1 of site "+s.name+" to be served in prod"); len(asked) == 0 {
		t.Errorf("the agent's request named no release to the administrators: %v", issue2873Subjects(t, s.name))
	}

	s.promote(t, "dev", "prod")
	served2518For(t, s, "", "one")

	status, got := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/approvals/"+url.PathEscape(id), nil)
	want2559(t, "reading the agent's request", status, http.StatusOK, got)
	if got["status"] != "withdrawn" {
		t.Fatalf("the request for a release already served still reads %v: %v", got["status"], got["_raw"])
	}
	if !strings.EqualFold(fmt.Sprint(got["decided_by"]), devOwnerEmail) {
		t.Errorf("the withdrawn request names %v, not the owner who served the release", got["decided_by"])
	}
	if c := fmt.Sprint(got["decision_comment"]); !strings.Contains(c, "Release 1 was served in prod without this request") {
		t.Errorf("the withdrawn request does not say why: %q", c)
	}
	status, list := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/approvals?status=pending", nil)
	want2559(t, "reading the pending requests", status, http.StatusOK, list)
	if strings.Contains(fmt.Sprint(list["_raw"]), id) {
		t.Errorf("the request still waits in Approvals: %v", list["_raw"])
	}
	issue2873NoFormSentence(t, s.name)
}
