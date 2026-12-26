//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3391: the list of releases is found by note, person and file,
// says where each is served, and shows an outsider nothing.
//
// Wire forms: GET .../releases/list takes q, sort, f.environment, f.person and
// f.state as strings in the query.

func releases3391(t *testing.T) *site2604 {
	t.Helper()
	s := site3378(t, "acc3391-", map[string]string{"index.html": "<h1>One</h1>"})
	s.put3378(t, "New opening hours", map[string]string{"index.html": "<h1>One</h1>", "hours.html": "9 to 5"})
	s.put3378(t, "Hours are gone", map[string]string{"index.html": "<h1>Three</h1>"})
	return s
}

func TestIssue3391_AReleaseIsFoundByWhatItSays(t *testing.T) {
	s := releases3391(t)
	all := s.ok3378(t, s.key, http.MethodGet, "/releases/list", nil)
	items := asList(all["items"])
	if asInt(all["total"]) != 3 || asInt(items[0]["number"]) != 3 || asJSON(items[0]["served_in"]) != `["dev"]` {
		t.Fatalf("the releases: %v", all["_raw"])
	}
	changes := asMap(items[0]["changes"])
	if asInt(changes["changed"]) != 1 || asInt(changes["removed"]) != 1 {
		t.Errorf("what release 3 changed: %v", changes)
	}
	for query, want := range map[string]int{"?q=opening": 2, "?q=asset.owner": 3, "?f.environment=dev": 3} {
		if got := s.ok3378(t, s.key, http.MethodGet, "/releases/list"+query, nil); asInt(got["total"]) == 0 || (want != 3 && asInt(asList(got["items"])[0]["number"]) != want) {
			t.Errorf("%s: %v", query, got["_raw"])
		}
	}
	s.hidden3378(t, "/releases/list")
}

func TestIssue3391_AViewerOfProdIsNotToldWhatDevServes(t *testing.T) {
	s := releases3391(t)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	got := s.ok3378(t, keyPeer2604, http.MethodGet, "/releases/list", nil)
	for _, r := range asList(got["items"]) {
		if asJSON(r["served_in"]) != "[]" || asJSON(r["kept_by"]) != "[]" {
			t.Errorf("told of dev: %v", r)
		}
	}
	if find3378(asList(asMap(got["filters"])["environment"]), "value", "dev") != nil {
		t.Errorf("told of dev in a filter: %v", got["filters"])
	}
}

// The names of files are searched for people who manage the site. Somebody who
// views it finds releases by their notes.
func TestIssue3391_AViewerDoesNotSearchTheNamesOfFiles(t *testing.T) {
	s := changes2895(t, "acc3391-")
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"dev"}})
	total := func(key, text string) int {
		return asInt(s.ok3378(t, key, http.MethodGet, "/releases?find="+text, nil)["total"])
	}
	if n := total(s.key, "new.html"); n != 2 {
		t.Errorf("the owner finds %d releases by a file's name, want 2", n)
	}
	// "about" is in the name of a file and in no note.
	if n := total(keyPeer2604, "about"); n != 0 {
		t.Errorf("a viewer finds %d releases by a file's name", n)
	}
	if n := total(keyPeer2604, "first"); n != 1 {
		t.Errorf("a viewer finds %d releases by a note, want 1", n)
	}
}
