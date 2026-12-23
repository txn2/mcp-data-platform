//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3551: the three links on a tool's page open the tool's own
// events, the personas whose rules decide about it, and the enrichment rules
// of its connection. Following each link to the page it opens is the vitest
// cases of ui/src/pages/tools/toolLinks.test.tsx; these criteria hold the
// routes those pages ask to answering for that tool alone.
//
// Wire forms: GET /api/v1/admin/audit/events takes tool_name and per_page in
// the query; POST /api/v1/admin/personas/{name}/test-access takes a JSON
// object of tool_name, a string.

// TestIssue3551_EventsFilteredToAToolHoldNoOther: the list the link opens.
func TestIssue3551_EventsFilteredToAToolHoldNoOther(t *testing.T) {
	c := connect(t)
	c.call("list_connections", map[string]any{})
	pollUntil(t, "an event of the tool", channelWait, func() (bool, string) {
		status, out := c.rest(http.MethodGet, "/api/v1/admin/audit/events?tool_name=list_connections&per_page=50", http.NoBody)
		events := listOf(out, "data")
		for _, e := range events {
			if e["tool_name"] != "list_connections" {
				t.Fatalf("the tool's events hold one of %v", e["tool_name"])
			}
		}
		return status == http.StatusOK && len(events) > 0, asJSON(out)
	})
}

// TestIssue3551_APersonaSaysWhetherARuleOfItsDecides: a persona whose rules
// name the tool answers the rule, and one with none answers that the default
// did, which is what the personas list is narrowed by.
func TestIssue3551_APersonaSaysWhetherARuleOfItsDecides(t *testing.T) {
	c := connect(t)
	name := "acc-3551-" + unique1579()
	status, out := c.rest(http.MethodPost, "/api/v1/admin/personas", jsonBody(t, map[string]any{
		"name": name, "display_name": "Acceptance 3551", "roles": []string{name},
		"allow_tools": []string{"trino_*"}, "deny_tools": []string{"trino_execute"},
	}))
	if !succeeded(status) {
		t.Fatalf("creating the persona: %d %v", status, out)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/admin/personas/"+name, http.NoBody) })
	for tool, want := range map[string]string{"trino_query": "allow", "trino_execute": "deny", "s3_list": "default"} {
		pollUntil(t, "the decision on "+tool, channelWait, func() (bool, string) {
			status, out := c.rest(http.MethodPost, "/api/v1/admin/personas/"+name+"/test-access", jsonBody(t, map[string]any{"tool_name": tool}))
			return status == http.StatusOK && out["source"] == want, asJSON(out)
		})
	}
}
