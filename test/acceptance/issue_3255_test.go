//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3255: a script's webhook handlers, one per source and
// environment. Two handlers for one source, in dev and prod, are listed by
// handler_list and the portal with their environment; one event starts one
// run in each, each run naming its environment and the version it ran; the
// same event delivered again starts no further run; turning dev off leaves
// prod running; moving a handler onto an environment that has one for its
// source is refused, onto a free one it works and keeps its id; at upgrade a
// handler keeps its id, environment and state; removing an environment
// removes only its handlers. Threat model: a second handler passes the same
// source check as the first; the dev run reads dev's variable, schema and
// secret and the prod run prod's, never the other's, no run's record holds
// either secret, and an event id a sender chose to look like dev's key takes
// no run from dev.
//
// Wire forms: manage_script handler_set takes name, kind, event_source,
// handler and environment as JSON strings, handler_environment handler and
// environment, handler_disable and handler_delete handler, runs name as a
// string and limit as a number, get_run run_id as a string;
// manage_application takes command, application, environment, after,
// variable and value as JSON strings; POST
// /api/v1/portal/scripts/{id}/handlers and PUT /api/v1/portal/handlers/{id}
// take one JSON object of strings; GET /api/v1/portal/scripts/{id}/handlers
// and GET /api/v1/portal/scripts/{id}/runs take no body. A sender's event is
// posted as JSON whose id is read at $.id. No parameter admits a second form.

// echo3255 hands back the event its run is for, the environment it ran in
// and the version it was saved as.
func echo3255(version int) string {
	return fmt.Sprintf(`def main():
    """Hands back the event this run is for and where it ran."""
    ev = run.event or {"id": ""}
    platform.result({"event_id": ev["id"], "env": platform.environment(), "v": %d})
`, version)
}

// app3255 is an application with dev and prod holding one event script,
// prod running version 1 and dev version 2, and a webhook source.
type app3255 struct {
	admin                *client
	name, script, source string
}

func newApp3255(t *testing.T) *app3255 {
	t.Helper()
	admin := connectFor(t, 6*time.Minute)
	a := &app3255{admin: admin, name: "acc3255-" + unique1579(), script: endpointName("acc-3255")}
	if status := admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{
		"name": a.name, "description": "Acceptance #3255", "environments": []string{"dev", "prod"},
	}); status != http.StatusOK {
		t.Fatalf("the portal created the application with %d", status)
	}
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": a.name})
	})
	admin.saveScript(map[string]any{"command": "create", "name": a.script, "source": echo3255(1)}, nil)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": a.script})
	})
	admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": issue2179ScriptID(t, admin, a.script)})
	admin.application(map[string]any{"command": "release", "application": a.name, "note": "version 1"})
	admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	admin.saveEdit(map[string]any{"command": "update", "name": a.script, "source": echo3255(2)}, nil)
	admin.application(map[string]any{"command": "release", "application": a.name, "note": "version 2"})
	a.source = issue2480Source(t, admin)
	return a
}

// set is handler_set kind=webhook for the app's source in env, returning the
// handler.
func (a *app3255) set(t *testing.T, env string) map[string]any {
	t.Helper()
	return a.admin.handlerSet(a.script, "webhook", map[string]any{"event_source": a.source, "environment": env})
}

// held is the script's webhook handlers as handler_list reports them, by
// environment ("" for the last).
func (a *app3255) held(t *testing.T) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, h := range a.admin.handlersOf(a.script, "webhook", "") {
		env, _ := h["environment"].(string)
		if _, dup := out[env]; dup {
			t.Fatalf("two handlers for %s in %q: %v", a.source, env, h)
		}
		out[env] = h
	}
	return out
}

// deliver sends one event with id to the app's source.
func (a *app3255) deliver(t *testing.T, id string) {
	t.Helper()
	res, text := issue1870Signed(t, a.source, issue2480Secret, "application/json", []byte(fmt.Sprintf(`{"id": %q, "type": "order"}`, id)))
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("delivering %s: %d %s", id, res.StatusCode, text)
	}
}

