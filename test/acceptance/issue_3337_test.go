//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Issue #3337: writing a knowledge page.
//
// Wire forms: a page is written with strings and an array of tags. No
// parameter admits a second form.

// TestIssue3337_WhoSavesSecondIsToldWhoSavedFirst, and nothing is written over.
func TestIssue3337_WhoSavesSecondIsToldWhoSavedFirst(t *testing.T) {
	c, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	title := "Two savers " + nonce("acc3337")
	id := c.page(title, "At first.")
	peer.does(http.StatusOK, http.MethodPut, pagesAPI+"/"+id, "1", map[string]any{"title": title, "body": "By the peer."})
	out := c.does(http.StatusConflict, http.MethodPut, pagesAPI+"/"+id, "1", map[string]any{"title": title, "body": "By the owner."})
	if by, _ := out["changed_by"].(string); !strings.HasPrefix(by, "asset.peer@") || out["changed_at"] == nil {
		t.Errorf("the refusal does not say who saved and when: %v", out)
	}
	if now := c.got(pagesAPI + "/" + id); now["body"] != "By the peer." {
		t.Errorf("the page reads %v", now["body"])
	}
}

// TestIssue3337_APageThatSaysItAlreadyIsOffered while the title is typed.
func TestIssue3337_APageThatSaysItAlreadyIsOffered(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	title := "Returns without receipt " + nonce("acc3337")
	id := c.page(title, "How it goes.")
	if named(rows(t, c.got(pagesAPI+"/similar?title="+url.QueryEscape(title)), "pages"), "id", id) == nil {
		t.Error("the page with this title is not offered")
	}
	if named(rows(t, c.got(pagesAPI+"/similar?except="+id+"&title="+url.QueryEscape(title)), "pages"), "id", id) != nil {
		t.Error("a page is offered as similar to itself")
	}
}
