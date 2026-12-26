//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3388: the files of a site are read folder by folder, found by
// name and by text, and moved or deleted without a broken link.
//
// Wire forms: POST .../files/move takes a JSON object: from, to and note as
// strings, base as a number, redirect and dry_run as booleans; POST
// .../files/remove takes path as a string and base as a number.

func tree3388() map[string]string {
	return map[string]string{
		"index.html":         `<link rel="stylesheet" href="/css/site.css"><a href="/news/holidays">Holidays</a><p>Open until 20:00</p>`,
		"news/holidays.html": `<img src="/img/logo.svg"><p>Closed</p>`,
		"img/logo.svg":       "<svg/>",
		"css/site.css":       "body{color:teal}",
	}
}

func TestIssue3388_AFolderSaysWhoChangedWhatAndASearchFindsText(t *testing.T) {
	s := site3378(t, "acc3388-", tree3388())
	s.put3378(t, "Hours", map[string]string{"index.html": tree3388()["index.html"] + "!", "news/holidays.html": tree3388()["news/holidays.html"], "img/logo.svg": "<svg/>", "css/site.css": "body{color:teal}"})
	root := s.ok3378(t, s.key, http.MethodGet, "/files/folder", nil)
	index := find3378(asList(root["items"]), "path", "index.html")
	if len(asList(root["folders"])) != 3 || asInt(index["changed_in"]) != 2 || index["changed_by"] != "asset.owner@example.com" {
		t.Errorf("the top folder: %v", root["_raw"])
	}
	if news := asList(s.ok3378(t, s.key, http.MethodGet, "/files/folder?path=news/", nil)["items"]); len(news) != 1 || asInt(news[0]["changed_in"]) != 1 {
		t.Errorf("news: %v", news)
	}
	found := s.ok3378(t, s.key, http.MethodGet, "/files/search?q=20:00", nil)
	if lines := asList(found["lines"]); asInt(found["lines_total"]) != 1 || lines[0]["path"] != "index.html" {
		t.Errorf("text found: %v", found["_raw"])
	}
	uses := s.ok3378(t, s.key, http.MethodGet, "/files/uses?path=img/logo.svg", nil)
	if asInt(uses["total"]) != 1 {
		t.Errorf("pages that use the picture: %v", uses["_raw"])
	}
	s.hidden3378(t, "/files/folder", "/files/search?q=20", "/files/uses?path=img/logo.svg")
}

func TestIssue3388_AMoveChangesTheLinksAndIsTakenBack(t *testing.T) {
	s := site3378(t, "acc3388-", tree3388())
	index := func() string {
		return asString(s.ok3378(t, s.key, http.MethodGet, "/file/content?path=index.html", nil)["_raw"])
	}
	move := map[string]any{"from": "news/holidays.html", "to": "news/christmas.html", "base": 1, "redirect": true, "dry_run": true}
	if dry := s.ok3378(t, s.key, http.MethodPost, "/files/move", move); asInt(dry["links"]) != 1 || strings.Contains(index(), "christmas") {
		t.Errorf("what a move would change: %v", dry["_raw"])
	}
	move["dry_run"] = false
	moved := s.ok3378(t, s.key, http.MethodPost, "/files/move", move)
	if asInt(moved["release"]) != 2 || !strings.Contains(index(), "/news/christmas") || len(asList(moved["redirects"])) == 0 {
		t.Errorf("moved: %v", moved["_raw"])
	}
	status, late := s.rest(t, s.key, http.MethodPost, "/files/move", move)
	if status != http.StatusConflict || late["changed_by"] != "asset.owner@example.com" {
		t.Errorf("a move from an older release: %d %v", status, late["_raw"])
	}
	undone3378(t, s.key, moved)
	if !strings.Contains(index(), "/news/holidays") {
		t.Error("undo did not bring the link back")
	}
	gone := s.ok3378(t, s.key, http.MethodPost, "/files/remove", map[string]any{"path": "news/", "base": asInt(s.ok3378(t, s.key, http.MethodGet, "/files/folder", nil)["release"])})
	if asInt(gone["files"]) != 1 {
		t.Errorf("a folder deleted: %v", gone["_raw"])
	}
	s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodGet, "/file/content?path=news/holidays.html", nil)
}
