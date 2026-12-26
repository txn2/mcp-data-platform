//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2950: the list of applications says which have problems.
//
// Wire forms: manage_application takes command, application, kind and part_id as
// JSON strings.

// listed2950 is one application's entry in the list, once its status was read
// after this call: a list answers without waiting for a slow one (#3583).
func listed2950(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	asked := time.Now()
	var counts map[string]any
	pollUntil(t, "the counts of "+id, time.Minute, func() (bool, string) {
		for _, a := range listOf(c.call("manage_application", map[string]any{"command": "list"}), "applications") {
			if a["id"] != id && a["name"] != id {
				continue
			}
			counts, _ = a["counts"].(map[string]any)
			at, _ := time.Parse(time.RFC3339Nano, asString(a["counts_read_at"]))
			return a["counts_state"] != "reading" && !at.Before(asked), asJSON(a)
		}
		return false, "the application is not listed"
	})
	return counts
}

// agrees2950 holds an application's counts to what get reports.
func agrees2950(t *testing.T, c *client, app string) map[string]any {
	t.Helper()
	counts, got := listed2950(t, c, app), get2539(c, app)
	blocking := 0
	for _, f := range listOf(got, "findings") {
		if f["blocks"] == true {
			blocking++
		}
	}
	problems, _ := got["problems"].([]any)
	for field, want := range map[string]int{"problems": len(problems), "blocking": blocking, "unreleased": len(listOf(got, "pending"))} {
		if number2588(counts[field]) != want {
			t.Errorf("%s: the list counts %v; get reports %d", field, counts[field], want)
		}
	}
	return counts
}

func TestIssue2950_TheListCountsProblemsAsGetReportsThem(t *testing.T) {
	c, admin := connect(t), connect(t)
	healthy, broken := app2539(t, c, admin, "ok2950"), app2539(t, c, admin, "bad2950")

	script := "acceptance-2950-" + unique1579()
	made := c.call("manage_script", map[string]any{"command": "create", "name": script, "description": "Acceptance #2950.", "source": "def main():\n    \"\"\"Does nothing.\"\"\"\n    platform.result(1)\n\ndef test_result():\n    \"\"\"Checks the result.\"\"\"\n    main()\n    assert.eq(testing.outputs().result, 1)\n"})
	id := asString(made["id"])
	if id == "" {
		inner, _ := made["script"].(map[string]any)
		id = asString(inner["id"])
	}
	c.call("manage_application", map[string]any{"command": "add_part", "application": broken, "kind": "script", "part_id": id})
	c.call("manage_script", map[string]any{"command": "delete", "name": script})

	if n := number2588(agrees2950(t, c, broken)["problems"]); n == 0 {
		t.Error("an application with a deleted part counts no problem")
	}
	counts := agrees2950(t, c, healthy)
	if counts["known"] != true || number2588(counts["problems"])+number2588(counts["blocking"])+number2588(counts["unreleased"]) != 0 {
		t.Errorf("a healthy application: %v", counts)
	}

	// The portal's list carries the same counts, and nothing but counts.
	_, page := c.rest(http.MethodGet, "/api/v1/portal/applications", http.NoBody)
	for _, a := range listOf(page, "applications") {
		if a["name"] == broken || a["id"] == broken {
			if asJSON(a["counts"]) != asJSON(listed2950(t, c, broken)) || strings.Contains(asJSON(a), script) {
				t.Errorf("the portal's entry: %s", asJSON(a))
			}
		}
	}
}

func TestIssue2950_PendingMigrationsAreCountedPerEnvironment(t *testing.T) {
	c, admin := connect(t), connect(t)
	app, schema := app2539(t, c, admin, "mig2950"), schema2539(t, "mig2950")
	addSchema2539(c, app, conn2539, schema)
	migration2539(c, conn2539, schema, 1, "CREATE TABLE a (id int primary key)", "DROP TABLE a")
	pending := listOf(agrees2950(t, c, app), "migrations")
	total := 0
	for _, m := range pending {
		total += number2588(m["pending"])
	}
	if len(pending) == 0 || total == 0 {
		t.Errorf("a migration not yet applied: %v", pending)
	}
}

// appdb2950 saves an application database connection on the target's orders
// database, at the port given.
func appdb2950(t *testing.T, admin *client, conn, port string) {
	t.Helper()
	status, body := admin.rest(http.MethodPut, "/api/v1/admin/connection-instances/appdb/"+conn, jsonBody(t, map[string]any{
		"config": map[string]any{
			"host": "localhost", "port": port, "database": "orders", "user": "orders_app", "password": "orders_secret", "sslmode": "disable", "max_conns": 2,
		},
		"description": "Acceptance #2950",
	}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving the connection answered %d: %v", status, body)
	}
}

func TestIssue2950_AnUnreachableDatabaseReadsAsUnknown(t *testing.T) {
	c, admin := connect(t), connect(t)
	conn := "acc-2950-" + unique1579()
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/appdb/"+conn, http.NoBody) })
	appdb2950(t, admin, conn, targetPort())
	schema := schema2539(t, "down2950")
	forgetSchemaLater(t, conn, schema)
	other, app := app2539(t, c, admin, "up2950"), app2539(t, c, admin, "down2950")
	addSchema2539(c, app, conn, schema)
	migration2539(c, conn, schema, 1, "CREATE TABLE a (id int primary key)", "DROP TABLE a")
	if counts := listed2950(t, c, app); counts["known"] != true {
		t.Fatalf("before: %v", counts)
	}
	// The connection's database moves to where nothing listens; it is put back
	// so that the application's run role can be dropped with it.
	t.Cleanup(func() { appdb2950(t, admin, conn, targetPort()) })
	appdb2950(t, admin, conn, "1")
	if counts := listed2950(t, c, app); counts["known"] != false {
		t.Errorf("with its database unreachable: %v", counts)
	}
	if counts := listed2950(t, c, other); counts["known"] != true {
		t.Errorf("another application beside it: %v", counts)
	}
}
