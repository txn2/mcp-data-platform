//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	dbmigrate "github.com/txn2/mcp-data-platform/pkg/database/migrate"
)

// #2906: the Inbox keeps every notification, emailed or not. A person's
// email is chosen per category; whatever they chose, and whether or not a
// mail server is configured, the notification reaches their Inbox, which a
// queue purge no longer empties.
//
// The people are signed in through Keycloak (newPerson2290), so each holds a
// portal session and, through its id token, an MCP session of their own. The
// read criterion signs in with the dev owner's key in a real browser
// (ui/e2e/inbox-read).
//
// Wire forms: manage_asset's notify is sent as the JSON booleans true and
// false and left out, on a share to a person and on a share to a persona;
// PUT /api/v1/portal/notification-prefs takes categories as one JSON object
// mapping category names to the strings "immediate", "daily" and "off"; the
// unsubscribe confirmation is a form POST with scope=category and the RFC 8058
// one-click POST a form with List-Unsubscribe=One-Click; every other request
// is a portal REST call with a JSON object body.

// emailCategories2906 is every category a person chooses email for. Account
// is always emailed and is not among them.
var emailCategories2906 = []string{
	"share", "comment", "mention", "approval", "alert", "script_run",
	"connection_auth", "review_queue", "verification", "channel", "message",
}

// person2906 is a person signed in through Keycloak, with their portal
// session and their MCP session.
type person2906 struct {
	externalSession
	mcp *client
}

func newPerson2906(t *testing.T, admin *client, p persona2290, label string) person2906 {
	t.Helper()
	s := newPerson2290(t, admin, p, label)
	return person2906{externalSession: s, mcp: connectAs(t, s.idToken)}
}

// setPrefs2906 writes the person's email choices per category and returns
// the categories read back.
func setPrefs2906(t *testing.T, s externalSession, categories map[string]string) map[string]any {
	t.Helper()
	status, out := s.do(t, http.MethodPut, "/api/v1/portal/notification-prefs", map[string]any{"categories": categories})
	if status != http.StatusOK {
		t.Fatalf("%s saving %v: %d %v", s.email, categories, status, out)
	}
	got, _ := out["categories"].(map[string]any)
	return got
}

// asset2906 saves an asset as the person, shares it with each address, and
// returns its id and name.
func asset2906(t *testing.T, owner person2906, label string, shareWith ...string) (string, string) {
	t.Helper()
	name := fmt.Sprintf("acc-2906 %s %d", label, time.Now().UnixNano())
	saved := owner.mcp.call("save_asset", map[string]any{
		"name": name, "content_type": "text/html", "content": "<p>acc-2906</p>", "description": "Acceptance #2906.",
	})
	id, _ := saved["asset_id"].(string)
	if id == "" {
		t.Fatalf("saving the asset: %v", saved)
	}
	t.Cleanup(func() {
		_, _, _ = owner.mcp.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id})
	})
	for _, email := range shareWith {
		share2906(t, owner.externalSession, id, map[string]any{"shared_with_email": email, "permission": "viewer"})
	}
	return id, name
}

// share2906 shares an asset through the portal's share route.
func share2906(t *testing.T, s externalSession, assetID string, body map[string]any) {
	t.Helper()
	status, out := s.do(t, http.MethodPost, "/api/v1/portal/assets/"+assetID+"/shares", body)
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("%s sharing %s with %v: %d %v", s.email, assetID, body, status, out)
	}
}

// thread2906 opens a comment thread on an asset and returns its id.
func thread2906(t *testing.T, s externalSession, assetID, body string) string {
	t.Helper()
	status, thread := s.do(t, http.MethodPost, "/api/v1/portal/threads", map[string]any{
		"kind": "comment", "target_type": "asset", "asset_id": assetID, "body": body,
	})
	id, _ := thread["id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("%s opening a thread: %d %v", s.email, status, thread)
	}
	return id
}

// reply2906 posts a reply to a thread.
func reply2906(t *testing.T, s externalSession, threadID, body string) {
	t.Helper()
	if status, out := s.do(t, http.MethodPost, "/api/v1/portal/threads/"+threadID+"/events", map[string]any{"body": body}); status != http.StatusCreated {
		t.Fatalf("%s replying: %d %v", s.email, status, out)
	}
}

// inbox2906 is what the Inbox list answers a caller about title.
func inbox2906(t *testing.T, get func(path string) (int, map[string]any), who, title string) []map[string]any {
	t.Helper()
	status, body := get("/api/v1/portal/notifications?per_page=200")
	if status != http.StatusOK {
		t.Fatalf("%s reading their Inbox: %d %v", who, status, body)
	}
	var out []map[string]any
	for _, r := range asList(body["data"]) {
		if r["item_title"] == title {
			out = append(out, r)
		}
	}
	return out
}

