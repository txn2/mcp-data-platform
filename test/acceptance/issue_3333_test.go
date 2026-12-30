//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3333: one search over everything the platform knows, as the Knowledge
// search page asks it.
//
// Wire forms: the search is an address with q and kind; nothing takes a second
// JSON form.

// TestIssue3333_AResultSaysWhatItIsAndWhereItLeads: a page is found by a word
// of its title, with its name, who changed it and the address it opens at, and
// a kind can be asked for alone.
func TestIssue3333_AResultSaysWhatItIsAndWhereItLeads(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3333")
	id := c.page("Counting "+word, "A sale counts when it is paid.")
	out := c.got("/api/v1/portal/search/results?q=" + word)
	found := named(rows(t, out, "items"), "id", id)
	if found == nil || found["kind"] != "page" || found["name"] != "Counting "+word || found["by"] != devOwnerEmail || found["path"] == "" {
		t.Fatalf("the page is found as %v in %v", found, out)
	}
	if words, _ := found["words"].([]any); len(words) != 1 || words[0] != word {
		t.Errorf("the words to mark are %v", found["words"])
	}
	if kind := named(rows(t, out, "kinds"), "kind", "page"); kind == nil || number(t, kind, "matched") < 1 {
		t.Errorf("the number for pages is %v", kind)
	}
	for _, r := range rows(t, c.got("/api/v1/portal/search/results?kind=table&q="+word), "items") {
		if asMap(r)["kind"] != "table" {
			t.Errorf("only tables were asked for: %v", r)
		}
	}
	if rows(t, c.got("/api/v1/portal/search/kinds"), "kinds") == nil {
		t.Error("the start page has no kinds to look through")
	}
}

// TestIssue3333_AnotherPersonsInsightIsNeitherShownNorCounted.
func TestIssue3333_AnotherPersonsInsightIsNeitherShownNorCounted(t *testing.T) {
	owner, word := connectAs(t, devOwnerAPIKey), nonce("acc3333")
	id := capture3022(t, owner, "Acceptance 3333: "+word+" is private to its finder.")
	if named(rows(t, owner.got("/api/v1/portal/search/results?q="+word), "items"), "id", id) == nil {
		t.Error("the finder does not find it")
	}
	out := connectAs(t, devPeerAPIKey).got("/api/v1/portal/search/results?q=" + word)
	if named(rows(t, out, "items"), "id", id) != nil || number(t, out, "hidden") != 0 {
		t.Errorf("another person learns of it: %v", out)
	}
}

// TestIssue3333_TooShortASearchSaysSo.
func TestIssue3333_TooShortASearchSaysSo(t *testing.T) {
	says(t, connectAs(t, devOwnerAPIKey).does(http.StatusBadRequest, http.MethodGet, "/api/v1/portal/search/results?q=a", "", nil), "Enter at least 2 characters.")
}
