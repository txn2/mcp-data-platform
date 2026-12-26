//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3392: one release says what it changed against another, who
// deleted a file it no longer has, and is downloaded at once.
//
// Wire forms: GET .../releases/{number}/facts, /changes/list, /files/list,
// /gone and /download take from as a number and path, q and f.change as strings
// in the query.

func TestIssue3392_AReleaseSaysWhatChangedAndWhereItStands(t *testing.T) {
	s := releases3391(t)
	facts := s.ok3378(t, s.key, http.MethodGet, "/releases/2/facts", nil)
	place := asMap(facts["place"])
	if facts["note"] != "New opening hours" || asInt(facts["files"]) != 2 || asInt(place["position"]) != 2 || asInt(place["total"]) != 3 {
		t.Errorf("release 2: %v", facts["_raw"])
	}
	changes := s.ok3378(t, s.key, http.MethodGet, "/releases/3/changes/list", nil)
	if items := asList(changes["items"]); asInt(changes["from"]) != 2 || find3378(items, "path", "hours.html")["change"] != "deleted" || find3378(items, "path", "index.html")["change"] != "changed" {
		t.Errorf("against the one before: %v", changes["_raw"])
	}
	if one := s.ok3378(t, s.key, http.MethodGet, "/releases/3/changes/list?from=1&f.change=changed", nil); asInt(one["total"]) != 1 {
		t.Errorf("against release 1: %v", one["_raw"])
	}
	gone := s.ok3378(t, s.key, http.MethodGet, "/releases/3/gone?path=hours.html", nil)
	if asInt(gone["last_in"]) != 2 || asInt(gone["deleted_in"]) != 3 || gone["deleted_by"] != "asset.owner@example.com" {
		t.Errorf("a file it no longer has: %v", gone["_raw"])
	}
	if zip := asString(s.ok3378(t, s.key, http.MethodGet, "/releases/2/download", nil)["_raw"]); len(zip) < 4 || zip[:2] != "PK" {
		t.Errorf("not a zip: %.10q", zip)
	}
}

func TestIssue3392_TheFilesOfAReleaseAreForThoseWhoCanReadThem(t *testing.T) {
	s := releases3391(t)
	s.hidden3378(t, "/releases/2/facts", "/releases/2/files/list")
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	for _, rest := range []string{"/files/list", "/changes/list", "/gone?path=hours.html", "/download"} {
		s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodGet, "/releases/2"+rest, nil)
	}
}
