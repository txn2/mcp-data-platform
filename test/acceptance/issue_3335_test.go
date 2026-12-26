//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3335: how pages, tables and other things are connected.
//
// Wire forms: every address takes references in its query; nothing takes a
// second JSON form.

// TestIssue3335_WhatIsAroundAPageAndTheWayToIt: a page that names another one
// is drawn next to it, and leads there.
func TestIssue3335_WhatIsAroundAPageAndTheWayToIt(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3335")
	to := c.page("Target "+word, "What it is about.")
	from := c.page("Source "+word, "See [the target](mcp:knowledge_page:"+to+") for more.")
	a, b := "mcp:knowledge_page:"+from, "mcp:knowledge_page:"+to
	graph := pagesAPI + "/graph"

	around := c.got(graph + "/around?ref=" + a)
	if named(rows(t, around, "nodes"), "ref", b) == nil {
		t.Fatalf("around the page: %v", around)
	}
	edge := named(rows(t, around, "edges"), "to", b)
	if how, _ := edge["how"].([]any); edge["from"] != a || len(how) != 1 || how[0] != "text" {
		t.Errorf("the link is %v", edge)
	}
	if way := c.got(graph + "/way?from=" + b + "&to=" + a); way["found"] != true || len(rows(t, way, "nodes")) != 2 {
		t.Errorf("the way between them: %v", way)
	}
	if named(rows(t, c.got(graph+"/find?q="+word), "items"), "ref", b) == nil {
		t.Error("the page is not found by its name")
	}
	if number(t, c.got(graph+"/reach?ref="+b), "before") < 1 {
		t.Error("nothing leads to the page")
	}
}
