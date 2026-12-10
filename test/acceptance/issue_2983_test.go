//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2983: manage_application get describes each script part as
// the portal's Parts card does: its name, newest saved version, the version
// each environment's release pins, and what starts it (the endpoint, and the
// schedule's cron and environment). A script part that cannot be read is
// listed with its id and the reason.
//
// Wire forms: manage_application takes command and application as strings;
// manage_script handler_set takes command, name, kind, cron and timezone as
// strings, delete takes command and name, sent as literal tools/call params.

// part2983 is the script part with id in a manage_application get answer.
func part2983(t *testing.T, got map[string]any, id string) map[string]any {
	t.Helper()
	parts, _ := got["script_parts"].([]any)
	for _, p := range parts {
		if m, _ := p.(map[string]any); asString(m["id"]) == id {
			return m
		}
	}
	t.Fatalf("no script part %s in %v", id, got["script_parts"])
	return nil
}

func TestIssue2983_GetDescribesEachScriptPart(t *testing.T) {
	s := newShop2411(t)
	otherName := asString(part2983(t, s.admin.application(map[string]any{"command": "get", "application": s.name}), s.other)["name"])
	s.admin.call("manage_script", map[string]any{"command": "handler_set", "name": otherName, "kind": "schedule", "cron": "0 2 * * *", "timezone": "UTC"})

	got := s.admin.application(map[string]any{"command": "get", "application": s.name})
	api := part2983(t, got, s.api)
	if api["state"] != "ok" || asString(api["name"]) == "" || api["latest_version"] == nil {
		t.Errorf("the endpoint script's part: %v", api)
	}
	if !strings.Contains(text2892(api["pinned"]), ":1") && !strings.Contains(text2892(api["pinned"]), ":2") {
		t.Errorf("the endpoint script names no pinned version: %v", api["pinned"])
	}
	if !strings.Contains(text2892(api["handlers"]), `"kind":"endpoint"`) || !strings.Contains(text2892(api["handlers"]), s.endpoint) {
		t.Errorf("the endpoint script's handlers: %v", api["handlers"])
	}
	other := part2983(t, got, s.other)
	if raw := text2892(other["handlers"]); !strings.Contains(raw, `"kind":"schedule"`) || !strings.Contains(raw, `"cron_spec":"0 2 * * *"`) {
		t.Errorf("the scheduled script's handlers: %s", raw)
	}

	s.admin.call("manage_script", map[string]any{"command": "delete", "name": otherName})
	gone := part2983(t, s.admin.application(map[string]any{"command": "get", "application": s.name}), s.other)
	if gone["state"] == "ok" || asString(gone["reason"]) == "" {
		t.Errorf("a script part that cannot be read: %v", gone)
	}
}
