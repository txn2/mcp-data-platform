//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3223: a schedule that would fire in the same minutes as one
// the script holds, in the same timezone and environment with the same
// arguments, is refused naming that one, however its cadence is written:
// when it is added, when another is edited or moved into it, and in the
// portal. An import matches the schedule held instead of adding a second. A
// schedule keeps the expression it was given, and repeats saved before this
// are left alone.
//
// Wire forms: manage_script handler_set takes name, kind, handler, cron,
// timezone and environment as JSON strings and args as a JSON object;
// handler_environment takes handler and environment as JSON strings. The
// portal's routes take the same fields in a JSON body.

// spellings3223 are ways to write @daily.
var spellings3223 = []string{"0 0 * * *", "0 0 */1 * *", "0 0 * * 0-6"}

// source3223 is a script with one optional argument.
const source3223 = `def main():
    """Hands back its region."""
    platform.result(run.params["region"])
`

// script3223 saves the script and answers its name and id.
func script3223(t *testing.T, c *client) (name, id string) {
	t.Helper()
	name = "acc-3223-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3223: a scheduled script.",
		"source": source3223, "params": []any{map[string]any{"name": "region", "type": "string", "default": "all", "description": "The region."}},
	}, nil)
	t.Cleanup(func() {
		for _, h := range c.handlersOf(name, "schedule", "") {
			_, _, _ = c.callRaw("manage_script", map[string]any{"command": "handler_delete", "handler": idOf(h)})
		}
		_, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
	})
	return name, scriptIDOf1579(t, c, name)
}

// refusal3223 is what a repeat of the schedule held is answered with.
func refusal3223(held map[string]any, where string) string {
	return "the script already runs on this schedule: handler " + idOf(held) + ", " + asString(held["cron"]) + " in " + asString(held["timezone"]) + ", " + where +
		". A second one would run it twice each time"
}

// TestIssue3223_ARepeatWrittenAnotherWayIsRefused: with @daily held, each other
// way to write it is refused naming the handler and its expression, by the
// tool and by the portal; a cadence that fires at other times, the same one
// with other arguments or in another timezone is another schedule, kept as it
// was written.
func TestIssue3223_ARepeatWrittenAnotherWayIsRefused(t *testing.T) {
	c := connect(t)
	name, id := script3223(t, c)
	held := c.handlerSet(name, "schedule", map[string]any{"cron": "@daily", "timezone": "Europe/Berlin"})
	want := refusal3223(held, "no environment")
	route := "/api/v1/portal/scripts/" + id + "/handlers"
	for _, cron := range spellings3223 {
		if out, text := c.handlerSetRaw(name, "schedule", map[string]any{"cron": cron, "timezone": "Europe/Berlin"}); out != nil || !strings.Contains(text, want) {
			t.Errorf("%s beside @daily: %v %s; want %q", cron, out, text, want)
		}
		status, body := c.rest(http.MethodPost, route, jsonBody(t, map[string]any{"kind": "schedule", "cron": cron, "timezone": "Europe/Berlin", "args": map[string]any{}}))
		if status != http.StatusBadRequest || !strings.Contains(asString(body["detail"]), want) {
			t.Errorf("the portal, %s beside @daily: %d %v; want %q", cron, status, body, want)
		}
	}
	if n := len(c.handlersOf(name, "schedule", "")); n != 1 {
		t.Fatalf("the script holds %d schedules after the refusals, want 1", n)
	}
	for _, other := range []map[string]any{
		{"cron": "0 0 * * 1-5", "timezone": "Europe/Berlin"},
		{"cron": "0 1 * * *", "timezone": "Europe/Berlin"},
		{"cron": "0 0 */1 * *", "timezone": "UTC"},
		{"cron": "0 0 * * 0-6", "timezone": "Europe/Berlin", "args": map[string]any{"region": "west"}},
	} {
		if got := c.handlerSet(name, "schedule", other); got["cron"] != other["cron"] {
			t.Errorf("a schedule given %v is stored as %v", other["cron"], got["cron"])
		}
	}
}

// TestIssue3223_AnEditIntoAnothersCadenceIsRefused: the edited schedule keeps
// the cadence it had, by the tool and by the portal.
func TestIssue3223_AnEditIntoAnothersCadenceIsRefused(t *testing.T) {
	c := connect(t)
	name, _ := script3223(t, c)
	held := c.handlerSet(name, "schedule", map[string]any{"cron": "@daily", "timezone": "Europe/Berlin"})
	weekdays := c.handlerSet(name, "schedule", map[string]any{"cron": "0 6 * * 1-5", "timezone": "Europe/Berlin"})
	want := refusal3223(held, "no environment")
	for _, cron := range spellings3223 {
		out, text := c.handlerSetRaw(name, "schedule", map[string]any{"handler": idOf(weekdays), "cron": cron, "timezone": "Europe/Berlin"})
		if out != nil || !strings.Contains(text, want) {
			t.Errorf("editing into %s: %v %s; want %q", cron, out, text, want)
		}
		status, body := c.rest(http.MethodPut, "/api/v1/portal/handlers/"+idOf(weekdays),
			jsonBody(t, map[string]any{"kind": "schedule", "cron": cron, "timezone": "Europe/Berlin", "args": map[string]any{}}))
		if status != http.StatusBadRequest || !strings.Contains(asString(body["detail"]), want) {
			t.Errorf("the portal, editing into %s: %d %v; want %q", cron, status, body, want)
		}
	}
	got := c.call("manage_script", map[string]any{"command": "handler_get", "handler": idOf(weekdays)})
	if got["cron"] != "0 6 * * 1-5" {
		t.Fatalf("a refused edit changed the schedule: %v", got)
	}
}

