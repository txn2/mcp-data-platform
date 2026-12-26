//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3345: one glossary term.
//
// Wire forms: the term is changed with strings and put on tables with an array
// of references; no parameter admits a second form.

// TestIssue3345_ARenamedTermStaysWhereItWas: it keeps its description and its
// old name leads to it, two people who save notice each other, and it is put on
// a table and taken off.
func TestIssue3345_ARenamedTermStaysWhereItWas(t *testing.T) {
	c, peer, word := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), nonce("acc3345")
	term := c.defined("glossary_term", "Sale "+word, map[string]any{"description": "What was paid."})
	before := c.definition(term)
	base := map[string]any{"name": under(before, "versions", "name", "version"), "description": under(before, "versions", "description", "version")}
	if base["name"] == nil {
		base["name"] = "0"
	}
	renamed := c.does(http.StatusOK, http.MethodPut, catalogAPI+"/definition", "", map[string]any{"reference": term, "name": "Paid sale " + word, "versions": base})
	if renamed["name"] != "Paid sale "+word || under(renamed, "versions", "name") == nil {
		t.Fatalf("after renaming: %v", renamed)
	}
	if stale := peer.does(http.StatusConflict, http.MethodPut, catalogAPI+"/definition", "", map[string]any{"reference": term, "name": "Sold " + word, "versions": base}); stale["changed_by"] != devOwnerEmail {
		t.Errorf("the refusal does not say who renamed it: %v", stale)
	}
	if old := c.definition(asString(before["reference"])); under(old, "aspects", "description") != "What was paid." {
		t.Errorf("under its old address: %v", old)
	}
	onUse(t, c, term)
	deletedAndBack(t, c, term)
}
