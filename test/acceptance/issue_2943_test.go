//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2943: handler_set takes a schedule's or webhook's
// environment, and its answer says which version runs there.
//
// Wire forms: manage_script handler_set takes name, kind, cron, endpoint and
// environment as JSON strings, one form each.

func TestIssue2943_HandlerSetTakesTheEnvironmentAndNamesTheVersion(t *testing.T) {
	a := newApp2696(t)
	// Version 1 is released and promoted to prod, the last environment, which
	// runs a part only once a release holds it (#3244); version 2 is then
	// released to dev alone.
	a.admin.application(map[string]any{"command": "release", "application": a.name})
	a.admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	a.edit2696(t, 2)
	a.admin.application(map[string]any{"command": "release", "application": a.name})
	set := func(args map[string]any) (map[string]any, string) {
		t.Helper()
		args["command"], args["name"] = "handler_set", a.endpoint
		res, text, err := a.admin.callRaw("manage_script", args)
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			return nil, text
		}
		return a.admin.parse(text), text
	}
	t.Cleanup(func() { a.admin.schedulesOff(a.endpoint) })
	dev, text := set(map[string]any{"kind": "schedule", "cron": "0 4 * * *", "environment": "dev"})
	if dev == nil || dev["environment"] != "dev" || !strings.Contains(text, "It runs version 2 in environment dev.") {
		t.Fatalf("a schedule in dev: %s", text)
	}
	prod, text := set(map[string]any{"kind": "schedule", "cron": "0 5 * * *", "environment": "prod"})
	if prod == nil || prod["environment"] != "prod" || !strings.Contains(text, "It runs version 1 in environment prod.") {
		t.Errorf("a schedule in prod: %s", text)
	}
	if out, text := set(map[string]any{"kind": "schedule", "cron": "0 6 * * *", "environment": "qa"}); out != nil || !strings.Contains(text, `"qa"`) {
		t.Errorf("an environment the application lacks: %s", text)
	}
	if out, text := set(map[string]any{"kind": "endpoint", "endpoint": a.endpoint, "environment": "dev"}); out != nil || !strings.Contains(text, "takes no environment") {
		t.Errorf("an endpoint handler with an environment: %s", text)
	}
}