// sessionInbox reads a signed-in person's Inbox.
func sessionInbox(t *testing.T, s externalSession) func(string) (int, map[string]any) {
	return func(path string) (int, map[string]any) { return s.do(t, http.MethodGet, path, nil) }
}

// clientInbox reads the Inbox of the person an API key names.
func clientInbox(c *client) func(string) (int, map[string]any) {
	return func(path string) (int, map[string]any) { return c.rest(http.MethodGet, path, http.NoBody) }
}

// awaitInbox polls a person's Inbox until it holds want rows about title.
func awaitInbox(t *testing.T, get func(string) (int, map[string]any), who, title string, want int) []map[string]any {
	t.Helper()
	var rows []map[string]any
	waitFor(t, fmt.Sprintf("%d Inbox rows for %s about %q", want, who, title), func() (bool, string) {
		rows = inbox2906(t, get, who, title)
		return len(rows) == want, fmt.Sprintf("%d rows: %v", len(rows), rows)
	})
	return rows
}

// deliveryFields2906 is every delivery field an Inbox row carries; the Inbox
// carries none (#2906).
func deliveryFields2906(row map[string]any) []string {
	var out []string
	for _, k := range []string{"status", "sent_at", "attempts", "last_error", "scheduled_for", "digest", "delivered", "delivery"} {
		if _, ok := row[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// queueRow2906 is one stored notification row, read from the database the
// delivery history reads.
type queueRow2906 struct {
	id        int64
	category  string
	status    string
	digest    bool
	lastError string
	future    bool
	itemID    string
}

func queueRows2906(t *testing.T, db *sql.DB, recipient, title string) []queueRow2906 {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		`SELECT id, category, status, digest, last_error, scheduled_for > now(), coalesce(payload->>'item_id', '')
		   FROM notifications
		  WHERE recipient = $1 AND channel IS NULL AND payload->>'item_title' = $2
		  ORDER BY id`, recipient, title)
	if err != nil {
		t.Fatalf("reading %s's notifications: %v", recipient, err)
	}
	defer func() { _ = rows.Close() }()
	var out []queueRow2906
	for rows.Next() {
		var r queueRow2906
		if err := rows.Scan(&r.id, &r.category, &r.status, &r.digest, &r.lastError, &r.future, &r.itemID); err != nil {
			t.Fatalf("scanning a notification: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading %s's notifications: %v", recipient, err)
	}
	return out
}

// mailCount2906 is how many messages Mailpit holds to recipient.
func mailCount2906(t *testing.T, recipient string) int {
	t.Helper()
	out := getJSON(t, mailpitBase()+"/api/v1/search?query="+url.QueryEscape("to:"+recipient), "")
	n, _ := out["messages_count"].(float64)
	if n == 0 {
		n = float64(len(asList(out["messages"])))
	}
	return int(n)
}

// mailsWith2906 is every message to recipient whose subject holds marker.
func mailsWith2906(t *testing.T, recipient, marker string) []mail2743 {
	t.Helper()
	out := getJSON(t, mailpitBase()+"/api/v1/search?limit=100&query="+url.QueryEscape(fmt.Sprintf("to:%s subject:%q", recipient, marker)), "")
	var mails []mail2743
	for _, m := range asList(out["messages"]) {
		id, _ := m["ID"].(string)
		msg := getJSON(t, mailpitBase()+"/api/v1/message/"+id, "")
		html, _ := msg["HTML"].(string)
		text, _ := msg["Text"].(string)
		mails = append(mails, mail2743{html: html, text: text, headers: getJSON(t, mailpitBase()+"/api/v1/message/"+id+"/headers", "")})
	}
	return mails
}

// TestIssue2906_AMentionWithEveryCategoryOffIsInTheInbox: a person whose
// email is off for every category is mentioned in a thread. The mention is in
// their Inbox, unread, with the message excerpt, and no email is queued.
func TestIssue2906_AMentionWithEveryCategoryOffIsInTheInbox(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2906m", nil)
	b := newPerson2906(t, admin, p, "2906b")
	c := newPerson2906(t, admin, p, "2906c")

	off := map[string]string{}
	for _, category := range emailCategories2906 {
		off[category] = "off"
	}
	got := setPrefs2906(t, b.externalSession, off)
	for _, category := range emailCategories2906 {
		if got[category] != "off" {
			t.Fatalf("%s read back %v after every category was set off", category, got)
		}
	}

	id, name := asset2906(t, c, "mention", b.email)
	body := "acc-2906 the totals look off, " + mentionOf(b.email) + " can you check"
	thread2906(t, c.externalSession, id, body)

	var mention map[string]any
	waitFor(t, "the mention in the Inbox", func() (bool, string) {
		for _, r := range inbox2906(t, sessionInbox(t, b.externalSession), b.email, name) {
			if r["category"] == "mention" {
				mention = r
				return true, ""
			}
		}
		return false, "no mention row"
	})
	if mention["unread"] != true {
		t.Errorf("the mention is not unread: %v", mention)
	}
	if excerpt, _ := mention["excerpt"].(string); !strings.Contains(excerpt, "the totals look off") {
		t.Errorf("the mention's excerpt is %q, want the message", excerpt)
	}
	if fields := deliveryFields2906(mention); len(fields) != 0 {
		t.Errorf("the Inbox row carries delivery state %v: %v", fields, mention)
	}
	for _, r := range queueRows2906(t, devDB(t), b.email, name) {
		if r.status != "inbox" {
			t.Errorf("a %s notification to a person with every category off is %q, want inbox (nothing to send)", r.category, r.status)
		}
	}
	if n := mailCount2906(t, b.email); n != 0 {
		t.Errorf("%d emails reached a person with every category off", n)
	}
}

// smtpOff2906 turns the mail server off and returns the restore, which the
// test's cleanup also runs. Mail queued meanwhile stays pending and is sent
// once it is back.
func smtpOff2906(t *testing.T, admin *client) func() {
	t.Helper()
	const path = "/api/v1/admin/settings/smtp"
	status, current := admin.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the SMTP settings: %d %v", status, current)
	}
	restore := map[string]any{}
	for _, k := range []string{"enabled", "host", "port", "username", "from", "from_name", "tls_mode"} {
		if v, ok := current[k]; ok {
			restore[k] = v
		}
	}
	restored := false
	back := func() {
		if restored {
			return
		}
		restored = true
		if status, out := admin.rest(http.MethodPut, path, jsonBody(t, restore)); status != http.StatusOK {
			t.Errorf("restoring the SMTP settings: %d %v", status, out)
		}
	}
	t.Cleanup(back)
	off := map[string]any{}
	for k, v := range restore {
		off[k] = v
	}
	off["enabled"] = false
	if status, out := admin.rest(http.MethodPut, path, jsonBody(t, off)); status != http.StatusOK {
		t.Fatalf("turning the mail server off: %d %v", status, out)
	}
	return back
}

// TestIssue2906_WithNoMailServerAShareStaysInTheInboxPastThePurge: with no
// mail server configured, a share reaches its recipient's Inbox with no
// delivery state; after the queue purge passes its seven-day window, the row
// is still there.
func TestIssue2906_WithNoMailServerAShareStaysInTheInboxPastThePurge(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2906nomail", nil)
	sharer := newPerson2906(t, admin, p, "2906ns")
	r := newPerson2906(t, admin, p, "2906nr")
	restore := smtpOff2906(t, admin)

	if _, prefs := r.do(t, http.MethodGet, "/api/v1/portal/notification-prefs", nil); prefs["delivery_available"] != false {
		t.Errorf("with the mail server off the preferences report delivery_available %v", prefs["delivery_available"])
	}
	_, name := asset2906(t, sharer, "nomail", r.email)
	rows := awaitInbox(t, sessionInbox(t, r.externalSession), r.email, name, 1)
	if rows[0]["category"] != "share" || rows[0]["unread"] != true {
		t.Errorf("the share's Inbox row: %v", rows[0])
	}
	if fields := deliveryFields2906(rows[0]); len(fields) != 0 {
		t.Errorf("the Inbox row carries delivery state %v: %v", fields, rows[0])
	}

	// The seven days are the one thing no surface can wait out: the row is
	// aged in place, and the purge (every 5s on the dev stack,
	// MCP_PLATFORM_NOTIFY_PURGE_INTERVAL) is what acts on it.
	db := devDB(t)
	if _, err := db.ExecContext(t.Context(),
		`UPDATE notifications SET created_at = now() - interval '8 days'
		  WHERE recipient = $1 AND channel IS NULL AND payload->>'item_title' = $2`, r.email, name); err != nil {
		t.Fatalf("aging the row: %v", err)
	}
	waitFor(t, "the purge to give up on the unsent email", func() (bool, string) {
		got := queueRows2906(t, db, r.email, name)
		return len(got) == 1 && got[0].status == "failed", fmt.Sprintf("%+v", got)
	})
	if got := queueRows2906(t, db, r.email, name); got[0].lastError != "not sent within 7 days" {
		t.Errorf("the purged row says %q", got[0].lastError)
	}
	restore()
	if rows := inbox2906(t, sessionInbox(t, r.externalSession), r.email, name); len(rows) != 1 {
		t.Errorf("after the purge the Inbox holds %d rows about the share, want 1", len(rows))
	}
}

// TestIssue2906_FeedbackOffThenDailyReachesTheInboxAndTheDigest: with
// Feedback email off, a comment on the person's asset reaches the Inbox and
// sends no email. With Feedback daily, the reply reaches the Inbox at once
// and the email arrives in the next digest.
func TestIssue2906_FeedbackOffThenDailyReachesTheInboxAndTheDigest(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2906daily", nil)
	owner := newPerson2906(t, admin, p, "2906do")
	q := newPerson2906(t, admin, p, "2906dq")
	db := devDB(t)

	if got := setPrefs2906(t, owner.externalSession, map[string]string{"comment": "off"}); got["comment"] != "off" || got["share"] != "immediate" {
		t.Fatalf("Feedback off read back %v", got)
	}
	id, name := asset2906(t, owner, "daily", q.email)
	thread := thread2906(t, q.externalSession, id, "acc-2906 first look: the March column is empty")
	first := awaitInbox(t, sessionInbox(t, owner.externalSession), owner.email, name, 1)
	if first[0]["category"] != "comment" || first[0]["unread"] != true {
		t.Errorf("the comment's Inbox row: %v", first[0])
	}
	if got := queueRows2906(t, db, owner.email, name); len(got) != 1 || got[0].status != "inbox" {
		t.Errorf("with Feedback off the comment is stored %+v, want one row with nothing to send", got)
	}

	if got := setPrefs2906(t, owner.externalSession, map[string]string{"comment": "daily"}); got["comment"] != "daily" {
		t.Fatalf("Feedback daily read back %v", got)
	}
	reply2906(t, q.externalSession, thread, "acc-2906 second look: March is back after the reload")
	awaitInbox(t, sessionInbox(t, owner.externalSession), owner.email, name, 2)
	rows := queueRows2906(t, db, owner.email, name)
	last := rows[len(rows)-1]
	if !last.digest || last.status != "pending" || !last.future {
		t.Fatalf("with Feedback daily the reply is stored %+v, want a pending digest row scheduled for later", last)
	}

	// The next digest hour is up to a day away: the row is made due now, and
	// the send worker is what sends the digest. A digest of one item is sent
	// under that item's own subject (notifyrender), so the email is found by
	// the asset's name; the comment made while Feedback was off was never
	// queued to send, so the digest is the one email about it.
	if _, err := db.ExecContext(t.Context(), `UPDATE notifications SET scheduled_for = now() WHERE id = $1`, last.id); err != nil {
		t.Fatalf("making the digest due: %v", err)
	}
	digest := mailTo2743(t, name, owner.email)
	waitFor(t, "the digest row marked sent", func() (bool, string) {
		rows := queueRows2906(t, db, owner.email, name)
		got := rows[len(rows)-1]
		return got.id == last.id && got.digest && got.status == "sent", fmt.Sprintf("%+v", got)
	})
	if n := len(mailsWith2906(t, owner.email, name)); n != 1 {
		t.Errorf("%d emails about the asset reached its owner, want the digest alone", n)
	}
	if !strings.Contains(digest.html+digest.text, "March is back after the reload") {
		t.Errorf("the digest does not carry the reply:\n%s", digest.text)
	}
	if strings.Contains(digest.html+digest.text, "the March column is empty") {
		t.Errorf("the digest carries the comment made while Feedback email was off")
	}
}

// TestIssue2906_TheEmailLinkAndOpeningTheThreadMarkItRead: the link in a
// feedback email opens the thread and marks its Inbox row read, and opening
// a thread in the portal marks its row read. The asset is the dev owner's, so
// the browser signs in with the owner's key.
func TestIssue2906_TheEmailLinkAndOpeningTheThreadMarkItRead(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	p := newPersona2290(t, admin, "2906read", nil)
	q := newPerson2906(t, admin, p, "2906rq")

	name := fmt.Sprintf("acc-2906 read %d", time.Now().UnixNano())
	saved := owner.call("save_asset", map[string]any{
		"name": name, "content_type": "text/html", "content": "<p>acc-2906</p>", "description": "Acceptance #2906.",
	})
	assetID, _ := saved["asset_id"].(string)
	if assetID == "" {
		t.Fatalf("saving the asset: %v", saved)
	}
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": assetID})
	})
	if status, out := owner.rest(http.MethodPost, "/api/v1/portal/assets/"+assetID+"/shares",
		jsonBody(t, map[string]any{"shared_with_email": q.email, "permission": "viewer"})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("sharing with %s: %d %v", q.email, status, out)
	}
	firstPhrase := "acc-2906 the region filter drops Canada"
	secondPhrase := "acc-2906 the legend overlaps the chart"
	first := thread2906(t, q.externalSession, assetID, firstPhrase)
	second := thread2906(t, q.externalSession, assetID, secondPhrase)

	unread := func(threadID string) bool {
		t.Helper()
		for _, r := range inbox2906(t, clientInbox(owner), devOwnerEmail, name) {
			if r["item_id"] == threadID {
				return r["unread"] == true
			}
		}
		t.Fatalf("no Inbox row for thread %s", threadID)
		return false
	}
	awaitInbox(t, clientInbox(owner), devOwnerEmail, name, 2)
	if !unread(first) || !unread(second) {
		t.Fatal("the two threads did not reach the Inbox unread")
	}

	var link string
	pattern := regexp.MustCompile(`https?://[^"'\s<>]+#thread-` + regexp.QuoteMeta(first))
	waitFor(t, "the first thread's email", func() (bool, string) {
		for _, m := range mailsWith2906(t, devOwnerEmail, name) {
			if found := pattern.FindString(m.html + " " + m.text); found != "" {
				link = found
				return true, ""
			}
		}
		return false, "no email links to thread " + first
	})
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("the email's link %q: %v", link, err)
	}
	if want := "/portal/assets/" + assetID; u.Path != want {
		t.Errorf("the email links to %s, want %s", u.Path, want)
	}

	browser := func(grep string, extra ...string) {
		t.Helper()
		root, _ := filepath.Abs("../..")
		cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/inbox-read/playwright.config.ts", "--grep", grep)
		cmd.Dir = filepath.Join(root, "ui")
		cmd.Env = append(append(os.Environ(), "INBOX_BASE_URL="+baseURL(), "INBOX_API_KEY="+devOwnerAPIKey), extra...)
		out, err := cmd.CombinedOutput()
		t.Logf("playwright against %s:\n%s", baseURL(), out)
		if err != nil {
			t.Fatalf("the browser case %q failed: %v", grep, err)
		}
	}
	browser("email's link", "INBOX_LINK="+u.Path+"#"+u.Fragment, "INBOX_FIRST="+firstPhrase)
	waitFor(t, "the linked thread's row read", func() (bool, string) { return !unread(first), "" })
	if !unread(second) {
		t.Error("following the first thread's link marked the second thread read")
	}

	browser("opening a thread", "INBOX_ASSET="+assetID, "INBOX_SECOND="+secondPhrase, "INBOX_SECOND_ID="+second)
	waitFor(t, "the opened thread's row read", func() (bool, string) { return !unread(second), "" })
}

