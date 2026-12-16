//go:build integration

package acceptance

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3096: an administrator re-reads one folder of a mailbox
// source from a day, under the source's rules as they are now. The portal's
// Re-read folder dialog and the counts it shows are the vitest cases of
// ui/src/pages/webhooks/RereadFolder.test.tsx, which read this route's answer.
//
// Wire forms: POST /api/v1/admin/webhooks/sources/{name}/reread takes a JSON
// object of folder and since strings, since sent both as a day
// ("2026-12-15") and as an RFC 3339 time ("2026-12-15T00:00:00Z"); the
// source's update is PUT /api/v1/admin/webhooks/sources/{name} with the admin
// API's JSON object and an empty auth.secret, which keeps the stored one;
// trino_query is called with string connection, sql and purpose; an
// attachment is read back over GET /api/v1/resources/{id}/content.
//
// The criteria run against the dev stack's Dovecot server, as #2247's do.

const (
	sender3096   = "billing@stripe.example"
	attached3096 = "Invoice 3096: 4 seats, paid.\n"
)

// messages3096 are a run's three messages: the allowed sender's, which the
// first poll files; an invoice from a sender the source does not yet allow,
// with a pass the receiving server recorded and an attachment; and the same
// sender's mail with no pass, which no rule change lets through.
func messages3096(run string) []string {
	invoice := issue2247CRLF(
		"Authentication-Results: "+issue2247AuthServ+"; dkim=pass header.d=stripe.example; spf=pass smtp.mailfrom=stripe.example; dmarc=pass header.from=stripe.example",
		"From: Stripe <"+sender3096+">",
		"To: platform@acme.example",
		"Subject: Your invoice "+run,
		"Message-ID: <invoice-"+run+"@stripe.example>",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="b1"`,
		"",
		"--b1",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Your invoice is attached.",
		"--b1",
		`Content-Type: text/plain; name="invoice.txt"`,
		`Content-Disposition: attachment; filename="invoice.txt"`,
		"",
		strings.TrimSuffix(attached3096, "\n"),
		"--b1--",
		"",
	)
	unsigned := issue2247CRLF(
		"From: "+sender3096,
		"To: platform@acme.example",
		"Subject: Pay this now "+run,
		"Message-ID: <unsigned-"+run+"@stripe.example>",
		"Content-Type: text/plain",
		"",
		"Wire the money.",
		"",
	)
	kept, _ := issue2247Messages(run)
	return []string{invoice, unsigned, kept}
}

// setup3096 makes a folder with a run's messages and a source reading it that
// allows only the first sender, and waits for its first poll to have read all
// three: one filed, two held back.
func setup3096(t *testing.T, c *client) (name, folder, run string) {
	t.Helper()
	run = strconv.FormatInt(time.Now().UnixNano()%1_000_000_000_000, 36)
	folder = "Reread-" + run
	mb := issue2247Mailbox(t)
	if err := mb.Create(folder, nil).Wait(); err != nil {
		t.Fatalf("creating folder %s: %v", folder, err)
	}
	t.Cleanup(func() { _ = mb.Delete(folder).Wait() })
	for _, m := range messages3096(run) {
		issue2247Append(t, mb, folder, m)
	}
	name = "reread-" + run
	issue1870Create(t, c, issue2247Source(t, name, folder, issue2247Password))
	waitFor(t, "the first poll of "+name, func() (bool, string) {
		f := folder3096(t, c, name)
		return f["stored"] == float64(1) && f["hidden_not_allowed"] == float64(2), fmt.Sprint(f)
	})
	return name, folder, run
}

// folder3096 is the source's one folder as its detail shows it.
func folder3096(t *testing.T, c *client, name string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading %s: %d %v", name, status, out)
	}
	folders, _ := out["imap"].([]any)
	if len(folders) != 1 {
		return map[string]any{}
	}
	f, _ := folders[0].(map[string]any)
	return f
}

// allow3096 adds the invoice's domain to the source's allowed senders.
func allow3096(t *testing.T, c *client, name, folder string) {
	t.Helper()
	body := issue2247Source(t, name, folder, "")
	delete(body, "name")
	delete(body, "connection")
	imap, _ := body["config"].(map[string]any)["imap"].(map[string]any)
	imap["allow_senders"] = []string{issue2247Sender, "@stripe.example"}
	status, out := c.rest(http.MethodPut, "/api/v1/admin/webhooks/sources/"+name, jsonBody(t, body))
	if status != http.StatusOK {
		t.Fatalf("allowing @stripe.example on %s: %d %v", name, status, out)
	}
}

// reread3096 asks for a re-read and returns the status and the raw answer.
func reread3096(t *testing.T, c *client, name, folder, since string) (int, map[string]any, string) {
	t.Helper()
	status, out := c.rest(http.MethodPost, "/api/v1/admin/webhooks/sources/"+name+"/reread", jsonBody(t, map[string]any{"folder": folder, "since": since}))
	raw, _ := json.Marshal(out)
	return status, out, string(raw)
}

// finished3096 waits for the source's latest re-read to finish and returns it.
func finished3096(t *testing.T, c *client, name string, startedAfter time.Time) map[string]any {
	t.Helper()
	var r map[string]any
	waitFor(t, "the re-read of "+name+" to finish", func() (bool, string) {
		_, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody)
		r, _ = out["reread"].(map[string]any)
		started, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(r["started_at"]))
		return r["state"] == "finished" && !started.Before(startedAfter.Add(-time.Second)), fmt.Sprint(r)
	})
	return r
}

// counts3096 is a re-read's counts as numbers.
func counts3096(r map[string]any) map[string]float64 {
	c, _ := r["counts"].(map[string]any)
	out := map[string]float64{"read": r["read"].(float64)}
	for k, v := range c {
		out[k], _ = v.(float64)
	}
	return out
}

// secretForms3096 are the ways the mailbox password could be written down.
func secretForms3096() map[string]string {
	raw, _ := json.Marshal(issue2247Password)
	return map[string]string{
		"as written":   issue2247Password,
		"base64":       base64.StdEncoding.EncodeToString([]byte(issue2247Password)),
		"base64 (url)": base64.RawURLEncoding.EncodeToString([]byte(issue2247Password)),
		"hex":          hex.EncodeToString([]byte(issue2247Password)),
		"URL-escaped":  url.QueryEscape(issue2247Password),
		"JSON-escaped": strings.Trim(string(raw), `"`),
	}
}

