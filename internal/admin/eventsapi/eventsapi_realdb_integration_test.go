//go:build integration

package eventsapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/auditapi"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type saved struct{ rows []middleware.AuditEvent }

func (s *saved) Log(_ context.Context, e middleware.AuditEvent) error {
	s.rows = append(s.rows, e)
	return nil
}

const policyID = "8c1f0b7a-d1e2-4b6c-9a53-e2f7c6d4b8a1"

func call(id, tool, who string, ago time.Duration) audit.Event {
	return audit.Event{
		ID: id, Timestamp: time.Now().Add(-ago), ToolName: tool, UserID: "u-" + who, UserEmail: who + "@example.com", Persona: "analyst",
		Success: true, SessionID: "s-" + who, Source: "mcp", EventKind: audit.EventTypeMCPToolCall, ToolkitKind: "trino", DurationMS: 40,
	}
}

func TestEvents_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := auditpg.New(db, auditpg.Config{RetentionDays: 90})
	log, titles := &saved{}, toollist.Titles{"trino_query": "Run a query", "notify": "Send a message"}
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, &Config{
		DB: db, Events: store, Titles: func(context.Context) toollist.Titles { return titles }, KeptDays: 90,
		Save: auditapi.Save(auditapi.Config{Events: store, Audit: log, Author: func(*http.Request) string { return "alex@example.com" }}),
	})
	// Sessions are kept from the migration on: here, from before these calls.
	_, err := db.ExecContext(t.Context(), "UPDATE audit_sessions_fill SET kept_from = NOW() - INTERVAL '90 days'")
	require.NoError(t, err)
	failed := call("e-1", "trino_query", "priya", time.Minute)
	failed.Success, failed.ErrorCategory, failed.ErrorMessage, failed.Connection = false, "upstream_5xx", "It answered 503.", "sales"
	waited := call("e-2", "notify", "sam", 2*time.Minute)
	waited.Success, waited.ErrorCategory, waited.ErrorMessage, waited.Persona, waited.Connection = false, audit.CategoryInputRequired, "Someone has to agree.", "engineer", "mail"
	gone := call("e-3", "old_report", "priya", 3*time.Hour)
	gone.Purpose, gone.Handlers = "Weekly sales 100% checked", []audit.HandlerRun{{ID: policyID, Kind: "policy", Outcome: "allow"}}
	old := call("e-4", "trino_query", "sam", 40*24*time.Hour)
	unknown := call("e-5", "trino_query", "priya", 5*time.Hour)
	unknown.Success = false
	for _, e := range []audit.Event{failed, waited, gone, old, unknown} {
		require.NoError(t, store.Log(t.Context(), e))
	}
	require.NoError(t, store.EnsureConnectionIndex(t.Context()))
	_, err = db.ExecContext(t.Context(), `INSERT INTO approval_requests (id, subject_kind, purpose, version, source_sha256, requester_email, call_tool, call_connection, calls_asked)
		VALUES ('apr-1', 'call', 'call_allowance', 0, '', 'sam@example.com', 'notify', 'mail', 1)`)
	require.NoError(t, err)

	get := func(path string, into any) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit/events/"+path, http.NoBody))
		if into != nil && w.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
		}
		return w.Code
	}
	for query, want := range map[string]string{
		"":                               "e-1 e-2 e-3 e-5 e-4",
		"f.st=failed":                    "e-1 e-5",
		"f.st=waited":                    "e-2",
		"f.st=worked&f.st=waited":        "e-2 e-3 e-4",
		"f.at=1h":                        "e-1 e-2",
		"f.at=30d&f.tool=trino_query":    "e-1 e-5",
		"f.cat=system":                   "e-1",
		"f.cat=unknown":                  "e-5",
		"f.by=sam@example.com":           "e-2 e-4",
		"f.persona=engineer":             "e-2",
		"f.con=sales":                    "e-1",
		"f.con=":                         "e-3 e-5 e-4",
		"f.sess=s-priya&f.st=failed":     "e-1 e-5",
		"f.src=mcp&f.kind=trino&f.at=1h": "e-1 e-2",
		"q=" + url.QueryEscape("run a"):  "e-1 e-5 e-4",
		"q=" + url.QueryEscape("100% W"): "e-3",
		"q=priya+503":                    "e-1",
		"f.handler=" + policyID:          "e-3",
		"sort=persona&f.at=1h":           "e-1 e-2",
		"sort=-persona&f.at=1h":          "e-2 e-1",
	} {
		var l List
		require.Equal(t, http.StatusOK, get("list?"+query, &l), query)
		ids := []string{}
		for _, it := range l.Items {
			ids = append(ids, it.ID)
		}
		assert.Equal(t, want, strings.Join(ids, " "), query)
		assert.Equal(t, len(ids), l.Total, query)
		assert.Equal(t, 5, l.All, query)
	}
	var l List
	get("list", &l)
	assert.Equal(t, []string{"failed", "The connected system failed", "Run a query"}, []string{l.Items[0].Result, l.Items[0].ReasonName, l.Items[0].Title})
	assert.Equal(t, []string{"system", "It answered 503."}, []string{l.Items[0].Reason, l.Items[0].Error})
	assert.Empty(t, l.Items[1].Error, "a call that waited did not fail")
	assert.True(t, l.Items[2].Gone)
	assert.Len(t, l.Filters["cat"], 2, "a call that did not fail has no kind of failure")
	assert.Equal(t, []listquery.Value{{Value: "worked", Label: "Worked", Count: 2}, {Value: "failed", Label: "Failed", Count: 2}, {Value: "waited", Label: "Waited", Count: 1}}, l.Filters["st"])
	assert.Equal(t, http.StatusBadRequest, get("list?f.st=broken", nil))

	var p Page
	require.Equal(t, http.StatusOK, get("e-2/page?f.at=30d", &p))
	assert.Equal(t, "apr-1", p.Approval)
	assert.Equal(t, listquery.Place{Previous: "e-1", Next: "e-3", Position: 2, Total: 4}, p.Place)
	require.NotNil(t, p.Session)
	assert.Equal(t, 2, p.Session.Calls)
	assert.WithinDuration(t, old.Timestamp, p.Session.StartedAt, time.Second)
	assert.Equal(t, http.StatusNotFound, get("e-9/page", nil))

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit/events/list/export?f.st=failed&sort=persona", http.NoBody))
	assert.Equal(t, "2", w.Header().Get("X-Saved-Events"))
	assert.Equal(t, 3, strings.Count(w.Body.String(), "\n"), w.Body.String())
	require.Len(t, log.rows, 1)
	assert.Equal(t, "alex@example.com", log.rows[0].UserEmail)
	assert.Equal(t, "failed", log.rows[0].Parameters["f.st"])
	assert.Equal(t, http.StatusBadRequest, get("list/export?format=xls", nil))
}

