//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3489: a secret's parts change one at a time and can be taken back, a
// new value is never shown again, and one that bot checks need serves everybody.
//
// Wire forms: PATCH /api/v1/admin/secrets/{name} takes arrays of strings and strings,
// PUT .../{name}/value a string value; both carry If-Match.

func TestIssue3489_PartsChangeAndTheValueIsNeverShown(t *testing.T) {
	const first, second = "acceptance-value-3489-a", "acceptance-value-3489-b"
	admin := connect(t)
	path := secrets3488 + "/" + secret3488(t, admin, map[string]any{"value": first, "allow_connections": []string{"acc-3489"}})
	opened := admin.got(path + "/details")
	status, limited := admin.based(http.MethodPatch, path, asString(opened["version"]), map[string]any{"allow_personas": []string{"inventory-analyst"}, "value_ends_on": "2099-01-31"})
	if status != http.StatusOK || limited["value_ends_on"] != "2099-01-31" || !strings.Contains(asJSON(limited["allow_personas"]), "inventory-analyst") {
		t.Fatalf("limiting it: %d %s", status, asJSON(limited))
	}
	if status, _ := admin.based(http.MethodPatch, path, asString(opened["version"]), map[string]any{"description": "late"}); status != http.StatusConflict {
		t.Errorf("a change from the page opened before: %d", status)
	}
	if status, out := undo3479(admin, limited); status >= http.StatusBadRequest {
		t.Errorf("undo: %d %v", status, out)
	}
	if after := admin.got(path + "/details"); len(asList3489(after["allow_personas"])) != 0 || after["value_ends_on"] != nil {
		t.Errorf("after undo: %s", asJSON(after))
	}
	status, entered := admin.based(http.MethodPut, path+"/value", "", map[string]any{"value": second})
	if status != http.StatusOK || asString(entered["value_set_at"]) == "" {
		t.Fatalf("a new value: %d", status)
	}
	for _, answer := range []map[string]any{opened, limited, entered, admin.got(path), admin.got(path + "/details"), admin.got("/api/v1/admin/audit/events?per_page=50")} {
		if text := asJSON(answer); strings.Contains(text, first) || strings.Contains(text, second) {
			t.Error("an answer holds a value")
		}
	}
	status, both := admin.based(http.MethodPatch, path, "", map[string]any{"allow_connections": []string{"bot_check"}, "allow_personas": []string{"inventory-analyst"}})
	if status != http.StatusBadRequest {
		t.Errorf("limited and needed for every visitor: %d %v", status, both)
	}
	if out := admin.got(secrets3488 + "/name-available?name=Upper"); out["available"] != false {
		t.Errorf("a name in capitals: %v", out)
	}
	onlyAdministrators(t, path+"/details", secrets3488+"/name-available?name=x")
}

func asList3489(v any) []any {
	list, _ := v.([]any)
	return list
}
