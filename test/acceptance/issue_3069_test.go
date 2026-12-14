//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3069: the audit events list, its total and the portal's
// audit page filter by connection, exactly; a query parameter a route does not
// read answers 400 naming it and never its value; and a connection's page is
// read from an index.
//
// The events are written straight into the dev database: no surface makes calls
// on connections named for a test, nor 100,000 of them.
//
// Wire forms: the routes take query parameters only, each a string in the URL;
// there is no JSON body to send in another form. success is sent as true and
// as false, start_time and end_time as RFC 3339.
//
// The browser cases are ui/e2e/audit-connection.

const (
	issue3069Events  = "/api/v1/admin/audit/events"
	issue3069Toolkit = "acceptance"
	// issue3069Misspelled is the connection filter with a letter left out, in
	// two parts so the spelling check passes it.
	issue3069Misspelled = "con" + "ection"
	// issue3069Wait bounds the wait for the connection index, which the
	// platform builds in the background after it starts.
	issue3069Wait = 2 * time.Minute
	// issue3069Factor is how many times an unfiltered page a page of one
	// connection may take. issue3069Floor is added to both sides' noise: a
	// page of either kind answers in a few milliseconds.
	issue3069Factor = 3
	issue3069Floor  = 100 * time.Millisecond
)

// seed3069 is a run of events on one connection, one every 100 ms back from
// now, of which the newest failed are failures.
type seed3069 struct {
	tool, connection, session string
	count, failed             int
}

// write3069 writes the runs and removes every event of theirs when the test
// ends.
func write3069(t *testing.T, runs ...seed3069) {
	t.Helper()
	db := devDB(t)
	for _, r := range runs {
		t.Cleanup(func() {
			if _, err := db.Exec(`DELETE FROM audit_logs WHERE tool_name = $1`, r.tool); err != nil {
				t.Logf("removing the rows: %v", err)
			}
		})
		if _, err := db.ExecContext(t.Context(), `
INSERT INTO audit_logs (id, timestamp, duration_ms, request_id, user_id, user_email, persona, tool_name, toolkit_kind,
  toolkit_name, connection, success, error_message, created_date, session_id, source, event_kind)
SELECT left(md5($1 || $2 || g::text), 32), now() - g * interval '100 milliseconds', 1, '', $1, '', 'admin',
       $1, $6, $6, $2, g > $4, '', (now() - g * interval '100 milliseconds')::date, $5, 'mcp', 'mcp_tool_call'
FROM generate_series(1, $3) g`, r.tool, r.connection, r.count, r.failed, r.session, issue3069Toolkit); err != nil {
			t.Fatalf("writing %d audit rows: %v", r.count, err)
		}
	}
}

// events3069 reads the events list with the parameters q.
func events3069(t *testing.T, c *client, q url.Values) (total string, connections map[string]int) {
	t.Helper()
	status, out := c.rest(http.MethodGet, issue3069Events+"?"+q.Encode(), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET %s?%s: HTTP %d %v", issue3069Events, q.Encode(), status, out)
	}
	connections = map[string]int{}
	rows, _ := out["data"].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		connections[fmt.Sprint(row["connection"])]++
	}
	return fmt.Sprint(out["total"]), connections
}

// names3069 is a tool name and two connections of this run alone, the second
// named with the first as its prefix.
func names3069() (tool, a, a2 string) {
	tool = fmt.Sprintf("acc_3069_%d", time.Now().UnixNano())
	return tool, tool + "-a", tool + "-a-2"
}

// TestIssue3069_AConnectionIsMatchedExactly is the first criterion: the events
// of a, a matching total, and none of a-2.
func TestIssue3069_AConnectionIsMatchedExactly(t *testing.T) {
	c := connect(t)
	tool, a, a2 := names3069()
	write3069(t, seed3069{tool: tool, connection: a, count: 7, failed: 2}, seed3069{tool: tool, connection: a2, count: 5})
	for connection, want := range map[string]int{a: 7, a2: 5, tool: 0} {
		total, got := events3069(t, c, url.Values{"connection": {connection}})
		if total != fmt.Sprint(want) || got[connection] != want || (want > 0 && len(got) != 1) || (want == 0 && len(got) != 0) {
			t.Errorf("connection=%s answered total %s and events on %v, want %d on that connection alone", connection, total, got, want)
		}
	}
}

