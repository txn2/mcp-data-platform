//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3394: before a branch is released, each page it no longer has
// gets a redirect chosen for it, kept until the release and published with it.
//
// Wire forms: PUT .../branch/redirects/chosen takes redirects as a list of
// {page, to}; PUT .../branch/left-gone takes page as a string and left_gone as
// a boolean; POST .../branch/release takes note as a string.

func TestIssue3394_ChosenRedirectsAreKeptAndReleased(t *testing.T) {
	s, b := branch3393(t, "acc3394-")
	b.ok3378(t, b.key, http.MethodPost, "/files/move", map[string]any{"from": "prices.html", "to": "costs/prices.html", "base": 1})
	b.ok3378(t, b.key, http.MethodPost, "/files/remove", map[string]any{"path": "jobs.html", "base": 2})
	missing := asList(b.ok3378(t, b.key, http.MethodGet, "/branch/check", nil)["missing_pages"])
	if len(missing) != 2 || find3378(missing, "page", "/prices.html")["similar"] != "/costs/prices" {
		t.Fatalf("pages the branch no longer has: %v", missing)
	}
	b.ok3378(t, b.key, http.MethodPut, "/branch/redirects/chosen", map[string]any{"redirects": []map[string]string{{"page": "/prices.html", "to": "/costs/prices"}, {"page": "/jobs.html", "to": "/"}}})
	missing = asList(b.ok3378(t, b.key, http.MethodGet, "/branch/check", nil)["missing_pages"])
	if find3378(missing, "page", "/jobs.html")["chosen"] != "/" {
		t.Errorf("a choice is not kept: %v", missing)
	}
	b.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodGet, "/branch/check", nil)
	b.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodPut, "/branch/redirects/chosen", map[string]any{"redirects": []map[string]string{{"page": "/jobs.html", "to": "/x"}}})
	done := b.ok3378(t, b.key, http.MethodPost, "/branch/release", map[string]any{"note": "New look"})
	if done["status"] != "released" || done["environment"] != "dev" {
		t.Errorf("released: %v", done["_raw"])
	}
	redirects := asString(s.ok3378(t, s.key, http.MethodGet, "/file/content?path=_redirects", nil)["_raw"])
	if !strings.Contains(redirects, "/costs/prices") || !strings.Contains(redirects, "/jobs.html") {
		t.Errorf("the original's redirects: %s", redirects)
	}
}