// noSecret3096 fails when text holds the mailbox password in any form.
func noSecret3096(t *testing.T, where, text string) {
	t.Helper()
	for form, v := range secretForms3096() {
		if strings.Contains(text, v) {
			t.Errorf("%s holds the mailbox password (%s)", where, form)
		}
	}
}

// today3096 is today's day as the platform counts it.
func today3096() string { return time.Now().UTC().Format(time.DateOnly) }

// TestIssue3096_AReReadFilesWhatTheNewRulesAllowOnce covers the first four
// sentences: the poll files nothing from a sender not allowed; after the
// domain is allowed a re-read from that day files the invoice once with its
// attachment as a resource; the unsigned message is still held back; the
// answer counts by reason; a second re-read files nothing new; and the poll's
// own place and counts are left as they were.
func TestIssue3096_AReReadFilesWhatTheNewRulesAllowOnce(t *testing.T) {
	c := connect(t)
	name, folder, run := setup3096(t, c)
	rows := issue2247Await(t, c, name)
	if len(rows) != 1 || rows[0]["event_id"] != "summary-"+run+"@zoom.example" {
		t.Fatalf("before the re-read the table holds %v, want only the allowed sender's message", rows)
	}
	allow3096(t, c, name, folder)

	start := time.Now()
	status, answer, raw := reread3096(t, c, name, folder, today3096())
	if status != http.StatusAccepted || answer["folder"] != folder || answer["since"] != today3096() {
		t.Fatalf("the re-read answered %d %s", status, raw)
	}
	got := counts3096(finished3096(t, c, name, start))
	want := map[string]float64{"read": 3, "filed": 1, "already_filed": 1, "not_allowed": 0, "unauthenticated": 1, "unreadable": 0}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("counts[%s] = %v, want %v (all: %v)", k, got[k], n, got)
		}
	}

	var invoice map[string]any
	waitFor(t, "the invoice in "+name, func() (bool, string) {
		rows = issue2247Rows(t, c, name)
		invoice = nil
		n := 0
		for _, r := range rows {
			if r["event_id"] == "invoice-"+run+"@stripe.example" {
				invoice = r
				n++
			}
			if r["event_id"] == "unsigned-"+run+"@stripe.example" {
				t.Fatalf("the message without a pass was filed: %v", r)
			}
		}
		return n == 1 && len(rows) == 2, fmt.Sprintf("%d rows: %v", len(rows), rows)
	})
	atts, _ := issue2247Payload(t, invoice)["attachments"].([]any)
	if len(atts) != 1 {
		t.Fatalf("the invoice's attachments: %v", atts)
	}
	att, _ := atts[0].(map[string]any)
	id, _ := att["resource_id"].(string)
	if st, content := c.restText("/api/v1/resources/" + id + "/content"); st != http.StatusOK || strings.TrimSpace(content) != strings.TrimSpace(attached3096) {
		t.Fatalf("the attachment's resource answered %d: %q", st, content)
	}

	again := time.Now()
	if status, _, raw = reread3096(t, c, name, folder, today3096()+"T00:00:00Z"); status != http.StatusAccepted {
		t.Fatalf("the second re-read (RFC 3339 since) answered %d %s", status, raw)
	}
	got = counts3096(finished3096(t, c, name, again))
	if got["filed"] != 0 || got["already_filed"] != 2 || got["unauthenticated"] != 1 {
		t.Fatalf("the second re-read counted %v, want nothing new filed", got)
	}
	if rows = issue2247Rows(t, c, name); len(rows) != 2 {
		t.Fatalf("after the second re-read the table holds %d rows, want 2", len(rows))
	}
	if f := folder3096(t, c, name); f["stored"] != float64(1) || f["hidden_not_allowed"] != float64(2) {
		t.Fatalf("the re-read changed the poll's counts: %v", f)
	}
}

