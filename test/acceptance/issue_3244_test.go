//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3244: once an application has more than one environment, a
// save never changes what its last environment runs. Adding a second
// environment pins the only one at what it ran, as a release the Releases list
// shows with why it was made; releasing and promoting still move the last
// environment; an application with one environment runs each save at once;
// and the upgrade pins an unreleased last environment at what it ran.
//
// Wire forms: the portal's POST /api/v1/portal/applications takes one JSON
// object whose environments is a list of strings; manage_application takes
// command, application, environment and note as strings; manage_script takes
// command, name and source as strings, and handler_call endpoint, method,
// path and environment as strings; run_script takes name as a string and
// wait_seconds as a number; fetch takes reference and purpose as strings; GET
// /api/v1/portal/applications/{app} takes no body.

// app3244 is an application created through the portal with the environments
// named, holding one endpoint script that answers its version.
func app3244(t *testing.T, envs ...string) *app2696 {
	t.Helper()
	admin := connectFor(t, 5*time.Minute)
	a := &app2696{admin: admin, name: "acc3244-" + unique1579(), endpoint: endpointName("acc-3244")}
	if status := admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{
		"name": a.name, "description": "Acceptance #3244", "environments": envs,
	}); status != http.StatusOK {
		t.Fatalf("the portal created the application with %d", status)
	}
	t.Cleanup(func() {
		_, _ = admin.rest(http.MethodDelete, "/api/v1/portal/applications/"+a.name, http.NoBody)
	})
	api := saveEndpointScript(t, admin, a.endpoint, handler2696(1), sample2696)
	bindEndpoint(t, admin, a.endpoint, "", map[string]any{
		"endpoint": a.endpoint, "methods": []string{"GET"}, "path": "/",
		"auth_mode": "authenticated", "callers": []string{"*"},
	})
	admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": api})
	return a
}

// runs3244 asserts prod runs version want of the endpoint script by address,
// by handler (handler_call naming prod) and by Run (run_script, which runs in
// the last environment).
func runs3244(t *testing.T, a *app2696, want int, when string) {
	t.Helper()
	v := fmt.Sprintf(`"v":%d`, want)
	if status, body := a.answer2696(t, "", ""); status != http.StatusOK || !strings.Contains(body, v) {
		t.Errorf("%s prod's address answered %d %s; want %s", when, status, body, v)
	}
	out := a.admin.call("manage_script", map[string]any{
		"command": "handler_call", "endpoint": a.endpoint, "method": "GET", "path": "/", "environment": "prod",
	})
	if out["status"] != float64(http.StatusOK) || !strings.Contains(asJSON(out["body"]), fmt.Sprintf(`\"v\":%d`, want)) {
		t.Errorf("%s handler_call in prod answered %v; want %s", when, out, v)
	}
	run := a.admin.call("run_script", map[string]any{"name": a.endpoint, "wait_seconds": 60})
	if run["status"] != "succeeded" || !strings.Contains(asJSON(run["result"]), v) {
		t.Errorf("%s run_script ran %v; want %s", when, run, v)
	}
}

// releases3244 is the application's releases as the portal's page reads them.
func releases3244(t *testing.T, a *app2696) []any {
	t.Helper()
	status, body := a.admin.rest(http.MethodGet, "/api/v1/portal/applications/"+a.name, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET the application: %d %v", status, body)
	}
	rels, _ := body["releases"].([]any)
	return rels
}

// envRelease3244 is the release an environment runs, from the application.
func envRelease3244(t *testing.T, a *app2696, env string) int {
	t.Helper()
	app := asMap(a.admin.application(map[string]any{"command": "get", "application": a.name})["application"])
	envs, _ := app["environments"].([]any)
	for _, e := range envs {
		if m := asMap(e); m["name"] == env {
			return int(m["release"].(float64))
		}
	}
	t.Fatalf("application %s has no environment %s: %v", a.name, env, app)
	return 0
}

// Criterion 2: add_environment on an application whose only environment was
// never released leaves it running exactly what it ran, now pinned, and the
// Releases list shows that release and why it was made.
func TestIssue3244_AddingASecondEnvironmentPinsWhatTheFirstRan(t *testing.T) {
	a := app3244(t, "prod")
	a.edit2696(t, 2)
	runs3244(t, a, 2, "with one environment,")

	a.admin.application(map[string]any{"command": "add_environment", "application": a.name, "environment": "dev"})
	runs3244(t, a, 2, "after dev was added,")
	if got := envRelease3244(t, a, "prod"); got != 1 {
		t.Errorf("prod runs release %d after dev was added; want 1, the pin", got)
	}
	if got := envRelease3244(t, a, "dev"); got != 0 {
		t.Errorf("dev runs release %d; want none", got)
	}
	rels := releases3244(t, a)
	if len(rels) != 1 {
		t.Fatalf("the Releases list holds %d releases; want the pin alone: %v", len(rels), rels)
	}
	pin := asMap(rels[0])
	note, _ := pin["note"].(string)
	if pin["action"] != "pin" || pin["created_by"] != "platform" || !strings.Contains(note, "when environment dev was added, to keep prod running what it ran") {
		t.Errorf("the platform's release reads %v", pin)
	}
	if pins := asJSON(pin["pins"]); !strings.Contains(pins, `"version":2`) {
		t.Errorf("the pin holds %s; want the script at version 2, what prod ran", pins)
	}
}

