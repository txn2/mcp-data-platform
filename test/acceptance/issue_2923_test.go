//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Issue #2923: the Platform feedback list says how many posts of a kind have
// each status and every tool they name, whatever page or filter is asked for,
// so the page can open on what is open and offer the rest.
//
// Wire forms: manage_feedback's action, trying_to, blocked_by and tool are
// strings, sent in that one form; the list's kind, status, tool, delivery,
// limit and offset are query strings; the status route takes a JSON object
// whose status and release are strings. No parameter touched admits a second
// form.

// issue2923List reads the list and its facets.
func issue2923List(t *testing.T, c *client, query string) (posts []any, facets map[string]any) {
	t.Helper()
	status, got := c.rest(http.MethodGet, issue2885Posts+"?kind=blocked&"+query, nil)
	if status != http.StatusOK {
		t.Fatalf("the list answered %d: %v", status, got)
	}
	posts, _ = got["posts"].([]any)
	facets, ok := got["facets"].(map[string]any)
	if !ok {
		t.Fatalf("the list has no facets: %v", got)
	}
	return posts, facets
}

// TestIssue2923_TheListCountsStatusesAndNamesEveryTool: two posts naming two
// tools; a page of one, narrowed to one tool, still names both; marking a post
// shipped moves it from the open count and list to the shipped ones.
func TestIssue2923_TheListCountsStatusesAndNamesEveryTool(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	var ids []string
	issue2820Forget(t, &ids)
	stamp := fmt.Sprintf("acc2923n%d", time.Now().UnixNano())
	subjects := []string{"convert a spreadsheet of invoices", "subscribe an outside calendar to holidays"}
	tools := []string{stamp + "_a", stamp + "_b"}
	for i, tool := range tools {
		res, text, err := c.callRaw("manage_feedback", map[string]any{
			"action": "report", "tool": tool,
			"trying_to": stamp + " " + subjects[i], "blocked_by": tool + " takes no such input",
		})
		if err != nil || res.IsError {
			t.Fatalf("the report was refused: %v %s", err, text)
		}
		posts, _ := issue2923List(t, c, "tool="+tool)
		if len(posts) != 1 {
			t.Fatalf("the list holds %d posts of %s", len(posts), tool)
		}
		id, _ := posts[0].(map[string]any)["id"].(string)
		ids = append(ids, id)
	}

	_, facets := issue2923List(t, c, "status=open&limit=1&tool="+tools[0])
	named, _ := facets["tools"].([]any)
	for _, tool := range tools {
		if !slices.Contains(named, any(tool)) {
			t.Errorf("a page of one post names %v, want %s among them", named, tool)
		}
	}
	open, _ := facets["open"].(float64)
	done, _ := facets["done"].(float64)
	if code := c.restJSON(http.MethodPut, issue2885Posts+"/"+ids[0]+"/status", map[string]any{"status": "done", "release": "v1.176.0"}); code != http.StatusOK { // the report as stored (#3109)
		t.Fatalf("marking a post shipped answered %d", code)
	}
	posts, facets := issue2923List(t, c, "status=open&tool="+tools[0])
	if len(posts) != 0 {
		t.Errorf("a shipped post is still listed as open: %v", posts)
	}
	if facets["open"] != open-1 || facets["done"] != done+1 {
		t.Errorf("after one post shipped, open went %v to %v and done %v to %v", open, facets["open"], done, facets["done"])
	}
	posts, _ = issue2923List(t, c, "delivery=failed")
	if strings.Contains(asJSON(posts), stamp) {
		t.Error("a post sent nowhere is listed as a failed delivery")
	}
}