// unsubscribeLink2906 is the web address the message's List-Unsubscribe
// header names, moved onto the stack the criteria run against.
func unsubscribeLink2906(t *testing.T, m mail2743) string {
	t.Helper()
	pattern := regexp.MustCompile(`<(https?://[^>]+)>`)
	for _, v := range headerValues2903(m, "List-Unsubscribe") {
		if found := pattern.FindStringSubmatch(v); found != nil {
			u, err := url.Parse(found[1])
			if err != nil {
				t.Fatalf("the List-Unsubscribe address %q: %v", found[1], err)
			}
			return strings.TrimRight(baseURL(), "/") + u.Path + "?" + u.RawQuery
		}
	}
	t.Fatalf("the message names no web unsubscribe address: %v", headerValues2903(m, "List-Unsubscribe"))
	return ""
}

// unsubscribe2906 sends one request to an unsubscribe address and returns
// the status and page.
func unsubscribe2906(t *testing.T, method, link string, form url.Values) (int, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(t.Context(), method, link, body)
	if err != nil {
		t.Fatalf("building the unsubscribe request: %v", err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, link, err)
	}
	defer func() { _ = resp.Body.Close() }()
	page, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(page)
}

// TestIssue2906_UnsubscribingFromFeedbackLeavesTheRestAndTheInbox: the
// unsubscribe link in a comment email turns Feedback email off and leaves
// the other categories as they were; the page says the Inbox keeps receiving,
// and the next comment reaches the Inbox. A mail provider's one-click POST
// turns off that category alone.
func TestIssue2906_UnsubscribingFromFeedbackLeavesTheRestAndTheInbox(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2906unsub", nil)
	owner := newPerson2906(t, admin, p, "2906uo")
	q := newPerson2906(t, admin, p, "2906uq")

	id, name := asset2906(t, owner, "unsub", q.email)
	thread := thread2906(t, q.externalSession, id, "acc-2906 is the forecast weekly or monthly")
	link := unsubscribeLink2906(t, mailTo2743(t, name, owner.email))
	if !strings.Contains(link, "c=comment") {
		t.Errorf("the comment email's unsubscribe link names no category: %s", link)
	}

	status, page := unsubscribe2906(t, http.MethodGet, link, nil)
	if status != http.StatusOK || !strings.Contains(page, "Stop emails about feedback on your items?") || !strings.Contains(page, "You will still receive these notifications in your Inbox") {
		t.Fatalf("the confirmation page: %d\n%s", status, page)
	}
	if got := setPrefs2906(t, owner.externalSession, map[string]string{}); got["comment"] != "immediate" {
		t.Errorf("opening the page changed the preferences: %v", got)
	}
	status, page = unsubscribe2906(t, http.MethodPost, link, url.Values{"act": {"one"}})
	if status != http.StatusOK || !strings.Contains(page, "These emails are turned off") || !strings.Contains(page, "You will still receive these notifications in your Inbox") {
		t.Fatalf("the confirmed page: %d\n%s", status, page)
	}
	got := setPrefs2906(t, owner.externalSession, map[string]string{})
	for _, category := range emailCategories2906 {
		want := "immediate"
		if category == "comment" {
			want = "off"
		}
		if got[category] != want {
			t.Errorf("after unsubscribing from Feedback, %s is %v, want %s", category, got[category], want)
		}
	}

	reply2906(t, q.externalSession, thread, "acc-2906 monthly, from April")
	awaitInbox(t, sessionInbox(t, owner.externalSession), owner.email, name, 2)
	rows := queueRows2906(t, devDB(t), owner.email, name)
	if last := rows[len(rows)-1]; last.status != "inbox" {
		t.Errorf("the comment after unsubscribing is stored %+v, want nothing to send", last)
	}

	setPrefs2906(t, owner.externalSession, map[string]string{"comment": "immediate"})
	if status, page := unsubscribe2906(t, http.MethodPost, link, url.Values{"List-Unsubscribe": {"One-Click"}}); status != http.StatusOK {
		t.Fatalf("the one-click POST: %d %s", status, page)
	}
	got = setPrefs2906(t, owner.externalSession, map[string]string{})
	if got["comment"] != "off" || got["share"] != "immediate" || got["mention"] != "immediate" {
		t.Errorf("after a one-click unsubscribe from a comment email: %v, want Feedback alone off", got)
	}
}

