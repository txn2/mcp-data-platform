//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3243: every function the platform can call is an entry of a
// script, and the application diagram and its findings read the statements
// reached from any of them. A script that answers an endpoint with handle()
// and can also be run by hand with main() is drawn writing what handle()
// writes; the unwritten_table finding no longer names that table; a table no
// entry writes is still reported. The script's Flow tab draws each entry as
// its own start on one page.
//
// What a person sees: the application's Diagram tab draws the write from
// handle(), its findings no longer tell the reader to look for a writer that
// is there, and the script's Flow tab shows "Start: main()" and "Start:
// handle(req)" side by side.
//
// Wire forms: manage_application, manage_schema and manage_script take their
// arguments as JSON strings (version as a JSON number); the diagram route
// takes the application in its path and the version in its query string, and
// the graph route the script id and version in its path. No parameter admits a
// second form.

// shop3243 is an application holding a schema whose migration creates
// signups and ledger and fills neither, with one part seeded from source.
// The part is stored without a draft: handle() is never called by a run, and
// the diagram is read from the source.
func shop3243(t *testing.T, admin *client, label string, source func(schema string) string) (app, schema, scriptID string) {
	t.Helper()
	app = app2539(t, admin, admin, "3243-"+label)
	schema = schema2539(t, "e"+label)
	addSchema2539(admin, app, conn2539, schema)
	migration2539(admin, conn2539, schema, 1,
		"CREATE TABLE signups (email text);\nCREATE TABLE ledger (n int);\n", "DROP TABLE ledger; DROP TABLE signups")
	admin.call("manage_schema", map[string]any{"command": "apply", "connection": conn2539, "schema": schema})
	name := endpointName("acc-3243-" + label)
	created := admin.seedPreGate(t, map[string]any{
		"command": "create", "name": name, "source": source(schema),
		"description": "Acceptance #3243: a script with more than one entry.",
	})
	scriptID, _ = created["id"].(string)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	admin.call("manage_application", map[string]any{"command": "add_part", "application": app, "kind": "script", "part_id": scriptID})
	return app, schema, scriptID
}

// handleAndMain3243 writes signups from handle() and reads signups and ledger
// from main().
func handleAndMain3243(schema string) string {
	return "DB = \"orders\"\nADD = \"INSERT INTO " + schema + ".signups (email) VALUES (:email)\"\n\n" +
		"def handle(req):\n    \"\"\"Adds a signup.\"\"\"\n" +
		"    platform.execute(ADD, connection = DB, params = {\"email\": req[\"json\"][\"email\"]})\n" +
		"    return {\"status\": 201}\n\n" +
		"def main():\n    \"\"\"Counts the signups and the ledger.\"\"\"\n" +
		"    a = platform.query(\"SELECT count(*) AS n FROM " + schema + ".signups\", connection = DB)[\"rows\"]\n" +
		"    b = platform.query(\"SELECT count(*) AS n FROM " + schema + ".ledger\", connection = DB)[\"rows\"]\n" +
		"    platform.result([a, b])\n"
}

// unwritten3243 is the table nodes manage_application get reports unwritten.
func unwritten3243(c *client, app string) map[string]string {
	out := map[string]string{}
	for _, f := range asList(get2539(c, app)["findings"]) {
		if f["kind"] == "unwritten_table" {
			node, _ := f["node"].(string)
			msg, _ := f["message"].(string)
			out[node] = msg
		}
	}
	return out
}

func table3243(schema, table string) string { return "table:" + conn2539 + "/" + schema + "." + table }

// TestIssue3243_HandleBesideMainIsNotReportedUnwritten: manage_application get
// on an application with a script of the issue's shape has no unwritten_table
// finding for the table its handle() writes, and still reports the table no
// entry writes.
func TestIssue3243_HandleBesideMainIsNotReportedUnwritten(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	app, schema, _ := shop3243(t, admin, "both", handleAndMain3243)
	found := unwritten3243(admin, app)
	if msg, ok := found[table3243(schema, "signups")]; ok {
		t.Errorf("the table handle() writes is reported unwritten: %s", msg)
	}
	if _, ok := found[table3243(schema, "ledger")]; !ok {
		t.Errorf("ledger, which no entry writes and no migration fills, is not reported: %v", found)
	}
}

