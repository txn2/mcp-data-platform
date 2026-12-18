//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3152: a postgres outbox source saved disabled on an
// environment that has never been released is accepted without its outbox
// being read, answering that the check waits for the source to be enabled;
// enabling it before that release is refused naming the outbox; the
// application's page shows the source waiting for the environment's first
// release; the release that creates the table enables it; and a row written
// then reaches the source's handler.
//
// Wire forms: the admin API's POST /api/v1/admin/webhooks/sources takes a
// JSON object whose enabled is a JSON boolean (false here) and whose config
// carries postgres.connection, mode and table as strings and poll_seconds as
// a number; PUT .../sources/{name} takes the same object with enabled true;
// manage_application takes command, application, environment, kind and
// part_id as strings; manage_schema takes command, connection, schema, name,
// up, down and template as strings, capture as a list of strings and version
// as a number. enabled admits no other form.

func sourceDetail3152(t *testing.T, admin *client, name string) map[string]any {
	t.Helper()
	status, out := admin.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading source %s answered %d %v", name, status, out)
	}
	src, _ := out["source"].(map[string]any)
	return src
}

// waiting3152 is what the application's page says the source part waits for.
func waiting3152(t *testing.T, admin *client, app, source string) map[string]any {
	t.Helper()
	status, page := admin.rest(http.MethodGet, "/api/v1/portal/applications/"+app, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the application's page answered %d", status)
	}
	for _, p := range asList(page["parts"]) {
		if p["kind"] == "source" && p["id"] == source {
			w, _ := p["waiting"].(map[string]any)
			return w
		}
	}
	t.Fatalf("the page lists no source part %s: %v", source, page["parts"])
	return nil
}

func TestIssue3152_ASourceSavedBeforeItsTableIsEnabledByTheRelease(t *testing.T) {
	admin := connectFor(t, 6*time.Minute)
	app := app3151(t, admin, "outbox3152", "dev", "prod")
	schema := schema2539(t, "outbox3152")
	ownSchemaLater3151(t, schema+"_dev")
	addSchema2539(admin, app, conn2539, schema)
	migration2539(admin, conn2539, schema, 1, "CREATE TABLE signups (id int PRIMARY KEY, email text NOT NULL)", "DROP TABLE signups")
	schemaCall(admin, schema, map[string]any{"command": "add", "version": 2, "template": "outbox", "capture": []string{"signups"}})

	// Criterion 1: saved disabled on prod's table, which prod's first release
	// creates; the answer says the check waits.
	source := endpointName("acc-3152")
	table := schema + ".outbox"
	pg := map[string]any{"connection": conn2539, "mode": "outbox", "table": table, "poll_seconds": 1}
	body := map[string]any{"name": source, "connection": issue1870Conn, "enabled": false, "config": map[string]any{"input": "postgres", "postgres": pg}}
	status, created := admin.rest(http.MethodPost, "/api/v1/admin/webhooks/sources", jsonBody(t, body))
	if status != http.StatusCreated {
		t.Fatalf("saving the disabled source answered %d %v", status, created)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/webhooks/sources/"+source, http.NoBody) })
	if w := asJSON(created["warnings"]); !strings.Contains(w, "the source is disabled, so its outbox "+table+" on connection "+conn2539+" was not read") ||
		!strings.Contains(w, "it is checked when the source is enabled") {
		t.Errorf("the save answered warnings %s; want the check waiting for the source to be enabled", w)
	}

	// Criterion 2: enabling it before prod's release is refused naming the
	// outbox.
	enable := map[string]any{"enabled": true, "config": map[string]any{"input": "postgres", "postgres": pg}}
	status, refused := admin.rest(http.MethodPut, "/api/v1/admin/webhooks/sources/"+source, jsonBody(t, enable))
	if status == http.StatusOK || !strings.Contains(asJSON(refused), "outbox "+table) {
		t.Errorf("enabling before the release answered %d %v; want a refusal naming %s", status, refused, table)
	}
	if sourceDetail3152(t, admin, source)["enabled"] != false {
		t.Errorf("a refused enable left the source enabled")
	}

	// The page shows the part waiting for prod's first release; a dev
	// release creates dev's table, not prod's, and leaves it waiting.
	script := endpointName("acc-3152-run")
	admin.saveScript(map[string]any{"command": "create", "name": script, "source": echo2408}, nil)
	admin.webhookSet(script, source)
	t.Cleanup(func() {
		admin.webhookOff(script, source)
		admin.callRaw("manage_script", map[string]any{"command": "delete", "name": script})
	})
	admin.application(map[string]any{"command": "add_part", "application": app, "kind": "source", "part_id": source})
	if w := waiting3152(t, admin, app, source); w["table"] != table || w["environment"] != "prod" || w["released"] != false {
		t.Errorf("the page shows the source waiting for %v; want %s in prod, not released", w, table)
	}
	admin.application(map[string]any{"command": "release", "application": app, "note": "signups"})
	if sourceDetail3152(t, admin, source)["enabled"] != false || waiting3152(t, admin, app, source) == nil {
		t.Errorf("a dev release, which does not create prod's table, enabled the source or ended its wait")
	}

	// Criterion 3: prod's first release creates the table and enables the
	// source; enabling it by hand now succeeds; a row reaches the handler.
	admin.application(map[string]any{"command": "promote", "application": app, "environment": "dev"})
	if got := sourceDetail3152(t, admin, source)["enabled"]; got != true {
		t.Fatalf("prod's first release did not enable the source: enabled %v", got)
	}
	if w := waiting3152(t, admin, app, source); w != nil {
		t.Errorf("the page still shows the source waiting: %v", w)
	}
	if status, out := admin.rest(http.MethodPut, "/api/v1/admin/webhooks/sources/"+source, jsonBody(t, enable)); status != http.StatusOK {
		t.Errorf("enabling after the release answered %d %v", status, out)
	}
	listening2408(t, admin, source)
	targetPSQL(t, "INSERT INTO "+schema+".signups VALUES (7, 'ann@example.com')")
	p := payloads2408(t, admin, script, 1)[0]
	row, _ := p["row"].(map[string]any)
	if p["table"] != schema+".signups" || fmt.Sprint(row["id"]) != "7" {
		t.Errorf("the handler's event does not carry the row: %v", p)
	}
}
