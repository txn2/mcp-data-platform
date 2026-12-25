//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3389: a change to a file is seen on its page before it is
// saved, and is not written over somebody else's.
//
// Wire forms: POST .../files/preview takes path and content as strings; PUT
// .../file takes path, content and note as strings and base as a number.

func TestIssue3389_APreviewShowsTheChangeAndSavesNothing(t *testing.T) {
	s := site3378(t, "acc3389-", tree3388())
	got := s.ok3378(t, s.key, http.MethodPost, "/files/preview", map[string]any{"path": "index.html", "content": "<h1>Open until 22:00</h1>"})
	if !strings.Contains(asString(got["html"]), "Open until 22:00") || asMap(got["page"])["address"] != "/" {
		t.Errorf("the preview: %v", got["_raw"])
	}
	if text := asString(s.ok3378(t, s.key, http.MethodGet, "/file/content?path=index.html", nil)["_raw"]); strings.Contains(text, "22:00") {
		t.Error("a preview was saved")
	}
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodPost, "/files/preview", map[string]any{"path": "index.html", "content": "x"})
}

func TestIssue3389_ASaveOverSomebodyElsesNamesThem(t *testing.T) {
	s := site3378(t, "acc3389-", tree3388())
	s.ok3378(t, s.key, http.MethodPut, "/file", map[string]any{"path": "index.html", "content": "<h1>Mine</h1>", "base": 1, "note": "Hours"})
	status, late := s.rest(t, keyAdmin2604, http.MethodPut, "/file", map[string]any{"path": "index.html", "content": "<h1>Theirs</h1>", "base": 1})
	if status != http.StatusConflict || late["changed_by"] != "asset.owner@example.com" || late["changed_at"] == nil {
		t.Errorf("a save from an older release: %d %v", status, late["_raw"])
	}
	if text := asString(s.ok3378(t, s.key, http.MethodGet, "/file/content?path=index.html", nil)["_raw"]); !strings.Contains(text, "Mine") {
		t.Errorf("the first save was written over: %s", text)
	}
}