// A log of 400,000 events answers a rare filter, a common one and none at all
// in a moment, and counts no further than the bound.
func TestEventsOfALargeLog_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := auditpg.New(db, auditpg.Config{RetentionDays: 90})
	_, err := db.ExecContext(t.Context(), `INSERT INTO audit_logs (id, timestamp, created_date, user_id, user_email, persona, tool_name, toolkit_kind, success, error_category, source, event_kind, session_id, duration_ms)
		SELECT 'g-'||i, now() - i * interval '10 seconds', (now() - i * interval '10 seconds')::date, 'u-'||i%50, 'p'||i%50||'@example.com',
			CASE WHEN i%100000=99999 THEN 'rare' ELSE 'analyst' END, 'trino_query', 'trino', i%10<>0, CASE WHEN i%10=0 THEN 'timeout' ELSE '' END, 'mcp', 'mcp_tool_call', 's-'||i/20, 5
		FROM generate_series(1, 400000) i`)
	require.NoError(t, err)
	require.NoError(t, store.EnsureConnectionIndex(t.Context()))
	_, err = db.ExecContext(t.Context(), "ANALYZE audit_logs")
	require.NoError(t, err)
	c := &Config{DB: db, Events: store, Titles: func(context.Context) toollist.Titles { return nil }}
	for query, total := range map[string]int{"": Bound, "f.persona=rare": 4, "f.cat=system": Bound, "f.by=p7@example.com": 8000} {
		began, w := time.Now(), httptest.NewRecorder()
		c.events(w, httptest.NewRequest(http.MethodGet, "/x?"+query, http.NoBody))
		var l List
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &l), w.Body.String())
		assert.Equal(t, total, l.Total, query)
		assert.Equal(t, total == Bound, l.Capped, query)
		// Generous, since other tests share the server: an answer that reads the log per row takes minutes.
		assert.Less(t, time.Since(began), 30*time.Second, query)
	}
}

// manyEvents are 300,000 events of the last 30 days, 70,000 of them of the
// last week, as wide as real ones (#3613).
const manyEvents = `
INSERT INTO audit_logs (id, timestamp, duration_ms, user_id, user_email, persona, tool_name, toolkit_kind, connection, parameters, success, error_message, session_id, source, event_kind, purpose, error_category, api_key)
SELECT 'm' || i, NOW() - i * INTERVAL '8.64 seconds', i % 5000, 'u' || i % 60, 'u' || i % 60 || '@example.com', 'persona-' || i % 12, 'tool_' || i % 70, (ARRAY['trino', 'api', 's3'])[1 + i % 3],
	'conn-' || i % 100, jsonb_build_object('sql', repeat('select something from a table where x = ' || i, 6)), i % 13 <> 0, CASE WHEN i % 13 = 0 THEN 'It answered 503.' ELSE '' END, 's' || i / 50,
	(ARRAY['mcp', 'script', 'portal'])[1 + i % 3], 'mcp_tool_call', 'Reading the weekly report ' || i % 900, CASE WHEN i % 13 = 0 THEN 'upstream_5xx' END, CASE WHEN i % 3 = 0 THEN 'key-' || i % 23 ELSE '' END
FROM generate_series(1, 300000) i`

func TestTheEventsOpenFast_RealDB(t *testing.T) {
	db := testdb.New(t)
	run := func(query string) {
		_, err := db.ExecContext(t.Context(), query)
		require.NoError(t, err)
	}
	run("ALTER TABLE audit_logs DISABLE TRIGGER audit_sessions_keep")
	run(manyEvents)
	require.NoError(t, auditpg.New(db, auditpg.Config{}).EnsureConnectionIndex(t.Context()))
	run("VACUUM (ANALYZE, PARALLEL 0) audit_logs")
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, &Config{DB: db, Titles: func(context.Context) toollist.Titles { return nil }})
	for _, query := range []string{"f.at=24h", "f.at=7d", "", "f.at=7d&f.st=failed", "f.at=24h&q=weekly"} {
		testdb.Within(t, time.Second, "events, "+query, func() error {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit/events/list?"+query, http.NoBody))
			if w.Code != http.StatusOK {
				return errors.New(w.Body.String())
			}
			return nil
		})
	}
}
