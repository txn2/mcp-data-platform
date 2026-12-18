//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3151: a schema added to an application that already has
// environments gives each environment but the last a schema of its own at
// once, so nothing is shared, and a staging release reaches staging's schema
// only; an application already left sharing is repaired by moving an
// environment onto its own schema, through manage_application and through
// the portal's route, leaving prod's rows where they are; the move is refused
// for the last environment, back onto a shared schema, and while a job of
// the environment is running.
//
// Wire forms: manage_application takes command, application, environment,
// kind and part_id as JSON strings and own_schema as a JSON boolean (true
// moves, false is refused); the portal's PATCH
// /api/v1/portal/applications/{app}/environments/{env} takes a JSON object
// {"own_schema": true}; manage_schema takes command, connection, schema,
// name, up and down as strings and version as a number. own_schema admits no
// other form.

// app3151 creates an application with the environments named, through the
// portal's route, and answers its name.
func app3151(t *testing.T, admin *client, label string, envs ...string) string {
	t.Helper()
	name := "acc3151-" + label + "-" + unique1579()
	if status := admin.restJSON(http.MethodPost, "/api/v1/portal/applications", map[string]any{
		"name": name, "description": "Acceptance #3151", "environments": envs,
	}); status != http.StatusOK {
		t.Fatalf("creating the application answered %d", status)
	}
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": name})
	})
	return name
}

// schemas3151 is each environment's schema and shared value as get shows it.
func schemas3151(t *testing.T, admin *client, app string) map[string][2]string {
	t.Helper()
	out := map[string][2]string{}
	for _, e := range asList(asMap(get2539(admin, app)["schema"])["environments"]) {
		shared, _ := e["shared"].(string)
		out[fmt.Sprint(e["environment"])] = [2]string{fmt.Sprint(e["schema"]), shared}
	}
	return out
}

func ownSchemaLater3151(t *testing.T, schema string) {
	t.Helper()
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	forgetSchemaLater(t, conn2539, schema)
}

func invoices3151(t *testing.T, schema string) string {
	t.Helper()
	return strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM "+schema+".invoices"))
}

func amount3151(t *testing.T, schema string) string {
	t.Helper()
	return strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM information_schema.columns WHERE table_schema = '"+schema+"' AND column_name = 'amount'"))
}

// Criteria 1 and 2: an application with staging and prod gets a schema part;
// get and the portal's page show two schemas and no shared value; a staging
// release applies its migration to staging's schema only, and prod's gets it
// when prod is promoted.
func TestIssue3151_ASchemaAddedLateGivesEachEnvironmentItsOwn(t *testing.T) {
	admin := connectFor(t, 6*time.Minute)
	app := app3151(t, admin, "late", "staging", "prod")
	schema := schema2539(t, "late3151")
	ownSchemaLater3151(t, schema+"_staging")
	addSchema2539(admin, app, conn2539, schema)

	got := schemas3151(t, admin, app)
	if got["staging"] != [2]string{schema + "_staging", ""} || got["prod"][1] != "" || got["prod"][0] == got["staging"][0] {
		t.Fatalf("get shows %v; want staging on %s_staging, prod on its own, nothing shared", got, schema)
	}
	status, page := admin.rest(http.MethodGet, "/api/v1/portal/applications/"+app, http.NoBody)
	for _, e := range asList(asMap(page["schema"])["environments"]) {
		if status != http.StatusOK || e["shared"] != nil {
			t.Errorf("the portal's page shows %d %v; want no shared schema", status, e)
		}
	}

	migration2539(admin, conn2539, schema, 1, "CREATE TABLE invoices (id int, amount numeric)", "DROP TABLE invoices")
	admin.application(map[string]any{"command": "release", "application": app, "note": "amount"})
	if amount3151(t, schema+"_staging") != "1" || amount3151(t, got["prod"][0]) != "0" {
		t.Fatalf("a staging release applied migration 1 to staging %s, prod %s; want staging only",
			amount3151(t, schema+"_staging"), amount3151(t, got["prod"][0]))
	}
	admin.application(map[string]any{"command": "promote", "application": app, "environment": "staging"})
	if amount3151(t, got["prod"][0]) != "1" {
		t.Errorf("promoting to prod did not apply migration 1 to prod's schema")
	}
}

// shared3151 is an application left sharing, as one built before #3151: prod
// holds the schema and a row, and staging runs in the same schema.
func shared3151(t *testing.T, admin *client) (app, schema, id string) {
	t.Helper()
	app = app3151(t, admin, "shared", "prod")
	schema = schema2539(t, "shared3151")
	ownSchemaLater3151(t, schema+"_staging")
	addSchema2539(admin, app, conn2539, schema)
	migration2539(admin, conn2539, schema, 1, "CREATE TABLE invoices (id int, note text)", "DROP TABLE invoices")
	admin.application(map[string]any{"command": "release", "application": app, "note": "the table"})
	targetPSQL(t, "INSERT INTO "+schema+".invoices VALUES (1, 'prod')")
	id = fmt.Sprint(asMap(get2539(admin, app)["application"])["id"])
	platformQuery2532(t, "UPDATE application_environments SET position = position + 1 WHERE application_id = '"+id+"'")
	platformQuery2532(t, "INSERT INTO application_environments (application_id, name, position, who_may_release, released_only, schema_name, updated_by) "+
		"VALUES ('"+id+"', 'staging', 0, 'anyone', false, '', 'acceptance')")
	if got := schemas3151(t, admin, app); got["staging"] != [2]string{schema, "prod"} {
		t.Fatalf("the fixture does not share: %v", got)
	}
	return app, schema, id
}