// TestIssue2906_PreferencesSavedBeforeTheChangeReadBackPerCategory: rows in
// the shape saved before #2906 (one mode and three switches) read back per
// category after the migration, through the store the preferences route
// reads: Mode Off gives Off for every category, the Shares switch off gives
// Shares Off, and Daily gives Daily. The rows are written to a database of
// their own, migrated to the revision before the change.
func TestIssue2906_PreferencesSavedBeforeTheChangeReadBackPerCategory(t *testing.T) {
	const inboxPrefsVersion, messagePrefsVersion = 288, 309
	dev := devDB(t)
	name := fmt.Sprintf("acc_2906_prefs_%d", time.Now().UnixNano())
	if _, err := dev.ExecContext(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatalf("creating a database for the old rows: %v", err)
	}
	t.Cleanup(func() { _, _ = dev.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)") })
	u, err := url.Parse(issue1694DevDSN())
	if err != nil {
		t.Fatalf("the dev DSN: %v", err)
	}
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatalf("opening %s: %v", name, err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := dbmigrate.Steps(db, inboxPrefsVersion-1); err != nil {
		t.Fatalf("migrating to the revision before the change: %v", err)
	}
	if _, err := db.ExecContext(t.Context(),
		`INSERT INTO user_notification_prefs (email, mode, shares_enabled, comments_enabled, mentions_enabled)
		 VALUES ('off@example.com', 'off', TRUE, TRUE, TRUE),
		        ('noshares@example.com', 'immediate', FALSE, TRUE, TRUE),
		        ('daily@example.com', 'daily', TRUE, TRUE, TRUE)`); err != nil {
		t.Fatalf("saving preferences in the old shape: %v", err)
	}
	if err := dbmigrate.Steps(db, 1); err != nil {
		t.Fatalf("applying the change: %v", err)
	}
	// The revision that added the message category carries the choice to it (#3044).
	if err := dbmigrate.Steps(db, messagePrefsVersion-inboxPrefsVersion); err != nil {
		t.Fatalf("applying the message category: %v", err)
	}

	store := notifyprefs.NewPostgresStore(db)
	read := func(email string) map[string]string {
		t.Helper()
		p, err := store.Get(t.Context(), email)
		if err != nil {
			t.Fatalf("reading %s: %v", email, err)
		}
		return p.Categories
	}
	off := read("off@example.com")
	for _, category := range emailCategories2906 {
		if off[category] != "off" {
			t.Errorf("Mode Off: %s reads %q, want off", category, off[category])
		}
	}
	if off["account"] == "off" {
		t.Error("Mode Off turned off account email, which is always sent")
	}
	noShares := read("noshares@example.com")
	if noShares["share"] != "off" || noShares["comment"] != "immediate" || noShares["mention"] != "immediate" {
		t.Errorf("the Shares switch off reads %v, want Shares off and the rest immediate", noShares)
	}
	daily := read("daily@example.com")
	for _, category := range emailCategories2906 {
		if daily[category] != "daily" {
			t.Errorf("Daily: %s reads %q, want daily", category, daily[category])
		}
	}
}

// TestIssue2906_TheAcknowledgementAndTheLibraryWarningAreInTheInbox: the
// General feedback acknowledgement reaches its author's Inbox under Feedback,
// and the warning that an automation's vendor library lost its trusted
// connection reaches the automation's owner under Automations. Every kind's
// category is held by pkg/notification's TestEveryKindHasACategory.
func TestIssue2906_TheAcknowledgementAndTheLibraryWarningAreInTheInbox(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)

	team := fmt.Sprintf("requests-2906-%d@example.com", time.Now().UnixNano())
	issue2603Save(t, admin, map[string]any{"recipients": issue2603List([]string{team}, []string{}), "acknowledge_author": true})
	analyst := connectAs(t, "acme-analyst-key")
	_, title := issue2603Post(t, analyst)
	waitFor(t, "the acknowledgement in the author's Inbox", func() (bool, string) {
		for _, r := range inbox2906(t, clientInbox(analyst), issue2603Author, title) {
			if r["kind"] == "feedback_received" {
				if r["category"] != "comment" {
					t.Errorf("the acknowledgement is under %v, want comment (Feedback)", r["category"])
				}
				return true, ""
			}
		}
		return false, "no acknowledgement"
	})

	v := newVendor2880(t, admin, "acc-2906-lib", nil)
	v.publish(v.archive2880())
	v.configure(v.url, false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	loader := "acc-2906-libload-" + unique1579()
	admin.saveScript(map[string]any{"command": "create", "name": loader, "source": `load("lib:` + v.catalog + `/pagination@1", "pages")

def main():
    """Counts pages."""
    platform.result({"pages": pages(10, 5)})
`}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": loader}) })
	v.setTrust(v.trusted, false)
	waitFor(t, "the library warning in the owner's Inbox", func() (bool, string) {
		status, body := admin.rest(http.MethodGet, "/api/v1/portal/notifications?per_page=200", http.NoBody)
		if status != http.StatusOK {
			return false, fmt.Sprintf("HTTP %d", status)
		}
		for _, r := range asList(body["data"]) {
			if excerpt, _ := r["excerpt"].(string); r["kind"] == "vendor_library_untrusted" && strings.Contains(excerpt, loader) {
				if r["category"] != "script_run" {
					t.Errorf("the library warning is under %v, want script_run (Automations)", r["category"])
				}
				return true, ""
			}
		}
		return false, "no warning naming " + loader
	})
}

// TestIssue2906_APersonaOfFortyIsToldAndTheSharerKeepsNotifying: an asset is
// shared with a persona of 40 members. All 40 get an Inbox row and email by
// their own preferences, and the sharer's next share a moment later also
// notifies. The members are written to the directory as sign-ins record
// them; the sharer and the next recipient sign in.
func TestIssue2906_APersonaOfFortyIsToldAndTheSharerKeepsNotifying(t *testing.T) {
	admin := connect(t)
	forty := newPersona2290(t, admin, "2906forty", nil)
	p := newPersona2290(t, admin, "2906sharer", nil)
	sharer := newPerson2906(t, admin, p, "2906fs")
	next := newPerson2906(t, admin, p, "2906fn")
	db := devDB(t)

	stamp := time.Now().UnixNano()
	members := make([]string, 40)
	for i := range members {
		members[i] = fmt.Sprintf("acc-2906-m%02d-%d@client.example.org", i, stamp)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM notifications WHERE recipient = ANY($1)`,
			`DELETE FROM user_notification_prefs WHERE email = ANY($1)`,
			`DELETE FROM users WHERE email = ANY($1)`,
		} {
			if _, err := db.Exec(q, "{"+strings.Join(members, ",")+"}"); err != nil {
				t.Errorf("removing the members: %v", err)
			}
		}
	})
	for i, email := range members {
		if _, err := db.ExecContext(t.Context(),
			`INSERT INTO users (email, first_name, last_name, confirmed, roles, roles_seen_at)
			 VALUES ($1, 'Member', $2, TRUE, jsonb_build_array($3::text), now())`, email, fmt.Sprint(i), forty.role); err != nil {
			t.Fatalf("recording member %d: %v", i, err)
		}
		mode := ""
		switch {
		case i < 10:
			mode = "off"
		case i < 20:
			mode = "daily"
		}
		if mode != "" {
			if _, err := db.ExecContext(t.Context(),
				`INSERT INTO user_notification_prefs (email, category_modes) VALUES ($1, jsonb_build_object('share', $2::text))`, email, mode); err != nil {
				t.Fatalf("saving member %d's preferences: %v", i, err)
			}
		}
	}

	id, name := asset2906(t, sharer, "forty")
	share2906(t, sharer.externalSession, id, map[string]any{"shared_with_persona": forty.name, "permission": "viewer"})

	byMember := map[string]queueRow2906{}
	waitFor(t, "a notification for each of the 40 members", func() (bool, string) {
		for _, email := range members {
			if rows := queueRows2906(t, db, email, name); len(rows) == 1 {
				byMember[email] = rows[0]
			}
		}
		return len(byMember) == 40, fmt.Sprintf("%d of 40", len(byMember))
	})
	for i, email := range members {
		r := byMember[email]
		switch {
		case i < 10 && r.status != "inbox":
			t.Errorf("member %d (Shares off) is stored %+v, want nothing to send", i, r)
		case i >= 10 && i < 20 && (!r.digest || r.status != "pending" || !r.future):
			t.Errorf("member %d (Shares daily) is stored %+v, want a digest row for later", i, r)
		}
	}
	waitFor(t, "an email to each of the 20 members who chose immediate", func() (bool, string) {
		sent := map[string]bool{}
		for _, m := range asList(getJSON(t, mailpitBase()+"/api/v1/search?limit=100&query="+url.QueryEscape(fmt.Sprintf("subject:%q", name)), "")["messages"]) {
			for _, to := range asList(m["To"]) {
				if a, _ := to["Address"].(string); a != "" {
					sent[a] = true
				}
			}
		}
		missing := 0
		for i, email := range members {
			switch {
			case i < 20 && sent[email]:
				t.Fatalf("member %d, who chose Shares off or daily, was emailed at once", i)
			case i >= 20 && !sent[email]:
				missing++
			}
		}
		return missing == 0, fmt.Sprintf("%d of 20 not yet emailed", missing)
	})

	_, nextName := asset2906(t, sharer, "forty-next", next.email)
	awaitInbox(t, sessionInbox(t, next.externalSession), next.email, nextName, 1)
}

// TestIssue2906_ManageAssetShareNotifiesUnlessToldNot: manage_asset's share
// with notify false tells nobody; with notify left out or true it tells the
// recipient as the portal does, and a persona's members are told.
func TestIssue2906_ManageAssetShareNotifiesUnlessToldNot(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2906tool", nil)
	sharer := newPerson2906(t, admin, p, "2906ts")
	r := newPerson2906(t, admin, p, "2906tr")
	mp := newPersona2290(t, admin, "2906toolm", nil)
	m := newPerson2906(t, admin, mp, "2906tm")

	share := func(label string, args map[string]any) string {
		t.Helper()
		id, name := asset2906(t, sharer, label)
		args["action"], args["asset_id"] = "share", id
		out := sharer.mcp.call("manage_asset", args)
		want := args["notify"] != false
		if out["notified"] != want {
			t.Errorf("%s: the share reports notified %v, want %v (%v)", label, out["notified"], want, out)
		}
		return name
	}
	quiet := share("notify-false", map[string]any{"recipient": r.email, "notify": false})
	absent := share("notify-absent", map[string]any{"recipient": r.email})
	told := share("notify-true", map[string]any{"recipient": r.email, "notify": true})
	persona := share("notify-persona", map[string]any{"persona": mp.name})

	awaitInbox(t, sessionInbox(t, r.externalSession), r.email, absent, 1)
	awaitInbox(t, sessionInbox(t, r.externalSession), r.email, told, 1)
	rows := awaitInbox(t, sessionInbox(t, m.externalSession), m.email, persona, 1)
	if rows[0]["persona"] != mp.name {
		t.Errorf("the persona member's row names persona %v, want %s", rows[0]["persona"], mp.name)
	}
	// The later shares were told by now, so the quiet one would have been.
	if rows := inbox2906(t, sessionInbox(t, r.externalSession), r.email, quiet); len(rows) != 0 {
		t.Errorf("a share with notify false reached the Inbox: %v", rows)
	}
	if got := queueRows2906(t, devDB(t), r.email, quiet); len(got) != 0 {
		t.Errorf("a share with notify false stored %+v", got)
	}
}
