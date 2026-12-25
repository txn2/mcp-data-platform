//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Acceptance for #3553: the Change Log records what its page says it does: the
// description, the agent instructions, the hidden tools, tool descriptions and,
// since #3563, Settings, connections and personas, whose entries are held by
// issue_3563_test.go. The sentence is the vitest case of
// ui/src/pages/changelog/ChangeLogPage.test.tsx.
//
// Wire forms: PUT /api/v1/admin/config/entries/{key} takes a JSON object of
// value, a string; PUT /api/v1/admin/settings/embed-hosts takes hosts, an
// array; POST /api/v1/admin/personas takes its JSON object; GET
// /api/v1/admin/config/changelog takes limit in the query.

func TestIssue3553_TheChangeLogRecordsWhatItSaysItDoes(t *testing.T) {
	c := connect(t)
	start := time.Now().Add(-time.Second)
	newest := func() []map[string]any {
		t.Helper()
		status, out := c.rest(http.MethodGet, "/api/v1/admin/config/changelog?limit=50", http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("reading the Change Log: %d %v", status, out)
		}
		return listOf(out, "entries")
	}
	const tool = "tool.list_connections.description"
	entry := "/api/v1/admin/config/entries/" + tool
	held, before := c.rest(http.MethodGet, entry, http.NoBody)
	t.Cleanup(func() {
		if held == http.StatusOK {
			_, _ = c.rest(http.MethodPut, entry, jsonBody(t, map[string]any{"value": before["value"]}))
			return
		}
		_, _ = c.rest(http.MethodDelete, entry, http.NoBody)
	})
	mark := "Acceptance 3553 " + unique1579()
	if status, out := c.rest(http.MethodPut, entry, jsonBody(t, map[string]any{"value": mark})); !succeeded(status) {
		t.Fatalf("changing a tool's description: %d %v", status, out)
	}
	recorded := false
	for _, e := range newest() {
		recorded = recorded || (e["key"] == tool && e["value"] == mark && asString(e["changed_by"]) != "")
	}
	if !recorded {
		t.Fatalf("a tool's description changed and the Change Log does not say so: %v", newest())
	}

	// A setting saved as it stands, and a persona made: both are recorded, and
	// nothing the page does not name is.
	const hosts = "/api/v1/admin/settings/embed-hosts"
	_, embeds := c.rest(http.MethodGet, hosts, http.NoBody)
	if status, out := c.rest(http.MethodPut, hosts, jsonBody(t, map[string]any{"hosts": embeds["hosts"]})); status != http.StatusOK {
		t.Fatalf("saving a setting: %d %v", status, out)
	}
	name := "acc-3553-" + unique1579()
	if status, out := c.rest(http.MethodPost, "/api/v1/admin/personas", jsonBody(t, map[string]any{
		"name": name, "display_name": "Acceptance 3553", "roles": []string{name}, "allow_tools": []string{"search"},
	})); !succeeded(status) {
		t.Fatalf("creating a persona: %d %v", status, out)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/admin/personas/"+name, http.NoBody) })
	seen := map[string]bool{}
	for _, e := range newest() {
		if at, err := time.Parse(time.RFC3339, asString(e["changed_at"])); err != nil || at.Before(start) {
			continue // the dev stack's seeded rows, which no write made
		}
		kind, key := asString(e["kind"]), asString(e["key"])
		seen[kind+" "+key] = true
		switch {
		case kind == "setting", kind == "connection", kind == "persona":
		case key == "server.description", key == "server.agent_instructions", key == "tools.deny":
		case len(key) > len("tool..description") && key[:5] == "tool.":
		default:
			t.Errorf("the Change Log records %q, which its page says it does not", key)
		}
	}
	if !seen["setting portal_embeds"] || !seen["persona "+name] {
		t.Errorf("a setting and a persona were saved and the Change Log has %v", seen)
	}
}
