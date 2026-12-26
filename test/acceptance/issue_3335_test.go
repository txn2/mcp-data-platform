//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3335: how pages, tables and other things are connected.
//
// Wire forms: every address takes references in its query; nothing takes a
// second JSON form.

// TestIssue3335_TwoPagesAreLinked: a page that names another one is linked with
// it in the graph, in the direction it names it.
func TestIssue3335_TwoPagesAreLinked(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3335")
	to := c.page("Target "+word, "What it is about.")
	from := c.page("Source "+word, "See [the target](mcp:knowledge_page:"+to+") for more.")
	a, b := "mcp:knowledge_page:"+from, "mcp:knowledge_page:"+to
	graph := pagesAPI + "/graph"

	all := c.got(graph + "/everything?ref=" + a)
	if named(rows(t, all, "nodes"), "ref", b) == nil {
		t.Fatal("the page it names is not in the graph")
	}
	edge := named(rows(t, all, "edges"), "to", b)
	if how, _ := edge["how"].([]any); edge["from"] != a || len(how) != 1 || how[0] != "text" {
		t.Errorf("the link is %v", edge)
	}
	if named(rows(t, c.got(graph+"/find?q="+word), "items"), "ref", b) == nil {
		t.Error("the page is not found by its name")
	}
}
