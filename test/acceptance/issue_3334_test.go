//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3334: the list of knowledge pages and its Trash.
//
// Wire forms: the lists are addresses with filters; a page is written with
// strings and an array of strings. No parameter admits a second form.

// TestIssue3334_ThePagesAreFilteredSortedAndSearched: a tag narrows the list,
// the order can be turned around, and one page knows its neighbors in it.
func TestIssue3334_ThePagesAreFilteredSortedAndSearched(t *testing.T) {
	c, tag := connectAs(t, devOwnerAPIKey), nonce("acc3334")
	a, b := c.page("Alpha "+tag, "First.", tag), c.page("Beta "+tag, "Second.", tag)
	list := pagesAPI + "/list?sort=title&f.tag=" + tag
	items := rows(t, c.got(list), "items")
	if len(items) != 2 || items[0]["id"] != a || items[1]["id"] != b || items[0]["updated_by"] != devOwnerEmail {
		t.Fatalf("the pages with the tag: %v", items)
	}
	if items = rows(t, c.got(pagesAPI+"/list?sort=-title&f.tag="+tag), "items"); items[0]["id"] != b {
		t.Errorf("turned around the first is %v", items[0])
	}
	place := c.got(pagesAPI + "/" + b + "/place?sort=title&f.tag=" + tag)
	if place["previous"] != a || number(t, place, "position") != 2 || number(t, place, "total") != 2 {
		t.Errorf("the place in the list is %v", place)
	}
	says(t, c.does(http.StatusBadRequest, http.MethodGet, pagesAPI+"/list?sort=nothing", "", nil), `no order "nothing": use changed_by, created, from, open_feedback, title, updated`)
}

// TestIssue3334_ADeletedPageComesBackFromTrash, and only people who write
// knowledge see Trash.
func TestIssue3334_ADeletedPageComesBackFromTrash(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3334")
	id := c.page("Trash "+word, "To be deleted.")
	c.does(http.StatusNoContent, http.MethodDelete, pagesAPI+"/"+id, "", nil)
	row := named(rows(t, c.got(pagesAPI+"/trash/list?q="+word), "items"), "id", id)
	if row == nil || row["may_restore"] != true {
		t.Fatalf("the page in Trash: %v", row)
	}
	back := c.does(http.StatusOK, http.MethodPost, pagesAPI+"/"+id+"/restore", "", nil)
	if under(back, "page", "state") != "live" {
		t.Errorf("after bringing it back: %v", back)
	}
	connectAs(t, devAnalystKey).does(http.StatusForbidden, http.MethodGet, pagesAPI+"/trash/list", "", nil)
}
