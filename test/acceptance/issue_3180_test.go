//go:build integration

package acceptance

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3180: a migration PostgreSQL refuses is answered with what
// it said, the statement that failed and, where an object does not exist on
// the test database, the extensions it lacks. The words reach the person or
// agent running the migration, in the tool, on the connection page and in the
// release and promote dialogs, and are kept nowhere: the audit row, the
// migration's history, releases, approvals and the log name the SQLSTATE.
//
// Wire forms: manage_schema takes command, connection, schema, name, up and
// down as JSON strings, version and to_version as numbers and user_agreed as
// a boolean; manage_application takes command, application, environment and
// note as strings. The portal's plan and promote routes take no body, and its
// release route a JSON object whose note is a string. None admits another
// form.

// refusal3180 is a refused manage_schema call's two readings: the sentence
// that is kept, and the words only its caller gets ("" when not given).
type refusal3180 struct {
	kept, said string
	failure    map[string]any
}

func refused3180(t *testing.T, c *client, conn, schema string, args map[string]any) refusal3180 {
	t.Helper()
	params := map[string]any{"connection": conn, "schema": schema}
	maps.Copy(params, args)
	res, text, err := c.callRaw("manage_schema", params)
	if err != nil || !res.IsError {
		t.Fatalf("manage_schema %v was not refused: %v %s", args["command"], err, text)
	}
	out := refusal3180{kept: text, failure: asMap(asMap(res.StructuredContent)["failure"])}
	var rest []string
	for _, block := range res.Content[1:] {
		if tc, ok := block.(*mcp.TextContent); ok {
			rest = append(rest, tc.Text)
		}
	}
	out.said = strings.Join(rest, "\n")
	return out
}

// holds3180 fails for each of parts text does not hold.
func holds3180(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s does not hold %q: %s", what, part, text)
		}
	}
}

// add3180 is a migration to add.
func add3180(version int, up, down string) map[string]any {
	return map[string]any{"command": "add", "version": version, "name": fmt.Sprintf("m%d", version), "up": up, "down": down}
}

// kept3180 is everything the platform keeps of a refused call, read after
// the audit row naming state is written: the log is written before it.
// Arguments are apart: a migration's SQL is what its add was called with.
func kept3180(t *testing.T, start time.Time, tool, state string) (kept, arguments map[string]string) {
	t.Helper()
	waitFor(t, "the audit row of the refused "+tool+" naming SQLSTATE "+state, func() (bool, string) {
		errs := platformText2539(t, `SELECT coalesce(string_agg(error_message, E'\n'), '') FROM audit_logs
			WHERE timestamp >= $1 AND tool_name = $2 AND NOT success`, start, tool)
		return strings.Contains(errs, "SQLSTATE "+state), errs
	})
	return map[string]string{
			"the audit rows' errors": platformText2539(t, `SELECT coalesce(string_agg(error_message, E'\n'), '') FROM audit_logs WHERE timestamp >= $1`, start),
			"the migrations' history": platformText2539(t, `SELECT coalesce(string_agg(row_to_json(e)::text, E'\n'), '') FROM appdb_migration_events e
				WHERE e.at >= $1`, start),
			"the releases":  platformText2539(t, `SELECT coalesce(string_agg(row_to_json(r)::text, E'\n'), '') FROM application_releases r`),
			"the approvals": platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM approval_requests a WHERE a.created_at >= $1`, start),
			"the log":       platformLogs2709(t),
		}, map[string]string{
			"the audit rows":   platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a WHERE a.timestamp >= $1`, start),
			"the call records": platformText2539(t, `SELECT coalesce(string_agg(row_to_json(c)::text, E'\n'), '') FROM call_records c WHERE c.created_at >= $1`, start),
		}
}

// nothingKept3180 fails when the server's words are kept anywhere, or the
// failed statement anywhere but the arguments of the add that sent it.
func nothingKept3180(t *testing.T, start time.Time, tool, state string, words map[string]string, statement string) {
	t.Helper()
	kept, arguments := kept3180(t, start, tool, state)
	for where, sink := range arguments {
		noCanary(t, where, []byte(sink), words)
	}
	all := maps.Clone(words)
	all["statement"] = statement
	for where, sink := range kept {
		noCanary(t, where, []byte(sink), all)
	}
}

