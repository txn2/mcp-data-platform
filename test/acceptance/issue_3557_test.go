//go:build integration

package acceptance

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// #3557: Export saved the 20 events on screen. The server builds the file
// now: every event the filters match, at most the newest 10,000, and the file
// says when it leaves some out.
//
// Wire forms: GET /api/v1/admin/audit/events/export takes no body.

// export3557 reads the export route as the holder of key.
func export3557(t *testing.T, key string, q url.Values) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL()+"/api/v1/admin/audit/events/export?"+q.Encode(), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("exporting: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading the export: %v", err)
	}
	return res.StatusCode, res.Header, string(body)
}

func rows3557(t *testing.T, body string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatalf("the file is not CSV: %v", err)
	}
	return rows
}

func TestIssue3557_ExportSavesEveryMatchingEvent(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "3557", nil)
	member := newKeyed2907(t, admin, p, "member")

	// 23 calls whose purpose a spreadsheet would run as a formula: more than
	// the page shows.
	const calls = 23
	mark := fmt.Sprintf("acc3557x%d", time.Now().UnixNano())
	formula := `=HYPERLINK("http://example.com","` + mark + `")`
	for range calls {
		admin.call("search", map[string]any{"intent": "orders", "purpose": formula})
	}
	q := url.Values{"search": {mark}}
	waitFor(t, "the calls' audit rows", func() (bool, string) {
		_, out := admin.rest(http.MethodGet, "/api/v1/admin/audit/events?"+q.Encode(), http.NoBody)
		return out["total"] == float64(calls), fmt.Sprint(out["total"])
	})

	start := time.Now().Add(-time.Second)
	status, head, body := export3557(t, devAPIKey(), q)
	if status != http.StatusOK || head.Get("X-Matching-Events") != "23" || head.Get("X-Saved-Events") != "23" {
		t.Fatalf("exporting: %d %v", status, head)
	}
	rows := rows3557(t, body)
	if len(rows) != calls+1 {
		t.Fatalf("the file holds %d lines, want a header and %d", len(rows), calls)
	}
	purpose := -1
	for i, name := range rows[0] {
		if name == "purpose" {
			purpose = i
		}
	}
	for _, r := range rows[1:] {
		if r[purpose] != "'"+formula {
			t.Fatalf("a purpose is written %q, which a spreadsheet runs", r[purpose])
		}
	}

	q.Set("format", "json")
	_, _, body = export3557(t, devAPIKey(), q)
	var file struct {
		Events          []map[string]any
		Saved, Matching int
		Note            string
	}
	if err := json.Unmarshal([]byte(body), &file); err != nil {
		t.Fatalf("the JSON file: %v", err)
	}
	if len(file.Events) != calls || file.Saved != calls || file.Matching != calls || file.Note != "" {
		t.Errorf("the JSON file holds %d events, says %d of %d, %q", len(file.Events), file.Saved, file.Matching, file.Note)
	}

	// The dates narrow it, and each export is recorded with who made it.
	q.Set("end_time", start.Add(-24*time.Hour).UTC().Format(time.RFC3339))
	if _, head, _ := export3557(t, devAPIKey(), q); head.Get("X-Matching-Events") != "0" {
		t.Errorf("up to yesterday %s events match, want none", head.Get("X-Matching-Events"))
	}
	db := devDB(t)
	waitFor(t, "the exports' own audit rows", func() (bool, string) {
		var n int
		err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = 'audit.export_events' AND timestamp >= $1
			AND user_id <> '' AND success AND parameters->>'search' = $2`, start, mark).Scan(&n)
		return n == 3, fmt.Sprint(n, err)
	})

	// Only an administrator.
	for name, key := range map[string]string{"a member": member.key, "nobody": "", "a wrong key": "not-a-key"} {
		status, _, body := export3557(t, key, url.Values{"search": {mark}})
		if status != http.StatusUnauthorized && status != http.StatusForbidden {
			t.Errorf("%s is answered %d", name, status)
		}
		if strings.Contains(body, mark) {
			t.Errorf("%s is shown an event", name)
		}
	}
	for _, bad := range []url.Values{{"format": {"xlsx"}}, {"start_time": {"last-week"}}, {"page": {"2"}}} {
		if status, _, body := export3557(t, devAPIKey(), bad); status != http.StatusBadRequest {
			t.Errorf("%v is answered %d %s", bad, status, body)
		}
	}

	// The browser's own export: the exports above carry the text only in
	// their parameters, which search does not read.
	lists3556(t, "events are filtered", devAPIKey(), "LISTS_SEARCH="+mark, fmt.Sprintf("LISTS_MATCHING=%d", calls))
}

// TestIssue3557_AFileThatLeavesEventsOutSaysSo: more match than one file
// holds. The dev stack's log is far past 10,000 events; a new one is filled.
func TestIssue3557_AFileThatLeavesEventsOutSaysSo(t *testing.T) {
	db := devDB(t)
	mark := fmt.Sprintf("acc3557y%d", time.Now().UnixNano())
	newest := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO audit_logs (id, timestamp, created_date, tool_name, user_id, success, authorized, duration_ms,
			request_id, session_id, user_email, persona, toolkit_kind, toolkit_name, connection, error_message, transport, source,
			response_chars, request_chars, content_blocks, enrichment_applied, enrichment_tokens_full, enrichment_tokens_dedup, enrichment_mode, enrichment_match_kind)
		SELECT right($1, 20) || '-' || n, at, at::date, $1, 'acc3557@example.com', true, true, 1, '', '', '', '', '', '', '', '', 'http', 'mcp', 0, 0, 0, false, 0, 0, '', ''
		FROM generate_series(0, 12344) n, LATERAL (SELECT $2::timestamptz - n * interval '100 milliseconds' AS at) t`, mark, newest); err != nil {
		t.Fatalf("filling the log: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM audit_logs WHERE tool_name = $1`, mark) })

	oldest := newest.Add(-9999 * 100 * time.Millisecond)
	note := "The newest 10,000 of 12,345 matching events, back to " + oldest.Format(time.RFC3339) + "."
	began := time.Now()
	_, head, body := export3557(t, devAPIKey(), url.Values{"tool_name": {mark}})
	t.Logf("10,000 events took %v", time.Since(began))
	rows := rows3557(t, body)
	if len(rows) != 10_002 || rows[10_001][0] != note {
		t.Errorf("the file holds %d lines and ends %q, want %q", len(rows), rows[len(rows)-1][0], note)
	}
	if got := head.Get("X-Matching-Events") + " " + head.Get("X-Saved-Events") + " " + head.Get("X-Oldest-Event"); got != "12345 10000 "+oldest.Format(time.RFC3339) {
		t.Errorf("the response says %s", got)
	}
	_, _, body = export3557(t, devAPIKey(), url.Values{"tool_name": {mark}, "format": {"json"}})
	if !strings.Contains(body[len(body)-200:], note) {
		t.Errorf("the JSON file ends %s", body[len(body)-200:])
	}

	// The rest is reached by its dates.
	_, head, _ = export3557(t, devAPIKey(), url.Values{"tool_name": {mark}, "end_time": {oldest.Add(-50 * time.Millisecond).Format(time.RFC3339Nano)}})
	if head.Get("X-Matching-Events") != "2345" {
		t.Errorf("before the oldest, %s events match, want 2345", head.Get("X-Matching-Events"))
	}
}
