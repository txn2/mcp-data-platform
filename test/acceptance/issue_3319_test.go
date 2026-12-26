//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3319: the Work list finds, filters and counts a project's work a
// page at a time, and several items are changed in one step, each by its own rule.
//
// Wire forms: GET .../work/list takes q, sort, tz and repeated f.state, f.person,
// f.due and f.epic in the query; POST .../work/bulk takes action as a string, ids as
// an array of strings and args as an object.

func TestIssue3319_TheListCountsLateAndMyOwnWork(t *testing.T) {
	w := newWork3259(t, "List")
	w.item(t, map[string]any{"title": "Order the tills", "due": "2026-01-05", "assignee": devOwnerEmail})
	w.item(t, map[string]any{"title": "Copy the keys", "text": "Four keys for the harbor door."})
	page := w.lead.got(w.path("/work/list"))
	if count3315(page, "due", "late") != 1 || count3315(page, "person", devOwnerEmail) != 1 || count3315(page, "person", "") != 1 || count3315(page, "state", "backlog") != 2 {
		t.Errorf("the numbers of the filters: %v", page["filters"])
	}
	if found := rows(t, w.lead.got(w.path("/work/list?q=harbor+door")), "items"); len(found) != 1 || found[0]["title"] != "Copy the keys" {
		t.Errorf("a search in the text: %v", found)
	}
	if status, _ := w.outside.rest(http.MethodGet, w.path("/work/list"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team: %d", status)
	}
}

func TestIssue3319_SeveralItemsAreChangedAtOnce(t *testing.T) {
	w := newWork3259(t, "Bulk")
	w.member(t, emailPeer2892, "viewer")
	ids := []string{
		asString(w.item(t, map[string]any{"title": "one"})["reference"]), asString(w.item(t, map[string]any{"title": "two"})["reference"]), w.key + "-999",
	}
	change := map[string]any{"action": "change", "ids": ids, "args": map[string]any{"due": "2027-01-15"}}
	status, out := w.lead.rest(http.MethodPost, w.path("/work/bulk"), jsonBody(t, change))
	applied, _ := out["applied"].([]any)
	skipped := asList(out["skipped"])
	if status != http.StatusOK || len(applied) != 2 || len(skipped) != 1 || skipped[0]["id"] != ids[2] || asString(skipped[0]["reason"]) == "" {
		t.Errorf("changing three, one of which is not there: %d %v", status, out)
	}
	if got := w.get(t, w.lead, ids[0]); got["due"] != "2027-01-15" {
		t.Errorf("one of them afterwards: %v", got)
	}
	if status, out := w.peer.rest(http.MethodPost, w.path("/work/bulk"), jsonBody(t, change)); status != http.StatusOK || strings.Contains(asJSON(out["applied"]), ids[0]) {
		t.Errorf("a Viewer changing them: %d %v", status, out)
	}
}
