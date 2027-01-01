//go:build integration

package acceptance

import (
	"testing"
	"time"
)

// Acceptance for #3764: a search finds a person's earlier sessions from what is
// kept of each session, and reads none of its calls, so it answers the same
// whatever the size of the audit log and whatever of it is in the cache. The
// portal shows these sessions in its search.
//
// Wire forms: search takes intent and purpose as strings, limit as a number and
// sources as a list of strings.

// sessions3764 is how many sessions a search of c's own finds.
func sessions3764(t *testing.T, c *client, intent string) float64 {
	t.Helper()
	start := time.Now()
	out := c.call("search", map[string]any{"intent": intent, "limit": 20, "sources": []string{"sessions"}, "purpose": "Acceptance #3764: find an earlier session."})
	t.Logf("%q: %s", intent, time.Since(start).Round(time.Millisecond))
	if failed := asSlice3707(out["failed_sources"]); len(failed) > 0 {
		t.Errorf("%q: %v did not answer", intent, failed)
	}
	for _, raw := range asSlice3707(out["coverage"]) {
		if of := asMap(raw); of["source"] == "sessions" {
			matched, _ := of["matched"].(float64)
			return matched
		}
	}
	return 0
}

// TestIssue3764_ASearchReadsNoCalls: a person with 1,000 sessions finds them by
// common words, with their calls no longer there to read, and a session goes on
// to be found by what it says next.
func TestIssue3764_ASearchReadsNoCalls(t *testing.T) {
	p := newPlatform3698(t)
	// As on a deployment that has run for a while: its older calls are counted.
	p.exec(t, `UPDATE audit_sessions_fill SET done = TRUE`,
		`INSERT INTO audit_logs (id, timestamp, created_date, duration_ms, session_id, user_id, user_email, persona, tool_name, purpose, parameters, success)
		SELECT 'acc3764-' || n, at, at::date, 40, 'acc3764-' || n % 1000, 'STAFF', 'staff3698@example.com', 'staff', 'trino_query',
		       'Check the report of the store orders for the week, step ' || n / 1000 % 9, '{}', n % 17 <> 0
		  FROM (SELECT n, NOW() - n % 1000 * INTERVAL '2 hours' + n / 1000 * INTERVAL '1 second' AS at FROM generate_series(1, 40000) n) calls`)
	const common = "check the store report for the orders"
	before := sessions3764(t, p.staff, common)
	if before == 0 {
		t.Fatal("no session of 1,000 was found")
	}
	p.exec(t, `DELETE FROM audit_logs WHERE id LIKE 'acc3764-%'`)
	if after := sessions3764(t, p.staff, common); after != before {
		t.Errorf("%v sessions were found with their calls there, and %v without", before, after)
	}
	if others := sessions3764(t, p.admin, common); others > 1 {
		t.Errorf("another person found %v of them", others)
	}
	p.exec(t, `INSERT INTO audit_logs (id, timestamp, created_date, duration_ms, session_id, user_id, tool_name, purpose, parameters, success)
		VALUES ('acc3764-more', NOW(), CURRENT_DATE, 40, 'acc3764-7', 'STAFF', 'trino_query', 'Measure the lighthouse', '{}', TRUE)`)
	if found := sessions3764(t, p.staff, "lighthouse"); found != 1 {
		t.Errorf("%v sessions were found by what one says now, want 1", found)
	}
}