// runs is every event run of the script, ended or not, by the event id it
// names.
func runs3255(t *testing.T, admin *client, name string) map[string][]map[string]any {
	t.Helper()
	out := map[string][]map[string]any{}
	list, _ := admin.call("manage_script", map[string]any{"command": "runs", "name": name, "limit": 100})["runs"].([]any)
	for _, item := range list {
		r := asMap(item)
		if r["trigger"] == "event" {
			id := fmt.Sprint(r["event_id"])
			out[id] = append(out[id], r)
		}
	}
	return out
}

// ended waits for want ended runs of event id, and returns them.
func ended3255(t *testing.T, admin *client, name, id string, want int) []map[string]any {
	t.Helper()
	var done []map[string]any
	waitFor(t, fmt.Sprintf("%d ended runs of %s for event %s", want, name, id), func() (bool, string) {
		done = nil
		for _, r := range runs3255(t, admin, name)[id] {
			if r["status"] == "succeeded" || r["status"] == "failed" {
				done = append(done, r)
			}
		}
		return len(done) >= want, asJSON(done)
	})
	return done
}

// byEnvironment is runs by the environment each reports having run in,
// read from its result ("dev" or "prod").
func byEnvironment3255(t *testing.T, admin *client, runs []map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, r := range runs {
		res := issue2332Result(t, admin, fmt.Sprint(r["run_id"]))
		env := fmt.Sprint(res["env"])
		r["result"] = res
		out[env] = r
	}
	return out
}

// Criterion 1: two handlers for source orders, in dev and prod, are listed by
// handler_list and by the portal's handler list with their environment.
func TestIssue3255_TwoHandlersForOneSourceAreListedWithTheirEnvironments(t *testing.T) {
	a := newApp3255(t)
	dev, prod := a.set(t, "dev"), a.set(t, "prod")
	if idOf(dev) == idOf(prod) {
		t.Fatalf("dev and prod share handler %s", idOf(dev))
	}
	held := a.held(t)
	if len(held) != 2 || idOf(held["dev"]) != idOf(dev) || idOf(held[""]) != idOf(prod) {
		t.Fatalf("handler_list: %v; want dev's handler in dev and prod's in the last", held)
	}

	id := issue2179ScriptID(t, a.admin, a.script)
	status, out := a.admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+id+"/handlers", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the portal's handlers: %d %v", status, out)
	}
	envs := map[string]string{}
	for _, h := range listOf(out, "handlers") {
		if h["kind"] == "webhook" {
			envs[idOf(h)] = fmt.Sprint(h["environment"])
		}
	}
	if envs[idOf(dev)] != "dev" || envs[idOf(prod)] != "" || len(envs) != 2 {
		t.Errorf("the portal lists the webhook handlers as %v; want dev's in dev and prod's in the last", envs)
	}
	if got := asJSON(out["environments"]); got != `["dev","prod"]` {
		t.Errorf("the portal's environments read %s; the last, prod, names the empty environment", got)
	}

	// Setting prod again, by name or by the empty environment, is the same
	// handler.
	if again := a.set(t, "prod"); idOf(again) != idOf(prod) {
		t.Errorf("setting prod again made %s; want %s", idOf(again), idOf(prod))
	}
	status, body := a.admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/handlers",
		jsonBody(t, map[string]any{"kind": "webhook", "event_source": a.source, "environment": "dev"}))
	if !succeeded(status) || idOf(body) != idOf(dev) {
		t.Errorf("the portal setting dev again answered %d %v; want handler %s", status, body, idOf(dev))
	}
	if got := len(a.held(t)); got != 2 {
		t.Errorf("the script holds %d webhook handlers after setting each again; want 2", got)
	}
}