// Criterion 1: with dev and prod, a save of a part leaves what prod runs
// unchanged by address, by handler and by Run, and the save's answer names
// the version each environment runs.
func TestIssue3244_ASaveLeavesTheLastEnvironmentAlone(t *testing.T) {
	a := app3244(t, "prod")
	a.admin.application(map[string]any{"command": "add_environment", "application": a.name, "environment": "dev"})
	saved := a.admin.saveEdit(map[string]any{"command": "update", "name": a.endpoint, "source": handler2696(2) + draftMain(sample2696)}, nil)
	message, _ := saved["message"].(string)
	if !strings.Contains(message, "Saved as version 2, which is not running") || !strings.Contains(message, "prod runs version 1") {
		t.Errorf("the save answered %q; want version 2 not running and prod on version 1", message)
	}
	if strings.Contains(message, "runs now in prod") {
		t.Errorf("the save says it runs in prod: %q", message)
	}
	runs3244(t, a, 1, "after the save,")
}

// Criterion 3: releasing and promoting still move the last environment; a
// script added as a part later runs there only once a release holds it.
func TestIssue3244_ReleaseAndPromoteStillMoveTheLastEnvironment(t *testing.T) {
	a := app3244(t, "prod")
	a.admin.application(map[string]any{"command": "add_environment", "application": a.name, "environment": "dev"})
	a.edit2696(t, 2)
	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "version 2"})
	a.wants2696(t, "dev", `"v":2`)
	runs3244(t, a, 1, "released to dev,")
	a.admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	runs3244(t, a, 2, "promoted to prod,")

	late := endpointName("acc-3244-late")
	id := saveEndpointScript(t, a.admin, late, handler2696(7), sample2696)
	bindEndpoint(t, a.admin, late, "", map[string]any{
		"endpoint": late, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"},
	})
	a.admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": id})
	if got := endpointRequest(t, a.admin.base, http.MethodGet, "/endpoints/"+late+"/", bearer(a.admin.apiKey), ""); got.status == http.StatusOK {
		t.Errorf("a part added after prod's release ran there before any release held it: %s", got.body)
	}
	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "the late part"})
	a.admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	if got := endpointRequest(t, a.admin.base, http.MethodGet, "/endpoints/"+late+"/", bearer(a.admin.apiKey), ""); got.status != http.StatusOK || !strings.Contains(got.body, `"v":7`) {
		t.Errorf("the late part in prod after release and promote answered %d %s", got.status, got.body)
	}
}

// Criterion 4: an application with one environment runs a saved version at
// once, and platform-application-environments describes both cases.
func TestIssue3244_OneEnvironmentRunsEachSaveAtOnce(t *testing.T) {
	a := app3244(t, "prod")
	saved := a.admin.saveEdit(map[string]any{"command": "update", "name": a.endpoint, "source": handler2696(2) + draftMain(sample2696)}, nil)
	if message, _ := saved["message"].(string); !strings.Contains(message, "version 2 is what runs now in prod") {
		t.Errorf("a save with one environment answered %q", message)
	}
	runs3244(t, a, 2, "with one environment,")

	page := asJSON(fetch2917(t, a.admin, "mcp:knowledge_page:platform-application-environments"))
	for _, want := range []string{
		"The last environment is no exception once there are two or more",
		"runs each save there at once, until it is released",
		"at what it runs now: a release made by the platform",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("platform-application-environments does not say %q", want)
		}
	}
}

// Criterion 5: after an upgrade, an application that had an unreleased last
// environment answers from the same versions as before. The state the
// upgrade meets is made in the platform database, then migration 000333's
// statements run as the upgrade runs them.
func TestIssue3244_TheUpgradePinsAnUnreleasedLastEnvironment(t *testing.T) {
	a := app3244(t, "dev", "prod")
	a.edit2696(t, 2)
	id := fmt.Sprint(asMap(a.admin.application(map[string]any{"command": "get", "application": a.name})["application"])["id"])
	if got := envRelease3244(t, a, "prod"); got != 0 {
		t.Fatalf("prod runs release %d before the upgrade; want none", got)
	}

	raw, err := os.ReadFile("../../pkg/database/migrate/migrations/000333_pin_the_last_environment.up.sql")
	if err != nil {
		t.Fatalf("read migration 000333: %v", err)
	}
	upgrade := string(raw)
	// The constraint is already the upgraded one; the pinning statements run
	// as written.
	upgrade = upgrade[strings.Index(upgrade, "CREATE TEMP TABLE"):]
	// Scoped to this application, so the run changes no other test's.
	upgrade = strings.Replace(upgrade, " WHERE e.release = 0", " WHERE e.application_id = '"+id+"' AND e.release = 0", 1)
	devPSQL2412(t, "BEGIN;\n"+upgrade+"\nCOMMIT;")

	runs3244(t, a, 2, "after the upgrade,")
	if got := envRelease3244(t, a, "prod"); got != 1 {
		t.Errorf("prod runs release %d after the upgrade; want 1", got)
	}
	rels := releases3244(t, a)
	if len(rels) != 1 {
		t.Fatalf("the Releases list after the upgrade: %v", rels)
	}
	pin := asMap(rels[0])
	if pin["action"] != "pin" || pin["created_by"] != "platform-upgrade" || !strings.Contains(fmt.Sprint(pin["note"]), "on upgrade, to keep prod running what it ran") {
		t.Errorf("the upgrade's release reads %v", pin)
	}
	if !strings.Contains(asJSON(pin["pins"]), `"version":2`) {
		t.Errorf("the upgrade pinned %s; want version 2, what prod ran", asJSON(pin["pins"]))
	}
}
