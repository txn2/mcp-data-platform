//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Issue #3540: the tile for the rows of a query gets the query, the connection
// it ran on, when, and which columns may be added up. A failed query says why
// in a sentence, without the engine's address. An id past 2^53 reaches the tile
// with every digit.
//
// Wire forms: trino_query takes sql and connection as strings. No parameter
// touched admits a second form.
func TestIssue3540_TheTileKnowsItsQuery(t *testing.T) {
	c := connect(t)
	sql := "SELECT 'a' AS name, sum(x) AS total, avg(x) AS mean FROM (VALUES 1, 2) AS t(x)"
	res, text, err := c.callRaw("trino_query", map[string]any{"purpose": "Acceptance #3540: the tile of a query.", "sql": sql})
	if err != nil || res.IsError {
		t.Fatalf("the query: %v %.300s", err, text)
	}
	facts := tile3539(t, res)
	if facts["sql"] != sql || asString(facts["connection"]) == "" || asString(facts["ran"]) == "" || strings.Contains(text, tileKey3539) {
		t.Errorf("the tile gets %v", facts)
	}
	if sums, _ := facts["sums"].([]any); len(sums) != 1 || sums[0] != "total" {
		t.Errorf("columns that may be added up: %v, want total alone", facts["sums"])
	}

	res, _, err = c.callRaw("trino_query", map[string]any{"purpose": "Acceptance #3540: the tile of a query.", "sql": "SELECT id FROM (VALUES 9007199254740993, 7, -9007199254740993) AS t(id) ORDER BY id DESC"})
	if err != nil || res.IsError {
		t.Fatalf("the query for large ids: %v", err)
	}
	exact, _ := tile3539(t, res)["exact"].(map[string]any)
	if got := fmt.Sprint(exact["id"]); got != "[9007199254740993  -9007199254740993]" {
		t.Errorf("the large ids as text: %s", got)
	}

	res, _, err = c.callRaw("trino_query", map[string]any{"purpose": "Acceptance #3540: the tile of a query.", "sql": "SELECT nosuch FROM (VALUES 1) AS t(x)"})
	if err != nil || !res.IsError {
		t.Fatalf("a query for a column that is not there succeeded: %v", err)
	}
	failed := tile3539(t, res)
	if reason := asString(failed["reason"]); !strings.Contains(reason, "nosuch") || strings.Contains(reason, "://") {
		t.Errorf("the reason is %q", reason)
	}

	if !strings.Contains(tilePage3539(t, c, "ui://query-results"), "ui/initialize") {
		t.Error("the tile does not speak to its host")
	}
}
