//go:build integration

package acceptance

import (
	"fmt"
	"testing"
	"time"
)

// Issue #3499: what agents propose is a list of its own, found by what would
// be better.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3499_AProposalIsFoundByItsBenefit(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	var ids []string
	issue2820Forget(t, &ids)
	word := fmt.Sprintf("acc3499w%d", time.Now().UnixNano())
	out := c.call("manage_feedback", map[string]any{
		"action": "report", "kind": "improvement", "observed": word + " three calls for each page", "proposal": "Take a list of pages",
		"benefit": "One call for " + word, "benefit_kind": "fewer_calls", "tool": "fetch", "calls": []string{"mcp:call:acc3499"},
	})
	ids = append(ids, fmt.Sprint(out["id"]))
	list := c.got("/api/v1/admin/platform-feedback/posts/list?f.kind=improvement&f.bk=fewer_calls&sort=-last&q=" + word)
	items := rows(t, list, "items")
	if len(items) != 1 || items[0]["proposal"] != "Take a list of pages" || items[0]["tool"] != "fetch" {
		t.Fatalf("the proposal in the list: %v", list)
	}
	filters, _ := list["filters"].(map[string]any)
	if kinds := rows(t, filters, "bk"); len(kinds) != 1 || kinds[0]["label"] != "Fewer calls" {
		t.Errorf("the benefit is called %v", kinds)
	}
}