// TestIssue3069_TheConnectionCombines is the second criterion: the connection
// with the time range and with each other filter.
func TestIssue3069_TheConnectionCombines(t *testing.T) {
	c := connect(t)
	tool, a, a2 := names3069()
	session := tool + "-session"
	write3069(t, seed3069{tool: tool, connection: a, session: session, count: 7, failed: 2},
		seed3069{tool: tool, connection: a2, session: session, count: 5, failed: 5})
	hourAgo := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for name, tc := range map[string]struct {
		params url.Values
		want   int
	}{
		"its failures":          {url.Values{"success": {"false"}}, 2},
		"its successes":         {url.Values{"success": {"true"}}, 5},
		"the last hour":         {url.Values{"start_time": {hourAgo}}, 7},
		"before the last hour":  {url.Values{"end_time": {hourAgo}}, 0},
		"its tool":              {url.Values{"tool_name": {tool}}, 7},
		"another tool":          {url.Values{"tool_name": {tool + "x"}}, 0},
		"its user":              {url.Values{"user_id": {tool}}, 7},
		"its toolkit":           {url.Values{"toolkit_kind": {issue3069Toolkit}}, 7},
		"its session":           {url.Values{"session_id": {session}}, 7},
		"its source":            {url.Values{"source": {"mcp"}}, 7},
		"its event kind":        {url.Values{"event_kind": {"mcp_tool_call"}}, 7},
		"a search":              {url.Values{"search": {tool}}, 7},
		"failures in the hour":  {url.Values{"success": {"false"}, "start_time": {hourAgo}}, 2},
		"a page, sorted, of it": {url.Values{"page": {"1"}, "per_page": {"20"}, "sort_by": {"duration_ms"}, "sort_order": {"asc"}}, 7},
	} {
		tc.params.Set("connection", a)
		total, got := events3069(t, c, tc.params)
		if total != fmt.Sprint(tc.want) || got[a] != tc.want || got[a2] != 0 {
			t.Errorf("%s answered total %s and events on %v, want %d of %s", name, total, got, tc.want, a)
		}
	}
}

// TestIssue3069_AParameterNotReadIsRefused is the third criterion and the
// threat model's "never its value": each events route names the parameter,
// lists the ones it reads, and repeats no value.
func TestIssue3069_AParameterNotReadIsRefused(t *testing.T) {
	c := connect(t)
	value := fmt.Sprintf("acc3069value%d", time.Now().UnixNano())
	for name, tc := range map[string]struct{ path, param, lists string }{
		"the list":          {issue3069Events, issue3069Misspelled, "connection"},
		"the filter values": {issue3069Events + "/filters", issue3069Misspelled, "start_time"},
		"one event":         {issue3069Events + "/acc-3069-none", issue3069Misspelled, "none"},
		"markup in a name":  {issue3069Events, "<script>\r\nx", "connection"},
	} {
		status, body := c.restText(tc.path + "?" + url.Values{tc.param: {value}}.Encode())
		if status != http.StatusBadRequest {
			t.Errorf("%s answered %d to %q, want 400: %s", name, status, tc.param, body)
			continue
		}
		var problem map[string]any
		if err := json.Unmarshal([]byte(body), &problem); err != nil {
			t.Errorf("%s answered no JSON: %v: %s", name, err, body)
			continue
		}
		said := fmt.Sprint(problem)
		if !strings.Contains(said, fmt.Sprintf("%q", tc.param)) || !strings.Contains(said, tc.lists) {
			t.Errorf("%s does not name %q and list %q: %s", name, tc.param, tc.lists, said)
		}
		if strings.Contains(body, value) {
			t.Errorf("%s repeats the value sent: %s", name, body)
		}
		if strings.Contains(body, "<script>") {
			t.Errorf("%s writes the name unescaped: %s", name, body)
		}
	}
}

