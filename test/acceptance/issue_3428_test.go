//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3428: one prompt: its versions, and offering it to others.
//
// Wire forms: JSON objects of strings and arrays of strings. No parameter
// admits a second form.

// TestIssue3428_AnEarlierTextIsUsedAgain and no version is lost.
func TestIssue3428_AnEarlierTextIsUsedAgain(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	made := owner.promptMade(nonce("acc3428"), "The first text.", nil)
	path := promptsAPI + "/" + asString(made["id"])
	owner.does(http.StatusOK, http.MethodPatch, path, asString(made["base_version"]), map[string]any{"content": "The second text.", "note": "Shorter"})
	if first := owner.got(path + "/history/1"); first["content"] != "The first text." {
		t.Fatalf("version 1 reads %v", first)
	}
	owner.does(http.StatusOK, http.MethodPost, path+"/history/1/use", "", nil)
	if now := owner.got(path + "/detail"); now["content"] != "The first text." {
		t.Errorf("the text is %v", now["content"])
	}
	list := rows(t, owner.got(path+"/history"), "items")
	if len(list) != 3 || list[0]["state"] != "in_use" || list[1]["note"] != "Shorter" {
		t.Errorf("the versions are %v", list)
	}
}

// TestIssue3428_AnOfferIsTakenBack and is then no request any more.
func TestIssue3428_AnOfferIsTakenBack(t *testing.T) {
	owner, admin := connectAs(t, devOwnerAPIKey), connect(t)
	word := nonce("acc3428o")
	made := owner.promptMade(word, "Read the sales.", nil)
	path := promptsAPI + "/" + asString(made["id"])
	offered := owner.does(http.StatusOK, http.MethodPost, path+"/offer", "", map[string]any{"scope": "global", "message": "Everybody asks me for it."})
	if under(offered, "request", "message") != "Everybody asks me for it." || under(offered, "can", "take_back") != true {
		t.Fatalf("after the offer the page says %v", offered)
	}
	waiting := adminPromptsAPI + "/list?show=requests&q=" + word
	if out := admin.got(waiting); out["total"] != float64(1) {
		t.Fatalf("an administrator sees %v requests, want 1", out["total"])
	}
	owner.does(http.StatusOK, http.MethodDelete, path+"/offer", "", nil)
	if out := admin.got(waiting); out["total"] != float64(0) {
		t.Errorf("after it was taken back an administrator sees %v requests", out["total"])
	}
}
