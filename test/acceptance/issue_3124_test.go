//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3124: a JSON string a script built with json.encode, bound
// where an application database statement expects json or jsonb, arrives as
// the document it encodes; a failed statement names the server's message.
//
// Wire forms: manage_script takes command, name and source as strings and
// allow_writes as a boolean. The bound values are a JSON string, a dict and a
// list in the script source, each passed to platform.query or
// platform.execute as params.

const conn3124 = "orders"

// typeOf3124 runs one draft printing jsonb_typeof of the given SQL expression
// bound to the given Starlark value, and returns what it printed.
func typeOf3124(t *testing.T, c *client, expr, value string) string {
	t.Helper()
	ran := draft2428(c, "acceptance-3124-typeof", `
def main():
    """Prints the JSON type the bound value arrives as."""
    res = platform.query("SELECT jsonb_typeof(`+expr+`) AS t", connection = "`+conn3124+`", params = {"v": `+value+`})
    print(res["rows"][0]["t"])
`, false)
	if ran["status"] != "succeeded" {
		t.Fatalf("the draft failed: %v", ran)
	}
	log, _ := ran["log"].(string)
	return strings.TrimSpace(log)
}

func TestIssue3124_AnEncodedStringCastToJsonbIsTheDocument(t *testing.T) {
	c := connect(t)
	encoded := `json.encode([{"sku": "A1"}, {"sku": "B2"}])`
	if got := typeOf3124(t, c, "CAST(:v AS jsonb)", encoded); got != "array" {
		t.Errorf("CAST(:items AS jsonb) of a json.encode string is %q, want array", got)
	}
	if got := typeOf3124(t, c, "CAST(:v AS jsonb)", `{"k": "v"}`); got != "object" {
		t.Errorf("a dict is %q, want object", got)
	}
	if got := typeOf3124(t, c, "CAST(:v AS jsonb)", `["a", 1]`); got != "array" {
		t.Errorf("a list is %q, want array", got)
	}
	if got := typeOf3124(t, c, "CAST(CAST(:v AS jsonb) #>> '{}' AS jsonb)", encoded); got != "array" {
		t.Errorf("the #>> '{}' workaround now reads %q, want array", got)
	}
}

func TestIssue3124_FiveHundredRowsInsertFromOneParameter(t *testing.T) {
	c := connect(t)
	schema := "acc3124_" + unique1579()
	holdSchema(t, c, conn3124, schema)
	c.call("manage_schema", map[string]any{
		"command": "add", "connection": conn3124, "schema": schema, "version": 1, "name": "stock",
		"up": "CREATE TABLE stock (sku text PRIMARY KEY, qty int NOT NULL)",
	})
	c.call("manage_schema", map[string]any{"command": "apply", "connection": conn3124, "schema": schema})
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })

	ran := draft2428(c, "acceptance-3124-bulk", `
def main():
    """Inserts 500 rows from one JSON parameter."""
    rows = [{"sku": "sku-%d" % i, "qty": i} for i in range(500)]
    res = platform.execute("""INSERT INTO `+schema+`.stock (sku, qty)
SELECT sku, qty FROM jsonb_to_recordset(CAST(:rows AS jsonb)) AS r(sku text, qty int)""",
        connection = "`+conn3124+`", params = {"rows": json.encode(rows)})
    print(res)
`, true)
	if ran["status"] != "succeeded" {
		t.Fatalf("the bulk insert failed: %v", ran)
	}
	if got := strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM "+schema+".stock")); got != "500" {
		t.Fatalf("stock holds %s rows, want 500", got)
	}
}

func TestIssue3124_AFailedStatementNamesTheServersMessage(t *testing.T) {
	c := connect(t)
	ran := draft2428(c, "acceptance-3124-22023", `
def main():
    """Reads an object as a record set, which PostgreSQL refuses."""
    platform.query("SELECT * FROM jsonb_to_recordset(CAST(:doc AS jsonb)) AS r(a int)",
        connection = "`+conn3124+`", params = {"doc": {"a": 1}})
`, false)
	if ran["status"] == "succeeded" {
		t.Fatalf("the statement was not refused: %v", ran)
	}
	text := asJSON(ran)
	if !strings.Contains(text, "22023") || !strings.Contains(text, "cannot call jsonb_to_recordset on a non-array") {
		t.Errorf("the script's error does not name SQLSTATE 22023 with the server's message: %s", text)
	}
}