// TestIssue3069_TheRoutesStayAdministratorsOnly is the threat model's first
// sentence: another person is refused, and told nothing of the events.
func TestIssue3069_TheRoutesStayAdministratorsOnly(t *testing.T) {
	tool, a, _ := names3069()
	write3069(t, seed3069{tool: tool, connection: a, count: 1})
	analyst := connectAs(t, devAnalystKey)
	for _, path := range []string{"?connection=" + url.QueryEscape(a), "?" + issue3069Misspelled + "=" + url.QueryEscape(a), "/filters"} {
		status, body := analyst.restText(issue3069Events + path)
		if status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("an analyst reading %s was answered %d, want a refusal", path, status)
		}
		if strings.Contains(body, a) || strings.Contains(body, "event_kind") {
			t.Errorf("the refusal of %s describes the events: %s", path, body)
		}
	}
}

// TestIssue3069_TheConnectionsAreListed is the filter values: the connections
// present, with no null and no empty name.
func TestIssue3069_TheConnectionsAreListed(t *testing.T) {
	c := connect(t)
	tool, a, a2 := names3069()
	write3069(t, seed3069{tool: tool, connection: a, count: 1}, seed3069{tool: tool, connection: a2, count: 1},
		seed3069{tool: tool, connection: "", count: 1})
	status, out := c.rest(http.MethodGet, issue3069Events+"/filters", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the filter values answered %d %v", status, out)
	}
	listed := map[any]bool{}
	connections, _ := out["connections"].([]any)
	for _, v := range connections {
		listed[v] = true
	}
	if !listed[a] || !listed[a2] || listed[nil] || listed[""] {
		t.Fatalf("the connections listed are %v, want %s and %s and no empty name", connections, a, a2)
	}
}

// TestIssue3069_APageOfOneConnectionIsAsFast is the last criterion: with
// 100,000 events more, the page of a connection few of them used answers
// within a set factor of an unfiltered page, and the column is indexed on
// every partition.
func TestIssue3069_APageOfOneConnectionIsAsFast(t *testing.T) {
	c := connectFor(t, issue3069Wait+time.Minute)
	tool, a, a2 := names3069()
	write3069(t, seed3069{tool: tool, connection: a2, count: 100_000}, seed3069{tool: tool, connection: a, count: 3})
	page := func(q string) time.Duration {
		var took []time.Duration
		for range 7 {
			start := time.Now()
			if status, out := c.rest(http.MethodGet, issue3069Events+"?per_page=20"+q, http.NoBody); status != http.StatusOK {
				t.Fatalf("?per_page=20%s: HTTP %d %v", q, status, out)
			}
			took = append(took, time.Since(start))
		}
		return medianDuration(took)
	}
	all, rare, none := page(""), page("&connection="+a), page("&connection="+tool)
	t.Logf("unfiltered %s, 3 of 100,000 events %s, none of them %s", all, rare, none)
	if limit := issue3069Factor*all + issue3069Floor; rare > limit || none > limit {
		t.Errorf("a connection's page took %s and an absent one's %s, want under %s", rare, none, limit)
	}

	db := devDB(t)
	deadline := time.Now().Add(issue3069Wait)
	for {
		var indexed bool
		err := db.QueryRowContext(t.Context(), `SELECT COALESCE((SELECT indisvalid FROM pg_index
WHERE indexrelid = to_regclass('idx_audit_logs_connection')), false)`).Scan(&indexed)
		if err == nil && indexed {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("audit_logs has no complete index on connection after %s (%v)", issue3069Wait, err)
		}
		time.Sleep(time.Second)
	}
}

// TestIssue3069_TheAuditPageFiltersByConnection is the portal's half: the page
// narrows to one connection, and the route accepts what the page sends with
// every one of its filters set.
func TestIssue3069_TheAuditPageFiltersByConnection(t *testing.T) {
	tool, a, a2 := names3069()
	session := tool + "-session"
	write3069(t, seed3069{tool: tool, connection: a, session: session, count: 3, failed: 1},
		seed3069{tool: tool, connection: a2, session: session, count: 2, failed: 1})
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/audit-connection/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "AUDIT_BASE_URL="+baseURL(), "AUDIT_API_KEY="+devAPIKey(),
		"AUDIT_CONNECTION="+a, "AUDIT_OTHER="+a2, "AUDIT_COUNT=3", "AUDIT_TOOL="+tool, "AUDIT_USER="+tool,
		"AUDIT_TOOLKIT="+issue3069Toolkit, "AUDIT_SESSION="+session)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser cases failed: %v", err)
	}
}