// TestIssue3243_TheDiagramDrawsTheWriteAndTheRead: the application diagram
// links the script to signups as a write and as a read.
func TestIssue3243_TheDiagramDrawsTheWriteAndTheRead(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	app, schema, id := shop3243(t, admin, "links", handleAndMain3243)
	got := links2540(diagram2540(t, admin, app, "?version=latest"))
	for _, kind := range []string{"writes", "reads"} {
		want := "script:" + id + " " + kind + " " + table3243(schema, "signups")
		if !contains2540(got, want) {
			t.Errorf("the diagram lacks %q: %v", want, got)
		}
	}
}

// TestIssue3243_MainAloneAndHandleAloneAnswerAsBefore: a script with main()
// alone that only reads signups leaves it reported; one with handle() alone
// that writes it leaves it unreported.
func TestIssue3243_MainAloneAndHandleAloneAnswerAsBefore(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	app, schema, _ := shop3243(t, admin, "main", func(schema string) string {
		return "def main():\n    \"\"\"Counts the signups.\"\"\"\n" +
			"    platform.result(platform.query(\"SELECT count(*) AS n FROM " + schema + ".signups\", connection = \"orders\")[\"rows\"])\n"
	})
	if _, ok := unwritten3243(admin, app)[table3243(schema, "signups")]; !ok {
		t.Errorf("a main() that only reads signups leaves it unreported")
	}

	app, schema, id := shop3243(t, admin, "handle", func(schema string) string {
		return "def handle(req):\n    \"\"\"Adds a signup.\"\"\"\n" +
			"    platform.execute(\"INSERT INTO " + schema + ".signups (email) VALUES ('a')\", connection = \"orders\")\n" +
			"    return {\"status\": 201}\n"
	})
	if msg, ok := unwritten3243(admin, app)[table3243(schema, "signups")]; ok {
		t.Errorf("a handle() alone that writes signups has it reported: %s", msg)
	}
	want := "script:" + id + " writes " + table3243(schema, "signups")
	if got := links2540(diagram2540(t, admin, app, "?version=latest")); !contains2540(got, want) {
		t.Errorf("the diagram lacks %q: %v", want, got)
	}
}

// TestIssue3243_AFormBesideMainIsRead: a form script (form_spec, form_submit)
// that also has a main() is read through form_submit too.
func TestIssue3243_AFormBesideMainIsRead(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	app, schema, id := shop3243(t, admin, "form", func(schema string) string {
		return "def form_spec(req):\n    \"\"\"The signup form.\"\"\"\n    return {\"fields\": [{\"name\": \"email\", \"type\": \"text\"}]}\n\n" +
			"def form_submit(req, values):\n    \"\"\"Files the signup.\"\"\"\n" +
			"    platform.execute(\"INSERT INTO " + schema + ".signups (email) VALUES (:email)\", connection = \"orders\", params = {\"email\": values[\"email\"]})\n" +
			"    return None\n\n" +
			"def main():\n    \"\"\"Counts the signups.\"\"\"\n" +
			"    platform.result(platform.query(\"SELECT count(*) AS n FROM " + schema + ".signups\", connection = \"orders\")[\"rows\"])\n"
	})
	if msg, ok := unwritten3243(admin, app)[table3243(schema, "signups")]; ok {
		t.Errorf("the table form_submit() writes is reported unwritten: %s", msg)
	}
	want := "script:" + id + " writes " + table3243(schema, "signups")
	if got := links2540(diagram2540(t, admin, app, "?version=latest")); !contains2540(got, want) {
		t.Errorf("the diagram lacks %q: %v", want, got)
	}
}

// TestIssue3243_TheFlowTabDrawsEachEntryAsItsOwnStart: the script's graph, as
// the Flow tab reads it, has one start for main() and one for handle(req), and
// both steps are drawn.
func TestIssue3243_TheFlowTabDrawsEachEntryAsItsOwnStart(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	_, schema, id := shop3243(t, admin, "flow", handleAndMain3243)
	g := portalGraph1906(t, admin, id, 1)
	structure, _ := g.raw["structure"].(map[string]any)
	var starts []string
	for _, n := range asList(structure["nodes"]) {
		if n["kind"] == "start" {
			starts = append(starts, fmt.Sprint(n["label"]))
		}
	}
	if strings.Join(starts, "|") != "main()|handle(req)" {
		t.Errorf("the Flow tab's starts are %v, want main() and handle(req)", starts)
	}
	write := g.titled(t, "Write orders")
	if !strings.Contains(fmt.Sprint(write["subtitle"]), "signups") {
		t.Errorf("handle()'s write is not drawn: %v (schema %s)", write, schema)
	}
}