// TestIssue3180_AnAddNamesWhatTheServerSaid: a view over a column that does
// not exist names the column, the migration and the statement's first line,
// and the call's records hold the SQLSTATE alone. A caller who may not read
// the schema's migrations gets that sentence and nothing more.
func TestIssue3180_AnAddNamesWhatTheServerSaid(t *testing.T) {
	start := time.Now().UTC()
	admin := connect(t)
	stamp := unique1579()
	schema := schema2404(t, "said")
	schemaCall(admin, schema, add3180(1, "CREATE TABLE parcels (id int PRIMARY KEY, promised_at date)", "DROP TABLE parcels"))

	column := "shipped_" + stamp
	view := "CREATE VIEW late_parcels AS SELECT id FROM parcels WHERE " + column + " > promised_at"
	bad := add3180(2, "ALTER TABLE parcels ADD COLUMN note text;\n"+view+"\n  AND id > 0;\nCOMMENT ON TABLE parcels IS 'sent'", "DROP VIEW late_parcels;\nALTER TABLE parcels DROP COLUMN note")
	message := `column "` + column + `" does not exist`

	got := refused3180(t, admin, conn2404, schema, bad)
	holds3180(t, "what add said", got.said, "migration 2 failed: statement 2 of 3 (42703, undefined_column)", message, view)
	holds3180(t, "the sentence that is kept", got.kept, "42703", "undefined_column")
	if strings.Contains(got.said, "AND id > 0") {
		t.Errorf("more than the statement's first line: %s", got.said)
	}
	if fmt.Sprint(got.failure["migration"]) != "2" || fmt.Sprint(got.failure["statement"]) != "2" || fmt.Sprint(got.failure["statements"]) != "3" ||
		got.failure["message"] != message || got.failure["sql"] != view || got.failure["sqlstate"] != "42703" {
		t.Errorf("the structured failure: %v", got.failure)
	}

	other := refused3180(t, connectAs(t, owner2404), conn2404, schema, bad)
	if other.said != "" || other.failure != nil || strings.Contains(other.kept, column) {
		t.Errorf("a caller who may not read the schema's migrations got %+v", other)
	}
	holds3180(t, "what that caller gets", other.kept, "42703")

	nothingKept3180(t, start, "manage_schema", "42703", map[string]string{"message": message}, view)
}

// TestIssue3180_AMissingExtensionIsNamed: a type from an extension the
// connection's database has and its test server's has not is refused naming
// the extension.
func TestIssue3180_AMissingExtensionIsNamed(t *testing.T) {
	admin := connect(t)
	schema := schema2404(t, "ext")
	if strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM pg_extension WHERE extname = 'citext'")) == "0" {
		targetPSQL(t, "CREATE EXTENSION citext SCHEMA public")
		t.Cleanup(func() { targetPSQL(t, "DROP EXTENSION IF EXISTS citext") })
	}
	got := refused3180(t, admin, conn2404, schema, add3180(1, "CREATE TABLE people (email public.citext)", "DROP TABLE people"))
	holds3180(t, "what add said", got.said, "migration 1 failed: statement 1 of 1 (42704, undefined_object)", `type "public.citext" does not exist`)
	_, list, _ := strings.Cut(got.said, "Extensions "+conn2404+" has and the test database does not: ")
	if !strings.Contains(list, "citext") || !strings.Contains(asJSON(got.failure["missing_extensions"]), `"citext"`) {
		t.Errorf("the refusal does not name the extension: %s %v", got.said, got.failure)
	}

	// Another kind of failure reads no extension.
	got = refused3180(t, admin, conn2404, schema, add3180(1, "CREATE TABLE people (id int, id int)", "DROP TABLE people"))
	if strings.Contains(got.said, "Extensions ") || got.failure["missing_extensions"] != nil {
		t.Errorf("a duplicate column lists extensions: %+v", got)
	}
}

