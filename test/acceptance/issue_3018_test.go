//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3018: session dedup of semantic context is per table. A
// query joining a table the session was sent with one it was not carries
// full context for the new table only, with a metadata_reference naming the
// other; a table is one key however a statement names it (bare, or with its
// catalog and schema), read against the connection's default namespace;
// and the audit row's full-context token count covers only the tables sent
// in full.
//
// The tables are made in Trino's memory catalog through the writable dev
// connection, cataloged by a scan, and queried on acme-costed, whose
// default namespace is memory.default, so a bare name reaches them.
//
// Wire forms: trino_query and trino_execute take connection and sql as JSON
// strings, their one form.

// conn3018 is the dev connection whose default namespace is memory.default.
const conn3018 = "acme-costed"

// tables3018 makes two empty tables in memory.default, catalogs them, and
// returns their bare names, which are of equal length so their context is
// of equal size.
func tables3018(t *testing.T, c *client) (orders, customers string) {
	t.Helper()
	stamp := time.Now().UnixNano()
	orders, customers = fmt.Sprintf("acc3018o_%d", stamp), fmt.Sprintf("acc3018c_%d", stamp)
	for _, name := range []string{orders, customers} {
		exec1918(c, "CREATE TABLE memory.default."+name+" (id integer, customer_id integer)")
		t.Cleanup(func() {
			_, _, _ = connect(t).callRaw("trino_execute", map[string]any{
				"connection": conn1918, "sql": "DROP TABLE IF EXISTS memory.default." + name,
				"purpose": "Acceptance: removing a criterion's tables.",
			})
		})
	}
	scanOf1918(t, c, "trino", conn3018)
	return orders, customers
}

// blocks3018 runs a statement on conn3018 and returns each JSON content
// block of the result after the first, which is the rows.
func blocks3018(t *testing.T, c *client, sql string) []map[string]any {
	t.Helper()
	res, text, err := c.callRaw("trino_query", map[string]any{
		"connection": conn3018, "sql": sql,
		"purpose": "Acceptance #3018: per-table semantic context dedup.",
	})
	if err != nil || res.IsError {
		t.Fatalf("trino_query %q: %v %s", sql, err, text)
	}
	return jsonBlocks3018(res)
}

func jsonBlocks3018(res *mcp.CallToolResult) []map[string]any {
	out := []map[string]any{}
	for _, content := range res.Content[1:] {
		tc, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(tc.Text), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// keyed3018 is the first block holding key, rendered as JSON, "" when none.
func keyed3018(blocks []map[string]any, key string) string {
	for _, b := range blocks {
		if v, ok := b[key]; ok {
			return asJSON(v)
		}
	}
	return ""
}

// audit3018 is the mode and token counts of each successful trino_query
// audit row whose statement names marker, oldest first, once there are n.
func audit3018(t *testing.T, marker string, n int) [][3]any {
	t.Helper()
	db := devDB(t)
	var rows [][3]any
	issue1904Await(t, fmt.Sprintf("%d audit rows naming %s", n, marker), func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		got, err := db.QueryContext(ctx, `SELECT COALESCE(enrichment_mode, ''), COALESCE(enrichment_tokens_full, 0), COALESCE(enrichment_tokens_dedup, 0)
			FROM audit_logs WHERE tool_name = 'trino_query' AND success AND parameters::text LIKE '%' || $1 || '%' ORDER BY timestamp`, marker)
		if err != nil {
			t.Fatalf("reading audit rows: %v", err)
		}
		defer got.Close() //nolint:errcheck // read-only cursor
		rows = rows[:0]
		for got.Next() {
			var mode string
			var full, dedup int
			if err := got.Scan(&mode, &full, &dedup); err != nil {
				t.Fatalf("scanning an audit row: %v", err)
			}
			rows = append(rows, [3]any{mode, full, dedup})
		}
		return len(rows) >= n
	})
	return rows
}

func TestIssue3018_AJoinSendsFullContextForTheNewTableOnly(t *testing.T) {
	c := connect(t)
	orders, customers := tables3018(t, c)
	ordersKey, customersKey := "memory.default."+orders, "memory.default."+customers

	first := blocks3018(t, c, "SELECT * FROM "+orders)
	if sc := keyed3018(first, "semantic_context"); !strings.Contains(sc, orders) {
		t.Fatalf("call 1: semantic context %s; want %s's", sc, orders)
	}

	second := blocks3018(t, c, "SELECT * FROM "+orders+" o JOIN "+customers+" c ON o.customer_id = c.id")
	if sc := keyed3018(second, "semantic_context"); !strings.Contains(sc, customers) || strings.Contains(sc, orders) {
		t.Errorf("call 2: semantic context %s; want %s's alone", sc, customers)
	}
	if ref := keyed3018(second, "metadata_reference"); !strings.Contains(ref, `"tables":["`+ordersKey+`"]`) {
		t.Errorf("call 2: metadata_reference %s; want it to name %s alone", ref, ordersKey)
	}

	// The whole name is the same key as the bare one.
	third := blocks3018(t, c, "SELECT * FROM "+customersKey)
	if sc := keyed3018(third, "semantic_context"); sc != "" {
		t.Errorf("call 3: semantic context re-sent for %s named by its whole name: %s", customersKey, sc)
	}
	if ref := keyed3018(third, "metadata_reference"); !strings.Contains(ref, customersKey) {
		t.Errorf("call 3: metadata_reference %s; want it to name %s", ref, customersKey)
	}

	assertAudit3018(t, orders, customers)
}

// assertAudit3018 asserts the audit rows of the three calls: the join's
// full count covers customers alone, and the third call is a reference.
func assertAudit3018(t *testing.T, orders, customers string) {
	t.Helper()
	rows := audit3018(t, customers, 2)
	one := audit3018(t, orders, 2)[0]
	two, three := rows[0], rows[1]
	if two[0] != "full" || two[1].(int) <= 0 || two[2].(int) <= 0 {
		t.Errorf("call 2 audit row: %v; want mode full with full and dedup tokens", two)
	}
	// One table's context each: call 2's full count is customers' alone,
	// about call 1's for orders, not the two tables' together.
	if f1, f2 := one[1].(int), two[1].(int); f2 > f1+f1/2 {
		t.Errorf("call 2 full tokens %d against call 1's %d; want one table's worth", f2, f1)
	}
	// A deduped call reports as its full count what the context it left out
	// cost when it was sent: customers' tokens from call 2.
	if three[0] != "reference" || three[1] != two[1] {
		t.Errorf("call 3 audit row: %v; want mode reference with customers' %v full tokens", three, two[1])
	}
}
