//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3165: a script is told when its connection's statement
// ceiling applied. manage_script help lists each application database's
// ceiling and where it is set, and only those the caller may use; a
// platform.execute asking for 600 seconds on a 30 second connection answers
// timeout_capped_by 30; a statement past the ceiling fails naming the ceiling
// and the setting; and the effective connection answer the portal's page reads
// carries both limits. Never in the error: a parameter's value, the
// connection's host or its password.
//
// Wire forms: timeout_seconds is a script argument, an integer; on_error is a
// string; manage_script takes command, name and source as strings and
// allow_writes as a boolean; the admin connection route takes a JSON object,
// statement_timeout a string. No parameter admits a second form.

// conn3165 saves an application database whose statements stop at timeout.
func conn3165(t *testing.T, admin *client, timeout string) string {
	t.Helper()
	conn := "acc-3165-" + unique1579()
	path := "/api/v1/admin/connection-instances/appdb/" + conn
	if status, body := admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{
		"description": "Acceptance #3165", "config": map[string]any{
			"host": "localhost", "port": targetPort(), "database": "orders", "user": "orders_app", "password": "orders_secret",
			"sslmode": "disable", "max_conns": 4, "statement_timeout": timeout, "max_rows": 25,
		},
	})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving connection %s answered %d: %v", conn, status, body)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, path, http.NoBody) })
	return conn
}

// helpLimits3165 is the limits manage_script help reports to c, and the
// statement limits in it by connection.
func helpLimits3165(c *client) (limits map[string]any, byConn map[string]map[string]any) {
	c.t.Helper()
	limits = asMap(c.call("manage_script", map[string]any{"command": "help"})["limits"])
	byConn = map[string]map[string]any{}
	for _, l := range asList(limits["appdb_statement_limits"]) {
		byConn[fmt.Sprint(l["connection"])] = l
	}
	return limits, byConn
}

func TestIssue3165_HelpAndTheConnectionAnswerShowTheCeiling(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	conn := conn3165(t, admin, "2m")
	want := map[string]map[string]any{
		"orders": {"statement_timeout_seconds": 30.0, "statement_timeout_source": "default", "max_rows": 1000.0, "max_rows_source": "default"},
		conn:     {"statement_timeout_seconds": 120.0, "statement_timeout_source": "connection", "max_rows": 25.0, "max_rows_source": "connection"},
	}
	matches := func(got map[string]any, want map[string]any) bool {
		for k, v := range want {
			if got[k] != v {
				return false
			}
		}
		return got != nil
	}
	for name, limits := range want {
		waitFor(t, name+"'s ceiling in help", func() (bool, string) {
			_, byConn := helpLimits3165(admin)
			return matches(byConn[name], limits), asJSON(byConn)
		})
		waitFor(t, name+"'s ceiling in the connection answer", func() (bool, string) {
			status, raw := admin.restText("/api/v1/admin/connection-instances/effective")
			var conns []map[string]any
			if status != http.StatusOK || json.Unmarshal([]byte(raw), &conns) != nil {
				return false, fmt.Sprintf("%d %s", status, raw)
			}
			for _, c := range conns {
				if c["kind"] == "appdb" && c["name"] == name {
					return matches(c, limits), asJSON(c)
				}
				if _, has := c["statement_timeout_seconds"]; has && c["kind"] != "appdb" {
					return false, "a connection of another kind carries a statement ceiling: " + asJSON(c)
				}
			}
			return false, "not listed"
		})
	}
	limits, _ := helpLimits3165(admin)
	if note := fmt.Sprint(limits["note"]); !strings.Contains(note, "statement_timeout_seconds") || !strings.Contains(note, "timeout_capped_by") {
		t.Errorf("help's note does not explain the ceiling: %s", note)
	}

	// The ingestion service's persona may not use the order system, so help
	// names it nowhere in the limits.
	ingest := connectAs(t, ingestKey2428)
	if limits, byConn := helpLimits3165(ingest); byConn["orders"] != nil || byConn["orders-ro"] != nil {
		t.Errorf("help lists a connection the caller may not use: %s", asJSON(limits["appdb_statement_limits"]))
	}
}

func TestIssue3165_ACappedStatementSaysSo(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	draft := draft2428(admin, "acc-3165-capped", `def main():
    """Asks for more time than the connection allows, and for less."""
    sql = "UPDATE orders SET total = total WHERE false"
    print("execute", platform.execute(sql, connection = "orders", timeout_seconds = 600).get("timeout_capped_by"))
    print("less", platform.execute(sql, connection = "orders", timeout_seconds = 5).get("timeout_capped_by"))
    print("unasked", platform.execute(sql, connection = "orders").get("timeout_capped_by"))
    print("query", platform.query("SELECT 1 AS n", connection = "orders", timeout_seconds = 600).get("timeout_capped_by"))
    platform.transaction("orders", lambda tx: print("tx", tx.execute(sql, timeout_seconds = 600).get("timeout_capped_by")))
`, true)
	log := fmt.Sprint(draft["log"])
	for _, line := range []string{"execute 30\n", "less None\n", "unasked None\n", "query 30\n", "tx 30\n"} {
		if !strings.Contains(log, line) {
			t.Errorf("the draft did not print %q: %v", line, draft)
		}
	}
}

func TestIssue3165_AStatementPastTheCeilingNamesIt(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	conn := conn3165(t, admin, "1s")
	const canary = "canary-3165-value"
	sentence := "Stopped at 1 second, the longest a statement may run on " + conn + ". The script asked for 600 seconds. " +
		"An administrator can raise Statement timeout (statement_timeout) on the connection, up to 10 minutes."
	var failed map[string]any
	waitFor(t, "the connection on the replica that drafts", func() (bool, string) {
		failed = draft2428(admin, "acc-3165-slow", fmt.Sprintf(`def main():
    """Runs past the connection's ceiling."""
    platform.execute(
        "SELECT pg_sleep(30), :v::text",
        connection = %q,
        params = {"v": %q},
        timeout_seconds = 600,
    )
`, conn, canary), true)
		return strings.Contains(fmt.Sprint(failed["error"]), "57014"), asJSON(failed)
	})
	errText := fmt.Sprint(failed["error"])
	if failed["status"] != "failed" || !strings.Contains(errText, sentence) {
		t.Errorf("the run's error does not name the ceiling and the setting:\n%s", errText)
	}
	for _, never := range []string{canary, "orders_secret", "localhost", "127.0.0.1", "orders_app"} {
		if strings.Contains(errText, never) {
			t.Errorf("the run's error carries %q:\n%s", never, errText)
		}
	}

	returned := draft2428(admin, "acc-3165-returned", fmt.Sprintf(`def main():
    """Reads the failure of a statement that asked for no timeout."""
    out = platform.query("SELECT pg_sleep(30)", connection = %q, on_error = "return")
    print(out["error"]["timeout_capped_by"], out["error"]["message"])
`, conn), true)
	if log := fmt.Sprint(returned["log"]); !strings.Contains(log, "1 ") || !strings.Contains(log, "Stopped at 1 second") || strings.Contains(log, "The script asked for") {
		t.Errorf("the returned failure does not carry the ceiling: %v", returned)
	}
}
