//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3336: one knowledge page: how current it is, its history and what
// refers to it.
//
// Wire forms: confirming takes no body; going back sends the page's strings and
// its array of tags. No parameter admits a second form.

// TestIssue3336_SomebodySaysThatItIsStillRight: the page then says who and
// when, it can be undone, and a person who only reads is not offered it.
func TestIssue3336_SomebodySaysThatItIsStillRight(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id := c.page("Still right "+nonce("acc3336"), "True today.")
	done := c.does(http.StatusOK, http.MethodPost, pagesAPI+"/"+id+"/confirm", "", nil)
	if under(done, "page", "confirmed_by") != devOwnerEmail {
		t.Fatalf("after confirming: %v", done)
	}
	c.undoes(done)
	if facts := c.got(pagesAPI + "/" + id + "/facts"); facts["confirmed_by"] != nil {
		t.Errorf("after undoing it: %v", facts)
	}
	analyst := connectAs(t, devAnalystKey)
	if facts := analyst.got(pagesAPI + "/" + id + "/facts"); facts["may_edit"] != false || facts["state"] != "live" {
		t.Errorf("a person who only reads gets %v", facts)
	}
	analyst.does(http.StatusForbidden, http.MethodPost, pagesAPI+"/"+id+"/confirm", "", nil)
}

// TestIssue3336_AnEarlierVersionIsReadAndUsedAgain.
func TestIssue3336_AnEarlierVersionIsReadAndUsedAgain(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	title := "Versions " + nonce("acc3336")
	id := c.page(title, "The first text.")
	c.does(http.StatusOK, http.MethodPut, pagesAPI+"/"+id, "1", map[string]any{"title": title, "body": "The second text.", "change_summary": "Said better"})
	history := rows(t, c.got(pagesAPI+"/"+id+"/versions/list"), "versions")
	if len(history) != 2 || history[0]["current"] != true || history[0]["change_summary"] != "Said better" || history[1]["created_by"] != devOwnerEmail {
		t.Fatalf("the history: %v", history)
	}
	first := c.got(pagesAPI + "/" + id + "/versions/1")
	if first["body"] != "The first text." {
		t.Fatalf("version 1: %v", first)
	}
	c.does(http.StatusOK, http.MethodPut, pagesAPI+"/"+id, "2", map[string]any{"title": title, "body": first["body"], "change_summary": "Back to version 1"})
	if now := c.got(pagesAPI + "/" + id); now["body"] != "The first text." || number(t, now, "current_version") != 3 {
		t.Errorf("after going back: %v", now)
	}
}
