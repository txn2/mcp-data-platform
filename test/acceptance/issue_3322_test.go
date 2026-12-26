//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3322: the Timeline counts each kind for each piece of time, finds
// words in its sentences, takes several people at once, has work as a kind of its own
// and says why a run failed.
//
// Wire forms: GET .../timeline/lines, /table, /offered and /runs take their filters in
// the query, kind, what and who repeated, wrong and all_runs as true, limit and columns
// as integers.

func TestIssue3322_WorkIsAKindWithItsOwnLinesAndNumbers(t *testing.T) {
	w := newWork3259(t, "Timeline")
	w.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"due": "2027-01-15"})); status != http.StatusOK {
		t.Fatalf("the peer's change: %d %v", status, out)
	}
	lines := w.lead.got(w.path("/timeline/lines?kind=work&q=tills"))
	if len(rows(t, lines, "lines")) < 2 {
		t.Errorf("the item made and its due date: %v", lines)
	}
	peers := rows(t, w.lead.got(w.path("/timeline/lines?kind=work&who="+emailPeer2892)), "lines")
	if len(peers) != 1 || peers[0]["actor"] != emailPeer2892 || peers[0]["what"] != "due" {
		t.Errorf("one person's lines: %v", peers)
	}
	both := rows(t, w.lead.got(w.path("/timeline/lines?kind=work&who="+emailPeer2892+"&who="+devOwnerEmail)), "lines")
	if len(both) <= len(peers) {
		t.Errorf("two people at once: %v", both)
	}
	offered, table := w.lead.got(w.path("/timeline/offered")), w.lead.got(w.path("/timeline/table?kind=work&columns=6"))
	if !strings.Contains(asJSON(offered["kinds"]), `"work"`) || !strings.Contains(asJSON(offered["what"]), `"work:due"`) {
		t.Errorf("what can be chosen: %v", offered)
	}
	counted := 0
	for _, row := range rows(t, table, "rows") {
		for _, cell := range rows(t, row, "cells") {
			counted += number2588(cell["changes"])
		}
	}
	if counted != number2588(asMap(lines["sum"])["changes"]) && counted < 2 {
		t.Errorf("the table counts %d changes: %v", counted, table)
	}
	if status, _ := w.outside.rest(http.MethodGet, w.path("/timeline/lines"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team: %d", status)
	}
}

func TestIssue3322_AFailedRunSaysWhy(t *testing.T) {
	p := newProject3159(t, "Failed run")
	name, id := script3159(t, p.lead, "fails-3322", "def main():\n    \"\"\"Fails.\"\"\"\n    fail(\"the till did not answer\")\n", map[string]any{}, nil)
	p.link("automation", id)
	_, _, _ = p.lead.callRaw("run_script", map[string]any{"name": name})
	lines := rows(t, p.portal(t, p.lead, "/lines?wrong=true"), "lines")
	if len(lines) == 0 || lines[0]["wrong"] != true || number2588(asMap(lines[0]["runs"])["failed"]) != 1 {
		t.Fatalf("the day of the failed run: %v", lines)
	}
	day := asMap(lines[0]["runs"])
	runs := rows(t, p.portal(t, p.lead, "/runs?failed_first=true&automation="+id+"&from="+asString(day["day"])+"&to="+asString(day["day"])), "runs")
	if len(runs) != 1 || runs[0]["status"] != "failed" || asString(runs[0]["why"]) == "" {
		t.Errorf("the run: %v", runs)
	}
}
