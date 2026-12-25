//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3396: the Access page says who can open what and why, what a
// person loses before access is taken away, and takes each change back.
//
// Wire forms: GET .../access/list, /person and /without take strings in the
// query; POST .../access/change and /remove take a JSON object: email and level
// as strings, organization as a boolean and environments as a list of strings.

func TestIssue3396_APersonsAccessSaysWhereItComesFrom(t *testing.T) {
	s := site3378(t, "acc3396-", map[string]string{"index.html": "<h1>One</h1>"})
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"dev"}})
	got := s.ok3378(t, s.key, http.MethodGet, "/access/person?email="+emailPeer2604, nil)
	if got["level"] != "view" || asJSON(got["environments"]) != `["dev"]` || len(asList(got["reasons"])) != 1 {
		t.Errorf("why the peer can open it: %v", got["_raw"])
	}
	list := s.ok3378(t, s.key, http.MethodGet, "/access/list?sort=name", nil)
	if find3378(asList(list["items"]), "kind", "owner")["email"] != "asset.owner@example.com" || find3378(asList(list["items"]), "email", emailPeer2604) == nil {
		t.Errorf("the list: %v", list["_raw"])
	}
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodGet, "/access/list", nil)
}

func TestIssue3396_AChangeAndARemovalAreTakenBack(t *testing.T) {
	s := site3378(t, "acc3396-", map[string]string{"index.html": "<h1>One</h1>"})
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"dev"}})
	changed := s.ok3378(t, s.key, http.MethodPost, "/access/change", map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	if item := asMap(changed["item"]); asJSON(item["environments"]) != `["prod"]` {
		t.Errorf("the row as it is now: %v", changed["_raw"])
	}
	undone3378(t, s.key, changed)
	removed := s.ok3378(t, s.key, http.MethodPost, "/access/remove", map[string]any{"email": emailPeer2604})
	s.hidden3378(t, "/facts")
	undone3378(t, s.key, removed)
	got := s.ok3378(t, s.key, http.MethodGet, "/access/person?email="+emailPeer2604, nil)
	if asJSON(got["environments"]) != `["dev"]` {
		t.Errorf("after undo: %v", got["_raw"])
	}
}

func TestIssue3396_TakingEveryoneAwaySaysHowManyLoseIt(t *testing.T) {
	s := site3378(t, "acc3396-", map[string]string{"index.html": "<h1>One</h1>"})
	s.ok3378(t, s.key, http.MethodPost, "/access/change", map[string]any{"organization": true, "environments": []string{"dev"}})
	got := s.ok3378(t, s.key, http.MethodGet, "/access/without?kind=organization", nil)
	if asJSON(got["environments"]) != `["dev"]` || asInt(got["lose"]) == 0 {
		t.Errorf("who loses it: %v", got["_raw"])
	}
}
