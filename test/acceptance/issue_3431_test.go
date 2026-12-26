//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3431: Reconcile says on which connection something was found, and
// removes what the portal can prove is its own.
//
// Wire forms: query strings, and a JSON object with an array of objects of
// strings. No parameter admits a second form.

func TestIssue3431_ALeftoverTableIsCountedAndRemoved(t *testing.T) {
	c := connect(t)
	reference := file2131(t, c, unique1579(), "3431")
	made := queryTable2131(t, register2131(t, c, reference, "acc3431_"+unique1579()))
	left := "acc3431_left_" + unique1579()
	orphan2131(t, c, scratchTable2131(left), location2131(t, c, made))

	connections := "/api/v1/admin/tables/reconcile/connections"
	row := named(rows(t, c.got(connections), "connections"), "name", scratchResourceConnection)
	if row == nil || row["failed"] == true || number(t, row, "leftover") < 1 || number(t, row, "findings") < number(t, row, "leftover") {
		t.Fatalf("the connection says %v", row)
	}
	found := "/api/v1/admin/tables/reconcile?connection=" + scratchResourceConnection
	orphan := named(rows(t, c.got(found), "orphans"), "table", left)
	if orphan == nil || orphan["provable"] != true || asString(under(orphan, "source", "name")) == "" {
		t.Fatalf("the leftover table: %v", orphan)
	}
	out := c.does(http.StatusOK, http.MethodPost, "/api/v1/admin/tables/reconcile", "", map[string]any{
		"connection": scratchResourceConnection, "repair": []any{map[string]any{"action": "drop", "table": left}},
	})
	if done := rows(t, out, "outcomes"); len(done) != 1 || done[0]["done"] != true {
		t.Fatalf("removing it: %v", out)
	}
	if again := named(rows(t, c.got(found), "orphans"), "table", left); again != nil {
		t.Errorf("it is still found: %v", again)
	}
	onlyAdministrators(t, connections, found)
}