// Criteria 2 and 3: one event starts one run in each environment, each run's
// record naming its environment and the version it ran; the same event
// delivered again starts no further run.
func TestIssue3255_OneEventStartsOneRunInEachEnvironment(t *testing.T) {
	a := newApp3255(t)
	a.set(t, "dev")
	a.set(t, "prod")
	event := "evt-3255-" + unique1579()
	a.deliver(t, event)
	runs := byEnvironment3255(t, a.admin, ended3255(t, a.admin, a.script, event, 2))
	dev, prod := runs["dev"], runs["prod"]
	if dev == nil || prod == nil {
		t.Fatalf("the event's runs ran in %v; want one in dev and one in prod", runs)
	}
	if dev["environment"] != "dev" || number(t, dev, "version") != 2 || asMap(dev["result"])["v"] != float64(2) {
		t.Errorf("dev's run reads %v; want environment dev, version 2", dev)
	}
	if prod["environment"] != nil || number(t, prod, "version") != 1 || asMap(prod["result"])["v"] != float64(1) {
		t.Errorf("prod's run reads %v; want the last environment, version 1", prod)
	}
	for env, r := range runs {
		if r["event_id"] != event || asMap(r["result"])["event_id"] != event {
			t.Errorf("the %s run names event %v and was handed %v; want %s", env, r["event_id"], asMap(r["result"])["event_id"], event)
		}
	}

	// The portal's Runs list names each run's environment, the last by name.
	status, out := a.admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+issue2179ScriptID(t, a.admin, a.script)+"/runs", http.NoBody)
	listed := map[string]string{}
	for _, r := range listOf(out, "data") {
		listed[fmt.Sprint(r["id"])] = fmt.Sprint(r["environment"])
	}
	if status != http.StatusOK || listed[fmt.Sprint(dev["run_id"])] != "dev" || listed[fmt.Sprint(prod["run_id"])] != "prod" {
		t.Errorf("the portal's runs name environments %v (%d); want dev and prod", listed, status)
	}

	// The same event again, then another: once the other's two runs have
	// ended, the first still has two.
	a.deliver(t, event)
	next := event + "-next"
	a.deliver(t, next)
	ended3255(t, a.admin, a.script, next, 2)
	if got := len(runs3255(t, a.admin, a.script)[event]); got != 2 {
		t.Errorf("event %s delivered twice has %d runs; want 2", event, got)
	}
}

// Criterion 4: turning the dev handler off leaves prod running.
func TestIssue3255_TurningDevOffLeavesProdRunning(t *testing.T) {
	a := newApp3255(t)
	dev := a.set(t, "dev")
	a.set(t, "prod")
	if off := a.admin.call("manage_script", map[string]any{"command": "handler_disable", "handler": idOf(dev)}); off["enabled"] != false {
		t.Fatalf("turning dev off: %v", off)
	}
	event := "evt-3255-off-" + unique1579()
	a.deliver(t, event)
	runs := byEnvironment3255(t, a.admin, ended3255(t, a.admin, a.script, event, 1))
	if runs["prod"] == nil {
		t.Fatalf("the event ran in %v; want prod", runs)
	}
	// Both handlers are enqueued from one delivery, so a dev run would exist
	// by now, ended or not.
	if all := runs3255(t, a.admin, a.script)[event]; len(all) != 1 {
		t.Errorf("event %s has %d runs with dev off; want prod's alone: %v", event, len(all), all)
	}
	if held := a.held(t); held["dev"]["enabled"] != false || held[""]["enabled"] != true {
		t.Errorf("the handlers read %v; want dev off and prod on", held)
	}
}