// doubled3180 fills a table on the target, outside the platform, with two
// rows whose mark a unique index refuses, and answers the mark.
func doubled3180(t *testing.T, table string) string {
	t.Helper()
	mark := "order-" + unique1579() + "@example.com"
	targetPSQL(t, "INSERT INTO "+table+" (id, mark) VALUES (1, '"+mark+"'), (2, '"+mark+"')")
	return mark
}

const (
	marked3180     = "CREATE TABLE parcels (id int PRIMARY KEY, mark text)"
	uniqueMark3180 = "CREATE UNIQUE INDEX parcels_mark ON parcels (mark)"
)

// words3180 are what the server says of uniqueMark3180 over mark, as the
// sinks are searched for them.
func words3180(mark string) map[string]string {
	return map[string]string{
		"message": `could not create unique index "parcels_mark"`,
		"detail":  "Key (mark)=(" + mark + ") is duplicated.",
		"value":   mark,
	}
}

func ledger3180(t *testing.T, schema string) string {
	t.Helper()
	return strings.TrimSpace(targetPSQL(t, "SELECT coalesce(string_agg(version::text, ',' ORDER BY version), '') FROM mcp_schema.migrations WHERE schema_name = '"+schema+"'"))
}

// TestIssue3180_AFailedApplyAndDownAnswerWithTheServersWords: a failing apply
// and a failing down answer with the server's message, detail and hint, leave
// the ledger as it was, and leave the words in no record. The connection
// page's Plan shows an administrator the same; a plan through the tool, which
// runs on the live rows and needs no grant, answers the sentence alone.
func TestIssue3180_AFailedApplyAndDownAnswerWithTheServersWords(t *testing.T) {
	start := time.Now().UTC()
	admin := connect(t)
	schema := schema2404(t, "apply")
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	schemaCall(admin, schema, add3180(1, marked3180, "DROP TABLE parcels"))
	schemaCall(admin, schema, map[string]any{"command": "apply"})
	mark := doubled3180(t, schema+".parcels")
	schemaCall(admin, schema, add3180(2, uniqueMark3180, "DROP INDEX parcels_mark"))
	words := words3180(mark)

	got := refused3180(t, admin, conn2404, schema, map[string]any{"command": "apply"})
	holds3180(t, "what apply said", got.said, "migration 2 failed: statement 1 of 1 (23505, unique_violation)",
		words["message"], "DETAIL: "+words["detail"], uniqueMark3180)
	if strings.Contains(got.said, "Extensions ") || strings.Contains(got.kept, mark) {
		t.Errorf("apply answered %+v", got)
	}
	if applied := ledger3180(t, schema); applied != "1" {
		t.Errorf("after the failed apply the ledger holds %q, want 1 alone", applied)
	}
	if history := asJSON(schemaCall(admin, schema, map[string]any{"command": "history"})); !strings.Contains(history, "23505") {
		t.Errorf("the history does not name the failure: %s", history)
	}

	planned := refused3180(t, connectAs(t, owner2404), conn2404, schema, map[string]any{"command": "plan"})
	if planned.said != "" || planned.failure != nil || strings.Contains(planned.kept, mark) {
		t.Errorf("a plan answered a live row's value: %+v", planned)
	}
	status, page := admin.rest(http.MethodPost, appdbPath(conn2404, "/migrations/plan?schema="+schema), http.NoBody)
	f := asMap(page["failure"])
	if status != http.StatusBadRequest || f["message"] != words["message"] || f["detail"] != words["detail"] || f["sql"] != uniqueMark3180 || fmt.Sprint(f["migration"]) != "2" {
		t.Errorf("the connection page's Plan answered %d %v", status, page)
	}
	holds3180(t, "the plan's summary", asString(page["detail"]), "23505")
	if strings.Contains(asString(page["detail"]), mark) {
		t.Errorf("the plan's summary holds the value: %v", page["detail"])
	}

	targetPSQL(t, "CREATE VIEW "+schema+".parcels_seen AS SELECT id FROM "+schema+".parcels")
	down := refused3180(t, admin, conn2404, schema, map[string]any{"command": "down", "to_version": 0})
	holds3180(t, "what down said", down.said, "migration 1 failed: statement 1 of 1 (2BP01, dependent_objects_still_exist)",
		"DETAIL: view ", "parcels_seen", "HINT: Use DROP ... CASCADE", "DROP TABLE parcels")
	if applied := ledger3180(t, schema); applied != "1" {
		t.Errorf("after the failed down the ledger holds %q, want 1", applied)
	}

	words["hint"], words["dependent"] = "Use DROP ... CASCADE to drop the dependent objects too.", "parcels_seen"
	nothingKept3180(t, start, "manage_schema", "2BP01", words, uniqueMark3180)
}

