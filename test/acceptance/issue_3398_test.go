//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3398: History shows every change to a site, by kind, person,
// environment and time, and each person only what they may know of.
//
// Wire forms: GET .../history/list takes q, sort and f.<field> as strings in
// the query.

func TestIssue3398_EveryKindOfChangeIsInOneList(t *testing.T) {
	s := site3378(t, "acc3398-", map[string]string{"index.html": "<h1>One</h1>"})
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	s.ok3378(t, s.key, http.MethodPost, "/domains/add", map[string]any{"hostname": s.name + ".example.test", "environment": "prod"})
	s.setEnv(t, s.key, "dev", map[string]any{"internal_view": true})
	read := func(key, query string) []map[string]any {
		return asList(s.ok3378(t, key, http.MethodGet, "/history/list"+query, nil)["items"])
	}
	if find3378(read(s.key, "?f.kind=access"), "subject", emailPeer2604) == nil {
		t.Error("who it was shared with is not in it")
	}
	if domains := read(s.key, "?f.kind=domains"); len(domains) != 1 || domains[0]["by"] != "asset.owner@example.com" {
		t.Errorf("domains: %v", domains)
	}
	if len(read(s.key, "?f.environment=dev&f.at=24h")) == 0 {
		t.Error("nothing of dev today")
	}
	// A viewer of prod is told of its domain, and not of who can open what.
	if seen := read(keyPeer2604, "?f.kind=domains"); len(seen) != 1 {
		t.Errorf("a viewer of prod: %v", seen)
	}
	if seen := read(keyPeer2604, "?f.kind=access"); len(seen) != 0 {
		t.Errorf("a viewer reads who has access: %v", seen)
	}
	s.no3378(t, s.key, http.StatusBadRequest, http.MethodGet, "/history/list?f.secret=1", nil)
}

func TestIssue3398_HistoryOfASiteOneCannotOpenIsNotThere(t *testing.T) {
	site3378(t, "acc3398-", map[string]string{"index.html": "<h1>One</h1>"}).hidden3378(t, "/history/list")
}