// Criterion 5: moving a handler by id onto an environment that already has a
// handler for its source is refused, by handler_set, handler_environment and
// the portal; onto a free one it works and keeps its id.
func TestIssue3255_AMoveOntoATakenEnvironmentIsRefused(t *testing.T) {
	a := newApp3255(t)
	dev, prod := a.set(t, "dev"), a.set(t, "prod")
	want := "already has a handler for " + a.source

	out, text := a.admin.handlerSetRaw(a.script, "webhook", map[string]any{"event_source": a.source, "handler": idOf(dev), "environment": "prod"})
	if out != nil || !strings.Contains(text, "handler was not moved: prod "+want) || !strings.Contains(text, "Delete or move that one first") {
		t.Errorf("handler_set moving dev onto prod: %v %q", out, text)
	}
	res, text, err := a.admin.callRaw("manage_script", map[string]any{"command": "handler_environment", "handler": idOf(dev), "environment": "prod"})
	if err != nil || !res.IsError || !strings.Contains(text, want) {
		t.Errorf("handler_environment moving dev onto prod: %v %q", err, text)
	}
	status, body := a.admin.rest(http.MethodPut, "/api/v1/portal/handlers/"+idOf(dev),
		jsonBody(t, map[string]any{"kind": "webhook", "environment": "prod"}))
	if status/100 != 4 || !strings.Contains(asJSON(body), want) {
		t.Errorf("the portal moving dev onto prod answered %d %v", status, body)
	}
	if held := a.held(t); idOf(held["dev"]) != idOf(dev) || idOf(held[""]) != idOf(prod) {
		t.Fatalf("a refused move changed the handlers: %v", held)
	}

	a.admin.call("manage_script", map[string]any{"command": "handler_delete", "handler": idOf(prod)})
	moved := a.admin.handlerSet(a.script, "webhook", map[string]any{"event_source": a.source, "handler": idOf(dev), "environment": "prod"})
	if idOf(moved) != idOf(dev) || moved["environment"] != "" {
		t.Errorf("moving dev onto the free prod: %v; want handler %s in the last", moved, idOf(dev))
	}
	back := a.admin.call("manage_script", map[string]any{"command": "handler_environment", "handler": idOf(dev), "environment": "dev"})
	if idOf(back) != idOf(dev) || back["environment"] != "dev" {
		t.Errorf("handler_environment moving it back to dev: %v", back)
	}
}

// Criterion 6: at upgrade, handlers keep their id, environment and state. A
// handler written before the upgrade names the last environment by name;
// migration 000334's normalizing statement runs as the upgrade runs it,
// scoped to this test's script.
func TestIssue3255_TheUpgradeKeepsEveryHandler(t *testing.T) {
	a := newApp3255(t)
	dev := a.set(t, "dev")
	a.admin.call("manage_script", map[string]any{"command": "handler_disable", "handler": idOf(dev)})
	id := issue2179ScriptID(t, a.admin, a.script)
	devPSQL2412(t, fmt.Sprintf(`INSERT INTO script_webhook_handlers (script_id, source, environment, enabled, created_by, updated_by)
		VALUES ('%s', '%s', 'prod', TRUE, 'acc3255', 'acc3255')`, id, a.source))
	before := a.held(t)
	written := before["prod"]
	if written == nil {
		t.Fatalf("the handler written before the upgrade: %v", before)
	}

	raw, err := os.ReadFile("../../pkg/database/migrate/migrations/000334_webhook_handler_per_environment.up.sql")
	if err != nil {
		t.Fatalf("read migration 000334: %v", err)
	}
	upgrade := string(raw)
	upgrade = upgrade[strings.Index(upgrade, "UPDATE script_webhook_handlers w"):]
	upgrade = upgrade[:strings.Index(upgrade, ";")]
	devPSQL2412(t, upgrade+" AND w.script_id = '"+id+"'")

	after := a.held(t)
	if len(after) != 2 || idOf(after[""]) != idOf(written) || after[""]["enabled"] != true {
		t.Errorf("after the upgrade the prod handler reads %v; want %s in the last, on", after, idOf(written))
	}
	if idOf(after["dev"]) != idOf(dev) || after["dev"]["enabled"] != false {
		t.Errorf("after the upgrade the dev handler reads %v; want %s in dev, off", after["dev"], idOf(dev))
	}
}

// Criterion 7: removing an environment removes only its handlers.
func TestIssue3255_RemovingAnEnvironmentRemovesOnlyItsHandlers(t *testing.T) {
	a := newApp3255(t)
	a.admin.application(map[string]any{"command": "add_environment", "application": a.name, "environment": "qa", "after": "dev"})
	dev, qa, prod := a.set(t, "dev"), a.set(t, "qa"), a.set(t, "prod")
	if held := a.held(t); len(held) != 3 {
		t.Fatalf("the script holds %v; want three handlers", held)
	}
	a.admin.application(map[string]any{"command": "remove_environment", "application": a.name, "environment": "qa"})
	held := a.held(t)
	if len(held) != 2 || idOf(held["dev"]) != idOf(dev) || idOf(held[""]) != idOf(prod) {
		t.Errorf("after qa went the script holds %v; want dev's and prod's", held)
	}
	res, _, err := a.admin.callRaw("manage_script", map[string]any{"command": "handler_get", "handler": idOf(qa)})
	if err != nil || !res.IsError {
		t.Errorf("qa's handler %s is still read after qa went", idOf(qa))
	}
}