// TestIssue3180_ReleaseAndPromoteShowTheServersWords: the portal's release
// and promote answer the person with the database's account of a migration
// that failed and which stay applied; nothing is released, and no release,
// approval, audit row, history or log holds the words.
// An approval an administrator gave for an agent's promote carries none out.
func TestIssue3180_ReleaseAndPromoteShowTheServersWords(t *testing.T) {
	start := time.Now().UTC()
	admin := connectFor(t, 6*time.Minute)
	app := app2539(t, admin, admin, "acc3180")
	schema := schema2539(t, "acc3180")
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+schema+"_dev CASCADE") })
	forgetSchemaLater(t, conn2539, schema+"_dev")
	addSchema2539(admin, app, conn2539, schema)
	migration2539(admin, conn2539, schema, 1, marked3180, "DROP TABLE parcels")
	admin.application(map[string]any{"command": "release", "application": app, "note": "the table"})
	admin.application(map[string]any{"command": "add_environment", "application": app, "environment": "dev"})
	devMark, mark := doubled3180(t, schema+"_dev.parcels"), doubled3180(t, schema+".parcels")
	devWords, words := words3180(devMark), words3180(mark)
	migration2539(admin, conn2539, schema, 2, uniqueMark3180, "DROP INDEX parcels_mark")

	// A release applies to dev, the first environment, and meets its rows.
	base := "/api/v1/portal/applications/" + app
	status, got := admin.rest(http.MethodPost, base+"/release", jsonBody(t, map[string]any{"note": "unique marks"}))
	shows3180(t, "the release", status, got, devWords)
	if applied := ledger3180(t, schema+"_dev"); applied != "1" {
		t.Errorf("after the refused release dev's ledger holds %q, want 1", applied)
	}

	// With dev's rows gone it releases, and the promote meets prod's.
	targetPSQL(t, "DELETE FROM "+schema+"_dev.parcels")
	admin.application(map[string]any{"command": "release", "application": app, "note": "unique marks"})
	status, got = admin.rest(http.MethodPost, base+"/environments/dev/promote", http.NoBody)
	shows3180(t, "the promote", status, got, words)

	admin.application(map[string]any{"command": "set_environment", "application": app, "environment": "prod", "who_may_release": "people"})
	promote := map[string]any{"command": "promote", "application": app, "environment": "dev"}
	decideInPortal2643(t, requestIn2643(t, admin.applicationRefused(promote)))
	holds3180(t, "the approved promote", admin.applicationRefused(promote), "nothing was promoted", "23505")
	if applied := ledger3180(t, schema); applied != "1" {
		t.Errorf("after the refused promotes prod's ledger holds %q, want 1", applied)
	}
	words["dev value"] = devMark
	nothingKept3180(t, start, "manage_application", "23505", words, uniqueMark3180)
}

// shows3180 fails unless a portal answer is uniqueMark3180's refusal with
// nothing left applied.
func shows3180(t *testing.T, what string, status int, got map[string]any, words map[string]string) {
	t.Helper()
	f := asMap(got["failure"])
	if status != http.StatusUnprocessableEntity || f["message"] != words["message"] || f["detail"] != words["detail"] || f["sql"] != uniqueMark3180 {
		t.Errorf("%s answered %d %v", what, status, got)
	}
	if left, ok := got["stays_applied"].([]any); !ok || len(left) != 0 {
		t.Errorf("%s says %v stays applied, want []", what, got["stays_applied"])
	}
	holds3180(t, what+"'s summary", asString(got["detail"]), "23505")
	if strings.Contains(asString(got["detail"]), words["value"]) {
		t.Errorf("%s's summary holds the value: %v", what, got["detail"])
	}
}