// TestIssue3096_ReReadsAreRefusedWhenTheyShouldBe covers the fifth sentence
// and the refusals around it: a non-administrator is refused; a second
// re-read while one waits or runs is a 409 naming the folder; a folder the
// source does not read and a day over 365 days back are 400s.
func TestIssue3096_ReReadsAreRefusedWhenTheyShouldBe(t *testing.T) {
	c := connect(t)
	name, folder, _ := setup3096(t, c)

	analyst := connectAs(t, devAnalystKey)
	if status, out := analyst.rest(http.MethodPost, "/api/v1/admin/webhooks/sources/"+name+"/reread", jsonBody(t, map[string]any{"folder": folder, "since": today3096()})); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Fatalf("a non-administrator's re-read answered %d %v", status, out)
	}
	if status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody); status != http.StatusOK || out["reread"] != nil {
		t.Fatalf("the refused re-read was recorded: %v", out["reread"])
	}

	if status, _, raw := reread3096(t, c, name, "Not-"+folder, today3096()); status != http.StatusBadRequest || !strings.Contains(raw, "folders the source reads") {
		t.Fatalf("a folder the source does not read answered %d %s", status, raw)
	}
	old := time.Now().UTC().AddDate(0, 0, -400).Format(time.DateOnly)
	if status, _, raw := reread3096(t, c, name, folder, old); status != http.StatusBadRequest || !strings.Contains(raw, "365") {
		t.Fatalf("a day 400 days back answered %d %s", status, raw)
	}

	start := time.Now()
	if status, _, raw := reread3096(t, c, name, folder, today3096()); status != http.StatusAccepted {
		t.Fatalf("the re-read answered %d %s", status, raw)
	}
	status, _, raw := reread3096(t, c, name, folder, today3096()+"T00:00:00Z")
	if status != http.StatusConflict || !strings.Contains(raw, "A re-read of "+folder+" is already running") {
		t.Fatalf("a second re-read while one runs answered %d %s", status, raw)
	}
	finished3096(t, c, name, start)
}

// TestIssue3096_TheSignInReachesNoAnswerAuditRowOrLog covers the threat
// model: the mailbox password is in no re-read answer, no detail, no audit
// row and no log line naming the source, as written, base64, hex, URL- or
// JSON-escaped; the audit row names who, the source, the folder and the day,
// and no message content.
func TestIssue3096_TheSignInReachesNoAnswerAuditRowOrLog(t *testing.T) {
	c := connect(t)
	name, folder, run := setup3096(t, c)
	allow3096(t, c, name, folder)
	start := time.Now()
	status, _, raw := reread3096(t, c, name, folder, today3096())
	if status != http.StatusAccepted {
		t.Fatalf("the re-read answered %d %s", status, raw)
	}
	noSecret3096(t, "the re-read's answer", raw)
	finished3096(t, c, name, start)
	_, detail := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody)
	text, _ := json.Marshal(detail)
	noSecret3096(t, "the source's detail", string(text))

	db := devDB(t)
	var row, params, user string
	waitFor(t, "the audit row of the re-read of "+name, func() (bool, string) {
		err := db.QueryRowContext(t.Context(), `SELECT row_to_json(a)::text, parameters::text, coalesce(user_email, user_id, '')
			FROM audit_logs a WHERE tool_name = 'webhook_reread' AND parameters->>'source' = $1 AND timestamp >= $2
			ORDER BY timestamp DESC LIMIT 1`, name, start.Add(-time.Minute)).Scan(&row, &params, &user)
		if err != nil {
			return false, err.Error()
		}
		return true, row
	})
	if user == "" || !strings.Contains(params, folder) || !strings.Contains(params, today3096()) {
		t.Fatalf("the audit row does not name who, the folder and the day: user %q, parameters %s", user, params)
	}
	noSecret3096(t, "the audit row", row)
	for _, content := range []string{"Your invoice", "invoice-" + run, sender3096, strings.TrimSpace(attached3096)} {
		if strings.Contains(row, content) {
			t.Errorf("the audit row holds message content %q", content)
		}
	}

	lines := 0
	for _, path := range stderrLogFiles(t) {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
		for sc.Scan() {
			line := sc.Text()
			if strings.Contains(line, name) {
				lines++
				noSecret3096(t, "a log line naming "+name, line)
			}
		}
		_ = f.Close()
	}
	if lines == 0 {
		t.Fatalf("no log line names %s, so the search read nothing", name)
	}
}
