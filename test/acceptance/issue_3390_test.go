//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3390: folders of Resources are added to a site, changed and
// removed one at a time, each with a way back, and one of somebody else's
// library is not told of.
//
// Wire forms: POST .../folders/add, /change and /remove take a JSON object of
// strings: prefix, scope, scope_id and folder; with and without If-Match.

func TestIssue3390_AFolderIsAddedAndRemovedAndComesBack(t *testing.T) {
	s := site3378(t, "acc3390-", map[string]string{"index.html": `<img src="/photos/a.txt">`})
	lib := newLibrary2591(t, s.key)
	lib.upload(t, s.key, "", "a.txt", "text/plain", []byte("a"))
	added := s.ok3378(t, s.key, http.MethodPost, "/folders/add", lib.mount("/photos/"))
	row := find3378(asList(added["items"]), "prefix", "/photos/")
	if row["state"] != "open" || asInt(row["files"]) != 1 || asInt(added["most"]) != 20 {
		t.Fatalf("added: %v", added["_raw"])
	}
	removed := s.ok3378(t, s.key, http.MethodPost, "/folders/remove", map[string]any{"prefix": "/photos/"})
	if len(asList(removed["items"])) != 0 {
		t.Errorf("removed: %v", removed["_raw"])
	}
	status, late := s.based3378(t, s.key, http.MethodPost, "/folders/remove", asString(added["version"]), map[string]any{"prefix": "/photos/"})
	if status != http.StatusConflict || late["changed_by"] != "asset.owner@example.com" {
		t.Errorf("a change from an older list: %d %v", status, late["_raw"])
	}
	undone3378(t, s.key, removed)
	if items := asList(s.ok3378(t, s.key, http.MethodGet, "/folders", nil)["items"]); len(items) != 1 {
		t.Errorf("after undo: %v", items)
	}
}

func TestIssue3390_AFolderTheCallerCannotOpenIsNotAdded(t *testing.T) {
	s := site3378(t, "acc3390-", map[string]string{"index.html": "<h1>One</h1>"})
	theirs := newLibrary2591(t, keyPeer2604)
	theirs.upload(t, keyPeer2604, "", "salary.csv", "text/csv", []byte("x"))
	refused := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/folders/add", theirs.mount("/x/"))
	none := theirs
	none.folder = "never-3390"
	if absent := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/folders/add", none.mount("/x/")); refused == "" || absent == "" {
		t.Errorf("%q, and for no folder %q", refused, absent)
	}
	s.hidden3378(t, "/folders")
}
