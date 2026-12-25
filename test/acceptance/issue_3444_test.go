//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3444: Visibility says which persona may use a tool, by which rule, and
// which rule hides it with which other tools.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form.

func TestIssue3444_AToolSaysWhoMayUseItAndWhatHidesIt(t *testing.T) {
	c := connect(t)
	const deny = "/api/v1/admin/config/entries/tools.deny"
	before := c.got("/api/v1/admin/tools/hidden")
	version, _ := before["version"].(string)
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, deny, http.NoBody) })
	if status, out := c.based(http.MethodPut, deny, version, map[string]any{"value": `["memory_*"]`}); status != http.StatusOK {
		t.Fatalf("hiding by a rule: %d %v", status, out)
	}
	page := c.got("/api/v1/admin/tools/memory_capture/page")
	hidden, _ := page["hidden"].(map[string]any)
	if hidden["rule"] != "memory_*" || len(rows(t, page, "also_hidden")) == 0 {
		t.Errorf("what hides the tool: %v, %v", hidden, page["also_hidden"])
	}
	for _, a := range rows(t, page, "access") {
		if a["may"] == true && a["rule"] == nil {
			t.Errorf("no rule says why %v may use it", a["persona"])
		}
	}
	_, out := c.based(http.MethodPost, "/api/v1/admin/tools/bulk", "", map[string]any{"action": "show", "ids": []string{"memory_capture"}})
	if len(rows(t, out, "skipped")) != 1 {
		t.Errorf("one tool of a rule cannot be shown alone: %v", out)
	}
}
