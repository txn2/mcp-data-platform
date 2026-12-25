//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3466: an enrichment rule only reads, is tried before it is
// saved, and says when its tool is gone.
//
// Wire forms: the rule routes take one JSON object; the sample's response is
// sent as an object and as a list, the two forms a tool answers.

func TestIssue3466_ARuleOnlyReads(t *testing.T) {
	c := connect(t)
	name, _ := mcpConnection2649(t, c)
	path := "/api/v1/admin/gateway/connections/" + name + "/enrichment-rules"
	rule := func(sql string) map[string]any {
		return map[string]any{
			"tool_name": "echo", "name": "Order total", "enabled": true, "description": "Acceptance #3466.",
			"enrich_action":  map[string]any{"source": "trino", "operation": "query", "parameters": map[string]any{"connection": "acme-costed", "sql_template": sql}},
			"merge_strategy": map[string]any{"kind": "path", "path": "total"},
		}
	}
	for _, sql := range []string{"DROP TABLE memory.default.acc3466", "CREATE TABLE memory.default.acc3466 (a int)"} {
		if status, out := c.rest(http.MethodPost, path, jsonBody(t, rule(sql))); status != http.StatusBadRequest {
			t.Errorf("%s is saved: %d %v", sql, status, out)
		}
		if status, out := c.rest(http.MethodPost, path+"/test", jsonBody(t, map[string]any{"rule": rule(sql), "response": map[string]any{}})); status != http.StatusBadRequest {
			t.Errorf("%s is tried: %d %v", sql, status, out)
		}
	}
	for form, response := range map[string]any{"an object": map[string]any{"id": 7}, "a list": []any{1, 2}} {
		status, out := c.rest(http.MethodPost, path+"/test", jsonBody(t, map[string]any{"rule": rule("SELECT 42 AS total"), "response": response}))
		if status != http.StatusOK || out["applies"] != true || out["error"] != nil && out["error"] != "" {
			t.Errorf("trying it on %s: %d %v", form, status, out)
		}
	}
	recorded(t, "enrichment_rule_try", name, "")
	if status, out := c.rest(http.MethodGet, path, http.NoBody); status != http.StatusOK || out["id"] != nil {
		t.Errorf("a try stored a rule: %d %v", status, out)
	}

	status, saved := c.rest(http.MethodPost, path, jsonBody(t, rule("SELECT 42 AS total")))
	if status != http.StatusCreated {
		t.Fatalf("saving: %d %v", status, saved)
	}
	id, _ := saved["id"].(string)
	version, _ := saved["version"].(string)
	if status, out := c.based(http.MethodPut, path+"/"+id, version, rule("SELECT 43 AS total")); status != http.StatusOK {
		t.Errorf("changing it: %d %v", status, out)
	}
	if status, out := c.based(http.MethodPut, path+"/"+id, version, rule("SELECT 44 AS total")); status != http.StatusConflict {
		t.Errorf("a change made from an old version: %d %v", status, out)
	}
	gone := rule("SELECT 1")
	gone["tool_name"] = "tool_of_acc3466"
	if status, out := c.rest(http.MethodPost, path, jsonBody(t, gone)); status != http.StatusCreated || out["tool_missing"] != true {
		t.Errorf("a rule for a tool the server does not have: %d %v", status, out)
	}
}