func patch3151(t *testing.T, admin *client, app, env, body string) (int, map[string]any) {
	t.Helper()
	return admin.rest(http.MethodPatch, "/api/v1/portal/applications/"+app+"/environments/"+env, bytes.NewBufferString(body))
}

// Criterion 3: on an application that shares one schema, moving staging onto
// its own schema, through the portal's route, leaves prod's rows where they
// are, gives staging the structure with no rows, and get no longer shows
// shared; a second move is refused, the environment having its own.
func TestIssue3151_MovingStagingLeavesProdsRows(t *testing.T) {
	admin := connectFor(t, 6*time.Minute)
	app, schema, _ := shared3151(t, admin)

	status, body := patch3151(t, admin, app, "staging", `{"own_schema": true}`)
	if status != http.StatusOK {
		t.Fatalf("the portal's move answered %d %v", status, body)
	}
	got := schemas3151(t, admin, app)
	if got["staging"] != [2]string{schema + "_staging", ""} || got["prod"] != [2]string{schema, ""} {
		t.Errorf("after the move get shows %v; want staging on %s_staging, prod on %s, nothing shared", got, schema, schema)
	}
	if invoices3151(t, schema) != "1" || invoices3151(t, schema+"_staging") != "0" {
		t.Errorf("prod holds %s rows and staging %s; want prod's row kept and staging empty", invoices3151(t, schema), invoices3151(t, schema+"_staging"))
	}
	role := platformQuery2532(t, "SELECT role_name FROM application_run_roles WHERE schema_name = '"+schema+"_staging'")
	dropRolesLater(t, role)
	if role == "" {
		t.Errorf("staging was given no run role of its own")
	}

	refusal := admin.applicationRefused(map[string]any{"command": "set_environment", "application": app, "environment": "staging", "own_schema": true})
	if !strings.Contains(refusal, "runs in schema "+schema+"_staging of its own already") {
		t.Errorf("a second move: %s", refusal)
	}
}

// Criterion 4: manage_application set_environment own_schema=true moves
// staging; the last environment, own_schema=false and a move while a job of
// staging runs are refused, naming why, and move nothing.
func TestIssue3151_TheMoveThroughTheToolAndItsRefusals(t *testing.T) {
	admin := connectFor(t, 6*time.Minute)
	app, schema, id := shared3151(t, admin)

	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"environment": "prod", "own_schema": true}, "prod is application"},
		{map[string]any{"environment": "staging", "own_schema": false}, "never back onto a shared one"},
	} {
		c.args["command"], c.args["application"] = "set_environment", app
		if refusal := admin.applicationRefused(c.args); !strings.Contains(refusal, c.want) {
			t.Errorf("%v: %s; want %q", c.args, refusal, c.want)
		}
	}

	job := endpointName("acc-3151-job")
	part := saveEndpointScript(t, admin, job, stub2709, sample2696)
	admin.application(map[string]any{"command": "add_part", "application": app, "kind": "script", "part_id": part})
	platformQuery2532(t, "INSERT INTO script_runs (id, script_id, script_version_id, status, started_at, locked_until, locked_by, environment) "+
		"SELECT 'acc3151_"+unique1579()+"', s.id, v.id, 'running', NOW(), NOW() + interval '10 minutes', 'acceptance', 'staging' "+
		"FROM scripts s JOIN script_versions v ON v.script_id = s.id WHERE s.id = '"+part+"' LIMIT 1")
	refusal := admin.applicationRefused(map[string]any{"command": "set_environment", "application": app, "environment": "staging", "own_schema": true})
	if !strings.Contains(refusal, "staging was not moved: a job of staging is running ("+job) || !strings.Contains(refusal, "Move it when the job finishes") {
		t.Errorf("a move while a job runs: %s", refusal)
	}
	if got := schemas3151(t, admin, app); got["staging"][1] != "prod" {
		t.Errorf("a refused move moved staging: %v", got)
	}
	platformQuery2532(t, "DELETE FROM script_runs WHERE script_id = '"+part+"' AND locked_by = 'acceptance'")

	moved := admin.application(map[string]any{"command": "set_environment", "application": app, "environment": "staging", "own_schema": true})
	dropRolesLater(t, platformQuery2532(t, "SELECT role_name FROM application_run_roles WHERE application_id = '"+id+"' AND schema_name = '"+schema+"_staging'"))
	if raw, _ := json.Marshal(moved); !strings.Contains(string(raw), `"schema":"`+schema+`_staging"`) {
		t.Errorf("set_environment own_schema answered %s; want staging on %s_staging", raw, schema)
	}
	if invoices3151(t, schema) != "1" {
		t.Errorf("prod's row moved")
	}
}
