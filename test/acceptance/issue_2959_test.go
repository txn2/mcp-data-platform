//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2959: a script's test on a throwaway database reads a query
// in pages with query_iter, and the script saves.
//
// Wire forms: manage_schema takes command, connection, schema, name and up as
// strings and version as an integer; manage_script takes command, name and
// source as strings. Every call below sends those JSON types, and no parameter
// admits a second form.

// numbers2959 is a schema whose migrations make an empty numbers table.
func numbers2959(t *testing.T, c *client) string {
	t.Helper()
	schema := "acc2959_" + unique1579()
	holdSchema(t, c, conn2404, schema)
	schemaCall(c, schema, map[string]any{
		"command": "add", "version": 1, "name": "numbers", "up": "CREATE TABLE numbers (n int PRIMARY KEY)",
	})
	return schema
}

// save2959 saves source as a new script, whose tests must pass, and removes it
// when the criterion ends.
func save2959(t *testing.T, c *client, name, source string) {
	t.Helper()
	out := c.call("manage_script", map[string]any{"command": "create", "name": name, "source": source, "description": "Acceptance #2959"})
	t.Cleanup(func() { c.call("manage_script", map[string]any{"command": "delete", "name": name}) })
	if out["name"] != name && out["id"] == nil {
		t.Fatalf("the script did not save: %v", out)
	}
	left := strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM pg_database WHERE datname LIKE 'mcpc\\_%'"))
	if left != "0" {
		t.Errorf("%s test databases are left on the server after the save", left)
	}
}

// script2959 sums the numbers with body, and tests it over 25 rows read 10 at
// a time. The second test leaves its cursor open after one row.
func script2959(schema, body, open string) string {
	return `def total():
    """Every number, in order."""
    seen = []
` + body + `
    return seen

def main():
    """Reads every number."""
    return len(total())

def fill():
    """Makes the table and its rows."""
    testing.database("` + conn2404 + `", schemas=["` + schema + `"])
    platform.execute("INSERT INTO ` + schema + `.numbers SELECT generate_series(1, 25)", connection="` + conn2404 + `")

def test_every_row_is_read():
    """Checks it."""
    fill()
    assert.eq(total(), list(range(1, 26)))
    assert.eq(main(), 25)

def test_a_cursor_left_open():
    """Checks it."""
    fill()
` + open + `
`
}

func TestIssue2959_QueryIterReadsEveryPageInATest(t *testing.T) {
	admin := connect(t)
	schema := numbers2959(t, admin)
	iter := `platform.query_iter("` + conn2404 + `", "SELECT n FROM ` + schema + `.numbers ORDER BY n", page_rows = 10)`
	save2959(t, admin, "acceptance-2959-iter-"+unique1579(), script2959(schema,
		"    for row in "+iter+":\n        seen.append(row[\"n\"])",
		"    for row in "+iter+":\n        assert.eq(row[\"n\"], 1)\n        break"))
}

func TestIssue2959_TransactionQueryIterReadsEveryPageInATest(t *testing.T) {
	admin := connect(t)
	schema := numbers2959(t, admin)
	iter := `tx.query_iter("SELECT n FROM ` + schema + `.numbers ORDER BY n", page_rows=10)`
	in := func(body string) string {
		return "    def read(tx):\n        \"\"\"Reads them.\"\"\"\n        for row in " + iter + ":\n" + body + "\n    platform.transaction(\"" + conn2404 + "\", read)"
	}
	save2959(t, admin, "acceptance-2959-tx-"+unique1579(), script2959(schema,
		in("            seen.append(row[\"n\"])"), in("            assert.eq(row[\"n\"], 1)\n            break")))
}
