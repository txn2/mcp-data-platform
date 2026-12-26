//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Issue #3618: the Graph tab opens on the whole network, with nothing to choose
// first. One answer has every item and every link; the page finds items in it,
// so the picker asks the server nothing.
//
// Wire forms: the address takes a reference in its query; nothing takes a
// second JSON form.

// graphWithin is how long the whole network may take on the test stack.
const graphWithin = 2 * time.Second

// TestIssue3618_TheWholeNetworkInOneAnswer: a page linked with nothing and two
// linked pages are all there, and a link goes from the page that names the other.
func TestIssue3618_TheWholeNetworkInOneAnswer(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3618")
	to := "mcp:knowledge_page:" + c.page("Target "+word, "What it is about.")
	from := "mcp:knowledge_page:" + c.page("Source "+word, "See [the target]("+to+") for more.")
	alone := "mcp:knowledge_page:" + c.page("Alone "+word, "No link here.")

	start := time.Now()
	all := c.got(pagesAPI + "/graph/everything")
	if took := time.Since(start); took > graphWithin {
		t.Errorf("the network took %s", took)
	}
	nodes, edges := rows(t, all, "nodes"), rows(t, all, "edges")
	there := map[any]bool{}
	for _, n := range nodes {
		there[n["ref"]] = true
	}
	for _, ref := range []string{to, from, alone} {
		if !there[ref] {
			t.Errorf("%s is not in the network", ref)
		}
	}
	linked := 0
	for _, e := range edges {
		if e["from"] == alone || e["to"] == alone {
			t.Errorf("the page without links has %v", e)
		}
		if e["from"] == from && e["to"] == to {
			linked++
		}
		if !there[e["from"]] || !there[e["to"]] {
			t.Errorf("%v leads to an item that is not in the answer", e)
		}
	}
	if linked != 1 {
		t.Errorf("the link between the two pages is there %d times", linked)
	}
}

// TestIssue3618_AnItemThatWasAskedFor: the address of one item opens it also
// when nothing is linked with it, and says when there is none.
func TestIssue3618_AnItemThatWasAskedFor(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	alone := "mcp:knowledge_page:" + c.page("Alone "+nonce("acc3618"), "No link here.")
	if first := rows(t, c.got(pagesAPI+"/graph/everything?ref="+alone), "nodes")[0]; first["ref"] != alone {
		t.Errorf("the item asked for is not first: %v", first)
	}
	for ref, want := range map[string]int{"mcp:knowledge_page:kp_none": http.StatusNotFound, "kp_none": http.StatusBadRequest} {
		if status, _ := c.rest(http.MethodGet, pagesAPI+"/graph/everything?ref="+ref, http.NoBody); status != want {
			t.Errorf("%s: %d, want %d", ref, status, want)
		}
	}
}
