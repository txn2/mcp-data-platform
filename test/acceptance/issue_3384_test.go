//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3384: before a promote or a rollback the page says what will
// change, and either is taken back.
//
// Wire forms: POST .../promote takes {from, to} as strings; POST .../rollback
// takes environment as a string and release as a number. GET .../earlier takes
// offset and limit as numbers in the query.

func TestIssue3384_ReleasesToGoBackToAreListedNewestFirst(t *testing.T) {
	s := site3378(t, "acc3384-", map[string]string{"index.html": "<h1>One</h1>", "a.html": "a"})
	s.put3378(t, "Second", map[string]string{"index.html": "<h1>Two</h1>", "a.html": "a"})
	s.put3378(t, "Third", map[string]string{"index.html": "<h1>Three</h1>", "a.html": "b"})
	got := s.ok3378(t, s.key, http.MethodGet, "/environments/dev/earlier?limit=2", nil)
	items := asList(got["items"])
	if len(items) != 2 || asInt(got["total"]) != 2 || asInt(items[0]["number"]) != 2 || items[0]["default"] != true || items[0]["note"] != "Second" {
		t.Fatalf("earlier releases of dev: %v", got["_raw"])
	}
	if asInt(items[0]["files_back"]) != 2 || asInt(items[1]["files_back"]) != 2 {
		t.Errorf("how many files each brings back: %v", got["_raw"])
	}
}

func TestIssue3384_ARollbackIsTakenBack(t *testing.T) {
	s := site3378(t, "acc3384-", map[string]string{"index.html": "<h1>One</h1>"})
	s.promote(t, "dev", "prod")
	s.put3378(t, "Second", map[string]string{"index.html": "<h1>Two</h1>"})
	s.promote(t, "dev", "prod")
	back := s.ok3378(t, s.key, http.MethodPost, "/rollback", map[string]any{"environment": "prod", "release": 1})
	serves := func() int { return asInt(asMap(env3381(t, s, s.key, "prod")["release"])["number"]) }
	if got := serves(); got != 1 {
		t.Fatalf("after the rollback prod serves %d", got)
	}
	undone3378(t, s.key, back)
	if got := serves(); got != 2 {
		t.Errorf("after undo prod serves %d", got)
	}
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodPost, "/rollback", map[string]any{"environment": "prod", "release": 1})
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodGet, "/environments/dev/earlier", nil)
}
