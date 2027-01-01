//go:build integration

package acceptance

import (
	"testing"
	"time"
)

// Acceptance for #3722: a person with a long history of calls gets their own
// sessions from a search. The planner estimates the search of 60,000 calls in 500
// sessions at about 50 times what PostgreSQL compiles a statement from, and
// compiling it took longer than running it.
//
// That the statement is not compiled, whatever its estimate, is asserted on the
// plan that ran, by TestSessionView_RealDB_ReadsAreNotCompiled and its
// neighbors in pkg/audit/postgres, internal/platform/callrecord,
// internal/platform/callnumbers and internal/platform/activityview: no client
// sees a plan, and how long compiling takes is up to the machine.
//
// Wire forms: search takes intent and purpose as strings, limit as a number and
// sources as a list of strings or not at all; both are sent.

func TestIssue3722_ALongHistoryIsSearched(t *testing.T) {
	p := newPlatform3698(t)
	// As on a deployment that has run for a while: its older calls are counted
	// as they are written (#3764).
	p.exec(t, `UPDATE audit_sessions_fill SET done = TRUE`,
		`INSERT INTO audit_logs (id, timestamp, created_date, duration_ms, session_id, user_id, user_email, persona, tool_name, toolkit_kind, connection, purpose, parameters, success)
		SELECT 'acc3722-' || n, at, at::date, 40, 'acc3722-' || n % 500, 'STAFF', 'staff3698@example.com', 'staff',
		       CASE n % 3 WHEN 0 THEN 'trino_query' WHEN 1 THEN 'search' ELSE 'fetch' END, CASE n % 3 WHEN 0 THEN 'trino' ELSE '' END, 'warehouse',
		       'Comparing the quayside stock of each store, step ' || n % 9, '{"limit": 10}', n % 17 <> 0
		  FROM (SELECT n, NOW() - n % 500 * INTERVAL '5 hours' - n / 500 * INTERVAL '1 minute' AS at FROM generate_series(1, 60000) n) calls`,
		`ANALYZE audit_logs`)

	const intent = "quayside stock"
	for name, args := range map[string]map[string]any{
		"every source": {"intent": intent, "limit": 20, "purpose": "Acceptance #3722: find an earlier session."},
		"sessions":     {"intent": intent, "limit": 20, "sources": []string{"sessions"}, "purpose": "Acceptance #3722: find an earlier session."},
	} {
		start := time.Now()
		out := p.staff.call("search", args)
		t.Logf("%s: %s", name, time.Since(start).Round(time.Millisecond))
		if failed := asSlice3707(out["failed_sources"]); len(failed) > 0 {
			t.Errorf("%s: %v did not answer", name, failed)
		}
		matched := 0.0
		for _, raw := range asSlice3707(out["coverage"]) {
			if of := asMap(raw); of["source"] == "sessions" {
				matched, _ = of["matched"].(float64)
			}
		}
		if matched == 0 {
			t.Errorf("%s: no session of 500 was found: %s", name, asJSON(out["coverage"]))
		}
	}
	if out := p.admin.call("search", map[string]any{"intent": intent, "sources": []string{"sessions"}, "purpose": "Acceptance #3722: somebody else's sessions."}); len(asSlice3707(out["groups"])) != 0 {
		t.Errorf("another person's sessions were found: %s", asJSON(out["groups"]))
	}
}