// TestIssue3223_EachEnvironmentKeepsItsOwn: the cadence written another way is
// taken in an environment that has none, and moving it onto the first is
// refused naming that one.
func TestIssue3223_EachEnvironmentKeepsItsOwn(t *testing.T) {
	a := newApp2696(t)
	dev := a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": "@daily", "environment": "dev"})
	prod := a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": "0 0 */1 * *", "environment": "prod"})
	want := refusal3223(dev, "environment dev")
	res, text, err := a.admin.callRaw("manage_script", map[string]any{"command": "handler_environment", "handler": idOf(prod), "environment": "dev"})
	if err != nil || !res.IsError || !strings.Contains(text, want) {
		t.Fatalf("moving prod's schedule onto dev's: %s %v; want %q", text, err, want)
	}
	got := a.admin.call("manage_script", map[string]any{"command": "handler_get", "handler": idOf(prod)})
	if got["environment"] != "prod" || got["cron"] != "0 0 */1 * *" {
		t.Fatalf("a refused move changed the schedule: %v", got)
	}
}

// TestIssue3223_ARepeatFromBeforeIsLeftAlone: a script that holds two
// schedules that fire together, as one could before, keeps both, and either
// may be saved again.
func TestIssue3223_ARepeatFromBeforeIsLeftAlone(t *testing.T) {
	c := connect(t)
	name, _ := script3223(t, c)
	c.handlerSet(name, "schedule", map[string]any{"cron": "@daily", "timezone": "UTC"})
	twin := c.handlerSet(name, "schedule", map[string]any{"cron": "0 5 * * *", "timezone": "UTC"})
	if _, err := devDB(t).ExecContext(t.Context(), `UPDATE script_schedules SET cron_spec = '0 0 */1 * *' WHERE id = $1`, idOf(twin)); err != nil {
		t.Fatalf("storing the repeat as it was saved before: %v", err)
	}
	saved := c.handlerSet(name, "schedule", map[string]any{"handler": idOf(twin), "cron": "0 0 */1 * *", "timezone": "UTC"})
	if saved["cron"] != "0 0 */1 * *" || len(c.handlersOf(name, "schedule", "")) != 2 {
		t.Fatalf("saving a repeat again without changing it: %v", saved)
	}
}

// TestIssue3223_AnImportOfTheCadenceWrittenAnotherWayAddsNoSecondSchedule: a
// bundle imported twice, the second time with its schedule written another way,
// leaves the script with one schedule, written as the bundle last had it.
func TestIssue3223_AnImportOfTheCadenceWrittenAnotherWayAddsNoSecondSchedule(t *testing.T) {
	admin := connectFor(t, issue2441Long)
	name, id := script3223(t, admin)
	admin.handlerSet(name, "schedule", map[string]any{"cron": "0 0 * * *", "timezone": "UTC"})
	app := "acc3223-" + unique1579()
	admin.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance #3223."})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": app})
	})
	admin.call("manage_application", map[string]any{"command": "add_part", "application": app, "kind": "script", "part_id": id})
	admin.call("manage_application", map[string]any{"command": "release", "application": app, "note": "first"})
	bundle := issue2441Export(t, admin, app)

	second := startSecond2412(t)
	held := ""
	for _, cron := range []string{"0 0 * * *", "@daily"} {
		handlers := asMap(issue2441Script(t, bundle, name)["handlers"])
		schedules := listOf(handlers, "schedules")
		if len(schedules) != 1 {
			t.Fatalf("the bundle's schedules: %v", handlers)
		}
		schedules[0]["cron_spec"] = cron
		raw, err := json.Marshal(bundle)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"cron_spec":"`+cron+`"`) {
			t.Fatalf("the bundle does not hold the cadence %s: %v", cron, handlers)
		}
		if ok, text := importMCP2476(t, second, raw, map[string]string{}); !ok {
			t.Fatalf("importing with %s was refused: %s", cron, text)
		}
		got := second.admin.handlersOf(name, "schedule", "")
		if len(got) != 1 || got[0]["cron"] != cron || (held != "" && idOf(got[0]) != held) {
			t.Fatalf("after importing with %s the script holds %v", cron, got)
		}
		held = idOf(got[0])
	}
}