// Threat model: a second handler passes the same source check as the first.
// An owner who may not name a source is refused a handler for it in another
// environment, even once an administrator gave their script one: the source
// rule is asked before the environment is read.
func TestIssue3255_ASecondHandlerPassesTheSameSourceCheck(t *testing.T) {
	a := newApp3255(t)
	owner := connectAs(t, devOwnerAPIKey)
	name := endpointName("acc-3255-owner")
	owner.saveScript(map[string]any{"command": "create", "name": name, "source": echo3255(1)}, nil)
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	a.admin.handlerSet(name, "webhook", map[string]any{"event_source": a.source, "owner_email": devOwnerEmail})

	want := fmt.Sprintf("only an administrator may run a script for source %q", a.source)
	out, text := owner.handlerSetRaw(name, "webhook", map[string]any{"event_source": a.source, "environment": "dev"})
	if out != nil || !strings.Contains(text, want) {
		t.Errorf("the owner adding dev's handler: %v %q", out, text)
	}
	status, body := owner.rest(http.MethodPost, "/api/v1/portal/scripts/"+issue2179ScriptID(t, owner, name)+"/handlers",
		jsonBody(t, map[string]any{"kind": "webhook", "event_source": a.source, "environment": "dev"}))
	if status != http.StatusForbidden || !strings.Contains(fmt.Sprint(body["detail"]), want) {
		t.Errorf("the owner adding dev's handler on the portal: %d %v", status, body)
	}
	for _, h := range owner.handlersOf(name, "webhook", "") {
		if h["environment"] == "dev" {
			t.Errorf("a refused handler was kept: %v", h)
		}
	}
}

// schemaRun3255 queries the application's schema and echoes the TOKEN
// variable to the fixture upstream, handing back what each environment gave.
const schemaRun3255 = `def main():
    """Hands back the event, and the variable, schema and secret its environment gave."""
    ev = run.event or {"id": ""}
    rows = platform.query("SELECT count(*) AS n, current_schema() AS s FROM invoices", connection = "orders")
    res = platform.call("api_invoke_endpoint", {
        "connection": "api-test-fixture", "method": "GET", "path": "/v1/echo",
        "headers": {"X-Portal-Login": platform.env("TOKEN", default = "none")},
        "purpose": "Acceptance #3255: a run reads its own environment's secret.",
    })
    echoed = res["body"]["headers"] if type(res.get("body")) == "dict" else res.get("body")
    platform.result({"event_id": ev["id"], "env": platform.environment(), "greeting": platform.env("GREETING", default = "none"), "rows": rows["rows"][0], "echo": echoed})
`

// stub3255 is what the schema script is created as: a part's SQL is saved by
// an edit, once it is a part.
const stub3255 = `def main():
    """Answers nothing yet."""
    platform.result({})
`

