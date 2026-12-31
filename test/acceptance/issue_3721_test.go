//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3721: a call is on record whatever it names as its connection.
// The column holds 100 characters, so a longer name is kept as its beginning
// with the marker that says how long it was, and whole among the arguments.
//
// One overlong value, and one with text PostgreSQL refuses, in each column a
// caller, a proxied server or a toolkit fills is written by
// pkg/audit/postgres/storable_realdb_integration_test.go, which also holds a
// session id the caller chose and numbers past the column's range.
//
// Nothing here has a page of its own: the rows are those Activity lists.
//
// Wire forms: trino_query takes sql, connection and purpose as strings, one form
// each; connection is sent at 101 and at 5,000 characters, in letters of several
// bytes, and with a NUL character in it.

func TestIssue3721_ACallIsOnRecordWhateverItsConnection(t *testing.T) {
	c := connect(t)
	mark := "acc3721-" + unique1579()
	const nul = "\x00"
	sent := map[string]struct{ connection, recorded string }{
		"over by one":     {strings.Repeat("a", 101), strings.Repeat("a", 100-len(" [truncated: 101 chars]")) + " [truncated: 101 chars]"},
		"5,000":           {strings.Repeat("b", 5000), strings.Repeat("b", 100-len(" [truncated: 5000 chars]")) + " [truncated: 5000 chars]"},
		"several bytes":   {strings.Repeat("ł", 300), strings.Repeat("ł", 100-len(" [truncated: 300 chars]")) + " [truncated: 300 chars]"},
		"a NUL character": {"ware" + nul + "house", "ware\uFFFDhouse"},
	}
	for name, s := range sent {
		if _, _, err := c.callRaw("trino_query", map[string]any{"sql": "SELECT 1", "connection": s.connection, "purpose": mark + " " + name}); err != nil {
			t.Fatalf("%s: the call was not answered: %v", name, err)
		}
	}
	for name, s := range sent {
		var row map[string]any
		pollUntil(t, "the record of the call: "+name, time.Minute, func() (bool, string) {
			rows := c.list("/api/v1/admin/audit/events?tool_name=trino_query&per_page=50&session_id=" + c.sessionID)
			for _, raw := range rows {
				if asMap(raw)["purpose"] == mark+" "+name {
					row = asMap(raw)
				}
			}
			return row != nil, fmt.Sprintf("%d calls of the session", len(rows))
		})
		if row["connection"] != s.recorded {
			t.Errorf("%s: recorded as %q, want %q", name, row["connection"], s.recorded)
		}
		if whole := strings.ReplaceAll(s.connection, nul, "\uFFFD"); asMap(row["parameters"])["connection"] != whole {
			t.Errorf("%s: the arguments hold %d characters of the connection, want all %d", name, len(asString(asMap(row["parameters"])["connection"])), len(whole))
		}
	}
}
