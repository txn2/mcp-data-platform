//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3397: a domain is checked before it is added, says what to
// enter where it was bought, and is changed, moved and removed with a way back.
//
// Wire forms: POST .../domains/add takes a JSON object: hostname, environment,
// mode and reason as strings, primary and public as booleans; /change takes
// booleans, /move takes environment as a string, /remove takes no body.

func domains3397(t *testing.T, s *site2604, key string) []map[string]any {
	t.Helper()
	return asList(s.ok3378(t, key, http.MethodGet, "/domains/list", nil)["items"])
}

func TestIssue3397_ADomainIsAddedMovedAndRemovedWithAWayBack(t *testing.T) {
	s := site3378(t, "acc3397-", map[string]string{"index.html": "<h1>One</h1>"})
	s.setEnv(t, s.key, "stage", map[string]any{})
	host := s.name + ".example.test"
	if free := s.ok3378(t, s.key, http.MethodGet, "/domains/check?hostname="+host, nil); free["available"] != true {
		t.Fatalf("before it is added: %v", free["_raw"])
	}
	s.ok3378(t, s.key, http.MethodPost, "/domains/add", map[string]any{"hostname": "https://" + host + "/start", "environment": "stage"})
	row := find3378(domains3397(t, s, s.key), "hostname", host)
	if row["environment"] != "stage" || row["public"] != false || asMap(row["state"])["kind"] == nil {
		t.Fatalf("added: %v", row)
	}
	if taken := s.ok3378(t, s.key, http.MethodGet, "/domains/check?hostname="+host, nil); taken["available"] != false || taken["reason"] != "This site already has this domain." {
		t.Errorf("after it is added: %v", taken["_raw"])
	}
	moved := s.ok3378(t, s.key, http.MethodPost, "/domains/"+host+"/move", map[string]any{"environment": "prod"})
	if got := find3378(domains3397(t, s, s.key), "hostname", host); got["environment"] != "prod" {
		t.Errorf("moved: %v", got)
	}
	undone3378(t, s.key, moved)
	removed := s.ok3378(t, s.key, http.MethodPost, "/domains/"+host+"/remove", nil)
	if len(domains3397(t, s, s.key)) != 0 {
		t.Error("it is still listed")
	}
	undone3378(t, s.key, removed)
	if got := find3378(domains3397(t, s, s.key), "hostname", host); got["environment"] != "stage" {
		t.Errorf("after both were taken back: %v", got)
	}
}

func TestIssue3397_WhoHasADomainIsNotToldToAStranger(t *testing.T) {
	s := site3378(t, "acc3397-", map[string]string{"index.html": "<h1>One</h1>"})
	host := s.name + ".example.test"
	s.ok3378(t, s.key, http.MethodPost, "/domains/add", map[string]any{"hostname": host, "environment": "prod"})
	other := newSite2604(t, keyPeer2604, "acc3397o-")
	got := other.ok3378(t, keyPeer2604, http.MethodGet, "/domains/check?hostname="+host, nil)
	if got["available"] != false || strings.Contains(asString(got["reason"]), "“"+s.name) {
		t.Errorf("a domain of a site the peer cannot open: %v", got["_raw"])
	}
	s.hidden3378(t, "/domains/list", "/domains/check?hostname="+host)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"dev"}})
	if seen := domains3397(t, s, keyPeer2604); len(seen) != 0 {
		t.Errorf("a viewer of dev reads prod's domains: %v", seen)
	}
}

// A domain of an environment that requires approval waits for an administrator.
func TestIssue3397_ADomainForEveryoneWaitsForAnAdministrator(t *testing.T) {
	s := site3378(t, "acc3397-", map[string]string{"index.html": "<h1>One</h1>"})
	host := s.name + ".example.test"
	sendsToApprovals2938(t, s.name, "prod")
	added := s.ok3378(t, s.key, http.MethodPost, "/domains/add", map[string]any{"hostname": host, "environment": "prod", "public": true, "reason": "The shop opens."})
	if added["status"] != "awaiting_approval" {
		t.Fatalf("added: %v", added["_raw"])
	}
	row := find3378(domains3397(t, s, s.key), "hostname", host)
	if row["public"] != false || row["request"] == nil {
		t.Errorf("while it waits: %v", row)
	}
	id := asString(asList(s.ok3378(t, s.key, http.MethodGet, "/requests", nil)["items"])[0]["id"])
	decideInPortal2643(t, id)
	s.ok3378(t, s.key, http.MethodPost, "/requests/"+id+"/carry-out", nil)
	if row = find3378(domains3397(t, s, s.key), "hostname", host); row["public"] != true {
		t.Errorf("after it was approved: %v", row)
	}
}