// Threat model: the dev run reads dev's variable, schema and secret, and the
// prod run prod's, never the other's; neither run's record holds either
// secret in any form; and an event whose id a sender made look like dev's
// key for another event starts its own run and takes none from dev.
func TestIssue3255_EachRunReadsOnlyItsOwnEnvironment(t *testing.T) {
	s := newSchemaApp2709(t)
	s.admin.application(map[string]any{"command": "add_environment", "application": s.name, "environment": "dev"})
	name := endpointName("acc-3255-schema")
	s.admin.saveScript(map[string]any{"command": "create", "name": name, "source": stub3255}, nil)
	t.Cleanup(func() { _, _, _ = s.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	s.admin.application(map[string]any{"command": "add_part", "application": s.name, "kind": "script", "part_id": issue2179ScriptID(t, s.admin, name)})
	devSecret, devValue := secret2051(t, s.admin, nil, fixture2051)
	prodSecret, prodValue := secret2051(t, s.admin, nil, fixture2051)
	for env, v := range map[string][2]string{"dev": {"hello from dev", devSecret}, "prod": {"hello from prod", prodSecret}} {
		s.admin.application(map[string]any{"command": "set_variable", "application": s.name, "variable": "GREETING", "value": v[0], "environment": env})
		s.admin.application(map[string]any{"command": "set_variable", "application": s.name, "variable": "TOKEN", "value": "{{secret:" + v[1] + "}}", "environment": env})
	}
	s.admin.saveEdit(map[string]any{"command": "update", "name": name, "source": schemaRun3255, "application": s.name}, nil)
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "the event script"})
	s.admin.application(map[string]any{"command": "promote", "application": s.name, "environment": "dev"})

	source := issue2480Source(t, s.admin)
	for _, env := range []string{"dev", "prod"} {
		s.admin.handlerSet(name, "webhook", map[string]any{"event_source": source, "environment": env})
	}
	event := "evt-3255-tm-" + unique1579()
	res, text := issue1870Signed(t, source, issue2480Secret, "application/json", []byte(fmt.Sprintf(`{"id": %q}`, event)))
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("delivering the event: %d %s", res.StatusCode, text)
	}
	runs := byEnvironment3255(t, s.admin, ended3255(t, s.admin, name, event, 2))
	for env, want := range map[string]struct{ greeting, schema, rows, secret, other string }{
		"dev":  {"hello from dev", s.schema + "_dev", "0", devSecret, prodSecret},
		"prod": {"hello from prod", s.schema, "1", prodSecret, devSecret},
	} {
		r := runs[env]
		if r == nil || r["status"] != "succeeded" {
			t.Fatalf("no succeeded run in %s: %v", env, runs)
		}
		result := asMap(r["result"])
		rows := asMap(result["rows"])
		echo := asJSON(result["echo"])
		if result["greeting"] != want.greeting || rows["s"] != want.schema || fmt.Sprint(rows["n"]) != want.rows {
			t.Errorf("the %s run read %v; want greeting %q in schema %s with %s rows", env, result, want.greeting, want.schema, want.rows)
		}
		if !strings.Contains(echo, "[REDACTED:"+want.secret+"]") || strings.Contains(echo, want.other) {
			t.Errorf("the %s run's upstream received %s; want %s's secret and never %s's", env, echo, want.secret, want.other)
		}
	}

	// No record of either run holds either secret, in any form.
	records := []string{}
	for env, r := range runs {
		got := s.admin.call("manage_script", map[string]any{"command": "get_run", "run_id": r["run_id"]})
		records = append(records, env+" get_run: "+asJSON(got))
		status, detail := s.admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+issue2179ScriptID(t, s.admin, name)+"/runs/"+fmt.Sprint(r["run_id"]), http.NoBody)
		records = append(records, fmt.Sprintf("%s portal run (%d): %s", env, status, asJSON(detail)))
	}
	for _, record := range records {
		for _, value := range []string{devValue, prodValue} {
			for _, form := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)), hex.EncodeToString([]byte(value)), url.QueryEscape(value), strings.Trim(asJSON(value), `"`)} {
				if strings.Contains(record, form) {
					t.Errorf("a run's record holds a secret (%q): %s", form, firstRunes(record, 200))
				}
			}
		}
	}

	// An event id made to look like dev's key for this event is its own
	// event: each environment runs it once more, and dev's run of the first
	// event is still the one.
	chosen := event + "@dev"
	res, text = issue1870Signed(t, source, issue2480Secret, "application/json", []byte(fmt.Sprintf(`{"id": %q}`, chosen)))
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("delivering the chosen id: %d %s", res.StatusCode, text)
	}
	if got := byEnvironment3255(t, s.admin, ended3255(t, s.admin, name, chosen, 2)); got["dev"] == nil || got["prod"] == nil {
		t.Errorf("the event %s ran in %v; want once in each environment", chosen, got)
	}
	if got := len(runs3255(t, s.admin, name)[event]); got != 2 {
		t.Errorf("event %s has %d runs after the chosen id; want 2", event, got)
	}
}
