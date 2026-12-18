//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3146: manage_table register reads a CSV's first line as a header
// unless told otherwise. header: false reads every line as a row, the columns
// named by `columns` or col1, col2...; a first line that looks like data is
// only warned about, naming header: false.
//
// Wire forms: manage_table register `header` as a JSON boolean (false and
// true) and absent; `columns` as a JSON array of strings, and absent. Both are
// typed in the schema (boolean, array of string), so no other form is
// admitted. The portal route POST /api/v1/resources/{id}/tables is sent the
// same two fields as JSON.

// issue3146Rows is n lines of three fields and no header line.
func issue3146Rows(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%d,store-%d,%d.5\n", 90000+i, i, i)
	}
	return b.String()
}

// issue3146Register registers reference with args and drops it afterwards.
func issue3146Register(t *testing.T, c *client, reference, table string, args map[string]any) map[string]any {
	t.Helper()
	params := map[string]any{
		"action": "register", "reference": reference,
		"connection": scratchResourceConnection, "table_name": table,
	}
	for k, v := range args {
		params[k] = v
	}
	out := c.call("manage_table", params)
	rid, _ := out["registration_id"].(string)
	if rid == "" {
		t.Fatalf("register returned no registration: %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_table", map[string]any{"action": "unregister", "registration_id": rid})
	})
	return out
}

func issue3146Columns(out map[string]any) []string {
	raw, _ := out["columns"].([]any)
	cols := make([]string, 0, len(raw))
	for _, c := range raw {
		s, _ := c.(string)
		cols = append(cols, s)
	}
	return cols
}

// TestIssue3146_HeaderFalseWithNamesReadsEveryLine: a headerless 3-column,
// 100-line CSV registered with header: false and three names answers 100 rows
// under those names.
func TestIssue3146_HeaderFalseWithNamesReadsEveryLine(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	reference := issue1833Upload(t, c, "acc-3146-"+stamp+".csv", "text/csv", []byte(issue3146Rows(100)), "content")

	out := issue3146Register(t, c, reference, "acc_3146_named_"+stamp, map[string]any{
		"header": false, "columns": []any{"zip", "store", "amount"},
	})
	if got := issue3146Columns(out); strings.Join(got, ",") != "zip,store,amount" {
		t.Fatalf("columns = %v, want zip, store, amount", got)
	}
	table, _ := out["query_table"].(string)
	if n := issue1833Count(t, c, scratchResourceConnection, "SELECT count(*) AS n FROM "+table); n != 100 {
		t.Errorf("the table holds %d rows, want all 100 lines", n)
	}
	if n := issue1833Count(t, c, scratchResourceConnection,
		"SELECT count(*) AS n FROM "+table+" WHERE zip = '90001' AND store = 'store-1'"); n != 1 {
		t.Errorf("the first line is not a row of the table (%d)", n)
	}
}

// TestIssue3146_HeaderFalseWithoutNamesIsCol1: without names the columns are
// col1..col3, and the portal route reads the same fields.
func TestIssue3146_HeaderFalseWithoutNamesIsCol1(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	reference := issue1833Upload(t, c, "acc-3146-plain-"+stamp+".csv", "text/csv", []byte(issue3146Rows(100)), "content")

	out := issue3146Register(t, c, reference, "acc_3146_plain_"+stamp, map[string]any{"header": false})
	if got := issue3146Columns(out); strings.Join(got, ",") != "col1,col2,col3" {
		t.Fatalf("columns = %v, want col1, col2, col3", got)
	}
	table, _ := out["query_table"].(string)
	if n := issue1833Count(t, c, scratchResourceConnection, "SELECT count(*) AS n FROM "+table); n != 100 {
		t.Errorf("the table holds %d rows, want 100", n)
	}

	id := strings.TrimPrefix(reference, "mcp:resource:")
	status, body := c.rest(http.MethodPost, "/api/v1/resources/"+id+"/tables",
		strings.NewReader(`{"connection":"`+scratchResourceConnection+`","table_name":"acc_3146_rest_`+stamp+
			`","header":false,"columns":["zip","store","amount"]}`))
	if status != http.StatusCreated {
		t.Fatalf("the portal register answered %d: %v", status, body)
	}
	regID, _ := body["id"].(string)
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+id+"/tables/"+regID, http.NoBody) })
	if body["headerless"] != true || body["columns_given"] != true {
		t.Errorf("the portal answer does not carry the reading: %v", body)
	}
}

// TestIssue3146_AFirstLineOfNumbersWarns: registered without header, a CSV
// whose first line is all numbers is registered as asked and the answer warns,
// naming header: false; with header: true it is not warned.
func TestIssue3146_AFirstLineOfNumbersWarns(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	reference := issue1833Upload(t, c, "acc-3146-nums-"+stamp+".csv", "text/csv", []byte("1,2,3\n4,5,6\n7,8,9\n"), "content")

	out := issue3146Register(t, c, reference, "acc_3146_warn_"+stamp, nil)
	warnings, _ := out["warnings"].([]any)
	if len(warnings) != 1 || !strings.Contains(fmt.Sprint(warnings[0]), "header: false") {
		t.Fatalf("warnings = %v, want one naming header: false", out["warnings"])
	}
	if msg, _ := out["message"].(string); !strings.Contains(msg, "header: false") {
		t.Errorf("the message does not carry the warning: %s", msg)
	}

	out = issue3146Register(t, c, reference, "acc_3146_nowarn_"+stamp, map[string]any{"header": true})
	if w, ok := out["warnings"]; ok {
		t.Errorf("header: true was warned: %v", w)
	}
}
