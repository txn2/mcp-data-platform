//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3332: a request is declined with a reason, the second person
// learns who decided, and approving a release allows it without putting it on
// the site.
//
// Wire forms: POST .../approve takes note as a string, .../decline takes reason
// as a string.

func TestIssue3332_ARequestIsDeclinedWithAReasonOnce(t *testing.T) {
	admin, peer := connect(t), connectAs(t, devPeerAPIKey)
	path := approvals3331 + approval2907(t, admin, devPeerEmailAddr)
	if status, out := peer.rest(http.MethodPost, path+"/decline", jsonBody(t, map[string]any{"reason": ""})); status != http.StatusUnprocessableEntity {
		t.Errorf("declining without a reason: %d %v", status, out)
	}
	status, out := peer.rest(http.MethodPost, path+"/decline", jsonBody(t, map[string]any{"reason": "Not before Monday."}))
	if status != http.StatusOK || out["status"] != "denied" || out["can_decide"] != false {
		t.Fatalf("declining: %d %v", status, out)
	}
	status, out = admin.rest(http.MethodPost, path+"/approve", jsonBody(t, map[string]any{"note": ""}))
	if status != http.StatusConflict || out["decided_by"] != devPeerEmailAddr || out["note"] != "Not before Monday." {
		t.Errorf("deciding it second: %d %v", status, out)
	}
}

func TestIssue3332_ApprovingAReleaseDoesNotPutItOnTheSite(t *testing.T) {
	admin := connect(t)
	s := newSite2559(t, keyEngineer2559)
	host := s.name + "-live.example.test"
	s.addDomain(t, keyEngineer2559, host, "prod", true)
	s.publish(t, keyEngineer2559, "", "allowed")
	body := map[string]any{"from": "dev", "to": "prod", "reason": "ready"}
	status, asked := rest2559(t, keyEngineer2559, http.MethodPost, s.path("/promote"), body)
	want2559(t, "asking", status, http.StatusOK, asked)
	path := approvals3331 + asString(asMap(asked["approval"])["id"])
	if page := admin.got(path + "/page"); page["type"] != "site_release" || len(asMap(page["words"])["approve"].([]any)) == 0 {
		t.Errorf("the page before the decision: %s", asJSON(page))
	}
	status, out := admin.rest(http.MethodPost, path+"/approve", jsonBody(t, map[string]any{"note": "Go ahead."}))
	if status != http.StatusOK || out["status"] != "approved" || asMap(out["facts"])["done"] != false {
		t.Fatalf("approving: %d %v", status, out)
	}
	if r := onHost(t, host, http.MethodGet, "/", nil, ""); strings.Contains(r.body, "<h1>allowed</h1>") {
		t.Error("approving put the release on the site")
	}
	status, done := rest2559(t, keyEngineer2559, http.MethodPost, s.path("/promote"), body)
	want2559(t, "carrying it out", status, http.StatusOK, done)
	if page := admin.got(path + "/page"); asMap(page["facts"])["done"] != true {
		t.Errorf("the page afterwards: %s", asJSON(page["facts"]))
	}
}
