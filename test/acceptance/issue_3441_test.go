//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3441: the list of tools says what each may do, how it is used and why
// it is hidden, and hides several at once.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form.

const tools3441 = "/api/v1/admin/tools/"

func TestIssue3441_ToolsAreFoundHiddenTogetherAndShownAgain(t *testing.T) {
	c := connect(t)
	ids := []string{"manage_feedback", "notify"}
	t.Cleanup(func() {
		_, _ = c.based(http.MethodPost, tools3441+"bulk", "", map[string]any{"action": "show", "ids": ids})
	})
	status, done := c.based(http.MethodPost, tools3441+"bulk", "", map[string]any{"action": "hide", "ids": append([]string{"no_such_tool"}, ids...)})
	if status != http.StatusOK || len(rows(t, done, "skipped")) != 1 {
		t.Fatalf("hiding two tools and one that does not exist: %d %v", status, done)
	}
	list := c.got(tools3441 + "list?f.st=hidden&q=manage_feedback")
	items := rows(t, list, "items")
	if len(items) != 1 || items[0]["hidden"] == nil || items[0]["kind_name"] == "" || items[0]["effect"] == "" {
		t.Fatalf("the hidden tool in the list: %v", list)
	}
	found := false
	for _, rule := range rows(t, c.got(tools3441+"hidden"), "rules") {
		found = found || rule["rule"] == "manage_feedback" && rule["is_name"] == true
	}
	if !found {
		t.Error("the hidden tools do not name it")
	}
	if status, out := c.based(http.MethodPost, tools3441+"bulk", "", map[string]any{"action": "show", "ids": ids}); status != http.StatusOK || len(out["applied"].([]any)) != 2 {
		t.Fatalf("showing them again: %d %v", status, out)
	}
	if n := c.got(tools3441 + "list?f.st=hidden&q=manage_feedback")["total"]; n != float64(0) {
		t.Errorf("it is still hidden: %v", n)
	}
}

func TestIssue3441_OnlyAdministratorsReadIt(t *testing.T) {
	onlyAdministrators(t, tools3441+"list", tools3441+"hidden")
}
