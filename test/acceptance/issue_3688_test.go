//go:build integration

package acceptance

import (
	"maps"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3688: a manage_script command refuses an argument that it does
// not read, naming it and the commands that take it and never its value, and
// does nothing; handler_set reads enabled; and run_draft with environment is
// refused, saying where a draft runs. There is nothing new to see in the
// portal: its forms send only what their routes read.
//
// Wire forms: every argument is a literal tools/call param of the one form its
// schema admits: enabled, dry_run and allow_writes as booleans, environment,
// cron and name as strings, args as an object.

const source3688 = "def main():\n    \"\"\"Prints one line.\"\"\"\n    print(\"ran\")\n"

func script3688(t *testing.T, c *client, label string) string {
	t.Helper()
	name := endpointName("acc-3688-" + label)
	c.saveScript(map[string]any{"command": "create", "name": name, "source": source3688}, nil)
	t.Cleanup(func() {
		c.schedulesOff(name)
		_, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
	})
	return name
}

func refused3688(t *testing.T, c *client, args map[string]any, says ...string) {
	t.Helper()
	res, text, err := c.callRaw("manage_script", args)
	if err != nil || !res.IsError {
		t.Fatalf("manage_script %v was not refused: %v %s", args, err, text)
	}
	for _, want := range says {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal of %v does not say %q: %s", args, want, text)
		}
	}
}

func handlers3688(c *client, name string) []map[string]any {
	c.t.Helper()
	return listOf(c.call("manage_script", map[string]any{"command": "handler_list", "name": name}), "handlers")
}

func TestIssue3688_AHandlerSetOffStaysOff(t *testing.T) {
	c := connectFor(t, 4*time.Minute)
	name := script3688(t, c, "off")
	set := c.handlerSet(name, "schedule", map[string]any{"cron": "* * * * *", "enabled": false})
	if set["enabled"] != false {
		t.Fatalf("handler_set enabled=false answered %v", set)
	}
	if list := handlers3688(c, name); len(list) != 1 || list[0]["enabled"] != false {
		t.Fatalf("handler_list shows %v; want one handler, off", list)
	}
	time.Sleep(75 * time.Second)
	if runs := listOf(c.call("manage_script", map[string]any{"command": "runs", "name": name}), "runs"); len(runs) != 0 {
		t.Fatalf("a handler set off started %v", runs)
	}
}

func TestIssue3688_EnabledChangesOnlyThatSetting(t *testing.T) {
	c := connect(t)
	name := script3688(t, c, "enabled")
	id := idOf(c.handlerSet(name, "schedule", map[string]any{"cron": "0 4 * * *", "timezone": "America/Los_Angeles"}))
	read := func() map[string]any {
		return c.call("manage_script", map[string]any{"command": "handler_get", "handler": id})
	}
	before := read()
	if before["enabled"] != true {
		t.Fatalf("a new handler that says nothing of enabled is %v; want on", before["enabled"])
	}
	c.handlerSet(name, "schedule", map[string]any{"handler": id, "enabled": false})
	after := read()
	if after["enabled"] != false || after["cron"] != before["cron"] || after["timezone"] != before["timezone"] {
		t.Fatalf("handler_set with enabled alone changed the handler from %v to %v", before, after)
	}
	c.handlerSet(name, "schedule", map[string]any{"handler": id, "cron": "0 5 * * *", "timezone": "America/Los_Angeles"})
	if kept := read(); kept["enabled"] != false || kept["cron"] != "0 5 * * *" {
		t.Fatalf("a set without enabled gave %v; want the new cadence, still off", kept)
	}
}

func TestIssue3688_AnArgumentOfAnotherCommandIsRefusedAndNothingIsDone(t *testing.T) {
	c := connect(t)
	name := script3688(t, c, "refused")
	refused3688(t, c, map[string]any{"command": "handler_set", "name": name, "kind": "schedule", "cron": "0 4 * * *", "dry_run": true},
		"handler_set does not take dry_run", "patch", "Nothing was done")
	if list := handlers3688(c, name); len(list) != 0 {
		t.Fatalf("a refused handler_set left %v", list)
	}
	secret := "acc-3688-value-never-said"
	res, text, err := c.callRaw("manage_script", map[string]any{"command": "delete", "name": name, "note": secret})
	if err != nil || !res.IsError || strings.Contains(text, secret) || !strings.Contains(text, "delete does not take note") {
		t.Fatalf("delete with note answered %v %s", err, text)
	}
}

func TestIssue3688_ADraftInAnEnvironmentIsRefused(t *testing.T) {
	c := connect(t)
	name := script3688(t, c, "draft")
	for _, extra := range []map[string]any{{}, {"allow_writes": true}} {
		args := map[string]any{"command": "run_draft", "name": name, "environment": "prod"}
		maps.Copy(args, extra)
		refused3688(t, c, args, "run_draft does not take environment", "first environment")
	}
	if runs := listOf(c.call("manage_script", map[string]any{"command": "runs", "name": name}), "runs"); len(runs) != 0 {
		t.Fatalf("a refused draft left %v", runs)
	}
	c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "args": map[string]any{}, "timeout_seconds": 30})
}
