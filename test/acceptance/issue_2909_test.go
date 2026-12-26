//go:build integration

package acceptance

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/platform/connalert"
	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptalert"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/portal/generalfeedback"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	dbmigrate "github.com/txn2/mcp-data-platform/pkg/database/migrate"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// #2909: every alert takes the same recipients, people, personas and
// channels, set with one control in Admin > Settings. A person, or each
// member of a persona when the alert is sent, gets an Inbox row and email by
// their own choice for the alert's category; a channel gets its post.
//
// The browser cases are ui/e2e/alert-routing, signed in with the dev
// administrator's key.
//
// Wire forms: each alert's settings PUT takes recipients as one JSON object
// whose people, personas and channels are each sent as an empty JSON array,
// a one-item JSON array and left out. On the seven alerts that take a partial
// write a list left out keeps the stored one; General feedback, Platform
// feedback and Application databases write their settings whole, so a list
// left out is empty. PUT /api/v1/portal/notification-prefs takes categories
// as a JSON object, alert "off".

// alertRoutes2909 is every alert's settings route, with the other fields its
// write takes copied from what it answers, and whether it writes whole.
var alertRoutes2909 = []struct {
	path  string
	keep  []string
	whole bool
}{
	{path: "/api/v1/admin/settings/api-changes"},
	{path: "/api/v1/admin/settings/approval-queue-alert", keep: []string{"enabled", "pending_threshold", "oldest_pending_days", "cooldown_hours"}},
	{path: "/api/v1/admin/settings/connection-alert", keep: []string{"enabled", "escalate_after_hours"}},
	{path: "/api/v1/admin/settings/review-queue-alert", keep: []string{"enabled", "pending_threshold", "oldest_pending_days", "cooldown_hours"}},
	{path: "/api/v1/admin/settings/script-run-alert"},
	{path: "/api/v1/admin/settings/storage"},
	{path: "/api/v1/admin/settings/webhook-alert"},
	{path: "/api/v1/admin/settings/general-feedback", keep: []string{"acknowledge_author"}, whole: true},
	{path: "/api/v1/admin/settings/platform-feedback", keep: []string{"enabled", "personas", "session_limit", "persona_daily_limit"}, whole: true},
	{path: "/api/v1/admin/appdb-health/settings", keep: []string{
		"interval_seconds", "history_days", "long_running_seconds", "transaction_id_age", "idle_in_transaction_seconds",
		"connections_percent", "invalid_indexes", "dead_tuple_percent", "drift_objects",
	}, whole: true},
}

// routing2909 is the recipients an alert's settings answer names.
func routing2909(out map[string]any) map[string][]string {
	r, _ := out["recipients"].(map[string]any)
	got := map[string][]string{}
	for _, k := range []string{"people", "personas", "channels"} {
		got[k] = []string{}
		for _, v := range asAnyList(r[k]) {
			got[k] = append(got[k], fmt.Sprint(v))
		}
	}
	return got
}

func asAnyList(v any) []any {
	l, _ := v.([]any)
	return l
}

// body2909 is a write of recipients to an alert, with the fields it keeps
// copied from before.
func body2909(before map[string]any, keep []string, recipients map[string]any) map[string]any {
	body := map[string]any{}
	for _, k := range keep {
		if v, ok := before[k]; ok {
			body[k] = v
		}
	}
	if recipients != nil {
		body["recipients"] = recipients
	}
	return body
}

// TestIssue2909_EveryAlertTakesEachListEmptyOneAndAbsent: every alert's
// settings take people, personas and channels as an empty list, a one-item
// list and left out, and read back what was written.
func TestIssue2909_EveryAlertTakesEachListEmptyOneAndAbsent(t *testing.T) {
	c := connect(t)
	alertChannel(t, c)
	person := fmt.Sprintf("acc-2909-forms-%d@example.com", time.Now().UnixNano())
	one := map[string]any{"people": []string{person}, "personas": []string{"admin"}, "channels": []string{chanAlerts}}
	want := map[string][]string{"people": {person}, "personas": {"admin"}, "channels": {chanAlerts}}
	none := map[string][]string{"people": {}, "personas": {}, "channels": {}}

	for _, route := range alertRoutes2909 {
		t.Run(strings.TrimPrefix(route.path, "/api/v1/admin/"), func(t *testing.T) {
			status, before := c.rest(http.MethodGet, route.path, http.NoBody)
			if status != http.StatusOK {
				t.Fatalf("GET: %d %v", status, before)
			}
			t.Cleanup(func() {
				if status, out := c.rest(http.MethodPut, route.path, jsonBody(t, body2909(before, route.keep, withoutGone(c, before["recipients"].(map[string]any))))); status != http.StatusOK {
					t.Errorf("restoring: %d %v", status, out)
				}
			})
			put := func(recipients map[string]any) map[string][]string {
				t.Helper()
				out := putSettings(t, c, route.path, body2909(before, route.keep, recipients))
				return routing2909(out)
			}
			if got := put(one); !equalRouting2909(got, want) {
				t.Fatalf("one item each: read back %v, want %v", got, want)
			}
			if route.whole {
				got := put(map[string]any{"people": []string{person}})
				if !equalRouting2909(got, map[string][]string{"people": {person}, "personas": {}, "channels": {}}) {
					t.Errorf("a whole write with personas and channels left out: %v, want them empty", got)
				}
				if got := put(nil); !equalRouting2909(got, none) {
					t.Errorf("a whole write with recipients left out: %v, want none", got)
				}
				return
			}
			if got := put(map[string]any{}); !equalRouting2909(got, want) {
				t.Errorf("every list left out: %v, want each kept", got)
			}
			if got := put(nil); !equalRouting2909(got, want) {
				t.Errorf("recipients left out: %v, want each kept", got)
			}
			got := put(map[string]any{"people": []string{}})
			if !equalRouting2909(got, map[string][]string{"people": {}, "personas": {"admin"}, "channels": {chanAlerts}}) {
				t.Errorf("people empty, the rest left out: %v", got)
			}
			if got := put(map[string]any{"personas": []string{}, "channels": []string{}}); !equalRouting2909(got, none) {
				t.Errorf("personas and channels empty: %v, want none", got)
			}
		})
	}
}

func equalRouting2909(got, want map[string][]string) bool {
	for _, k := range []string{"people", "personas", "channels"} {
		if !slices.Equal(got[k], want[k]) {
			return false
		}
	}
	return true
}

// TestIssue2909_AStorageAlertReachesAPersonasMembersAndItsChannel: an
// administrator adds a persona to the Storage alert. When a bucket crosses
// its critical threshold, each member of the persona has an Inbox row naming
// the condition and its level, and the configured channel gets its post. The
// replicas sample storage every 15 minutes, so a platform process sampling
// every two seconds is started beside them, as #2148's criterion does.
func TestIssue2909_AStorageAlertReachesAPersonasMembersAndItsChannel(t *testing.T) {
	c := connectFor(t, 10*time.Minute)
	p := newPersona2290(t, c, "2909store", nil)
	m1 := newPerson2906(t, c, p, "2909s1")
	m2 := newPerson2906(t, c, p, "2909s2")
	channel := "acc-2909-st-" + unique1579()
	env := issue2148Channel(t, c, channel)
	db := devDB(t)

	status, before := c.rest(http.MethodGet, issue2148Path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the storage settings: %d %v", status, before)
	}
	bucket := "acc2909-" + strings.ToLower(unique1579())
	budgets := map[string]any{}
	if b, ok := before["budgets"].(map[string]any); ok {
		for k, v := range b {
			budgets[k] = v
		}
	}
	const mib = int64(1) << 20
	budgets[bucket] = 100 * mib
	t.Cleanup(func() {
		c.rest(http.MethodPut, issue2148Path, jsonBody(t, map[string]any{
			"recipients": before["recipients"], "budgets": before["budgets"], "used_percent": before["used_percent"],
		}))
		_, _ = db.Exec(`DELETE FROM storage_usage WHERE bucket = $1`, bucket)
		_, _ = db.Exec(`DELETE FROM storage_samples WHERE store = $1`, "bucket:"+bucket)
	})
	putSettings(t, c, issue2148Path, map[string]any{
		"recipients":   map[string]any{"people": []string{}, "personas": []string{p.name}, "channels": []string{channel}},
		"budgets":      budgets,
		"used_percent": map[string]any{"warning": 70, "critical": 90},
	})

	store := issue2121NewStore(t)
	issue2121Start(t, t.TempDir(), store, "MCP_PLATFORM_STORAGE_HISTORY_INTERVAL=2s")
	title := "Critical: Bucket " + bucket + " is 95% full"
	waitFor(t, "the storage alert in both members' Inboxes and on the channel", func() (bool, string) {
		// The capacity scan clears usage rows of buckets the deployment does
		// not use, so the bucket's usage is written before each look.
		if _, err := db.Exec(`INSERT INTO storage_usage (bucket, purpose, bytes, objects, updated_at) VALUES ($1, 'resources', $2, 1, NOW())
			ON CONFLICT (bucket, purpose) DO UPDATE SET bytes = EXCLUDED.bytes`, bucket, 95*mib); err != nil {
			t.Fatal(err)
		}
		a := len(inbox2906(t, sessionInbox(t, m1.externalSession), m1.email, title))
		b := len(inbox2906(t, sessionInbox(t, m2.externalSession), m2.email, title))
		posted := issue2148Count(t, env, title)
		return a == 1 && b == 1 && posted >= 1, fmt.Sprintf("member rows %d and %d, %d posts", a, b, posted)
	})
	row := inbox2906(t, sessionInbox(t, m1.externalSession), m1.email, title)[0]
	if row["category"] != "alert" || row["kind"] != "alert" {
		t.Errorf("the storage alert's Inbox row: %v, want category and kind alert", row)
	}
}

// badPosts2909 sends 25 requests to a webhook source that fail verification.
func badPosts2909(t *testing.T, source string) {
	t.Helper()
	for i := range 25 {
		payload := []byte(fmt.Sprintf(`{"id":"bad-%d","type":"x"}`, i))
		res, _ := issue1870Post(t, baseURL(), source, "application/json", payload, map[string]string{"X-Signature": "sha256=00"})
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("a request that does not verify answered %d", res.StatusCode)
		}
	}
}

// TestIssue2909_AWebhookAlertFollowsThePersonsAlertCategory: a person added
// to the Webhooks alert gets an Inbox row and an email for a webhook
// condition. With Alerts set to Off for email, the next condition reaches
// their Inbox only.
func TestIssue2909_AWebhookAlertFollowsThePersonsAlertCategory(t *testing.T) {
	c := connectFor(t, 15*time.Minute)
	p := newPersona2290(t, c, "2909wh", nil)
	person := newPerson2906(t, c, p, "2909w")
	mm := "acc-2909-wh-" + unique1579()
	issue2148Channel(t, c, mm)
	db := devDB(t)

	status, before := c.rest(http.MethodGet, issue2149Path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the webhook alert settings: %d %v", status, before)
	}
	t.Cleanup(func() {
		if status, out := c.rest(http.MethodPut, issue2149Path, jsonBody(t, map[string]any{"recipients": withoutGone(c, before["recipients"].(map[string]any))})); status != http.StatusOK {
			t.Errorf("restoring the webhook alert: %d %v", status, out)
		}
	})

	raise := func(prefix string) string {
		t.Helper()
		src := issue2121Source(t, c, prefix)
		body := issue2149Quiet(mm)
		body["recipients"] = map[string]any{"people": []string{person.email}, "personas": []string{}, "channels": []string{mm}}
		body["sources"] = map[string]any{src: map[string]any{"unauthorized_percent": map[string]any{"warning": 50, "critical": 0}}}
		putSettings(t, c, issue2149Path, body)
		badPosts2909(t, src)
		title := "Warning: 100% of webhook source " + src + "'s requests were unauthorized"
		issue2876Await(t, "the webhook alert in the person's Inbox", 4*time.Minute, func() (bool, string) {
			n := len(inbox2906(t, sessionInbox(t, person.externalSession), person.email, title))
			return n == 1, fmt.Sprintf("%d rows", n)
		})
		return title
	}

	first := raise("acc2909-a")
	row := inbox2906(t, sessionInbox(t, person.externalSession), person.email, first)[0]
	if row["category"] != "alert" {
		t.Errorf("the webhook alert is under %v, want alert", row["category"])
	}
	mailTo2743(t, "webhook source", person.email)

	if got := setPrefs2906(t, person.externalSession, map[string]string{"alert": "off"}); got["alert"] != "off" {
		t.Fatalf("Alerts off read back %v", got)
	}
	second := raise("acc2909-b")
	rows := queueRows2906(t, db, person.email, second)
	if len(rows) != 1 || rows[0].status != "inbox" {
		t.Errorf("with Alerts off the second condition is stored %+v, want nothing to send", rows)
	}
	for _, m := range mailsWith2906(t, person.email, "webhook source") {
		if strings.Contains(m.html+m.text, strings.TrimPrefix(second, "Warning: ")) {
			t.Errorf("an email reached the person for the condition raised after Alerts was set off")
		}
	}
}

// routingBrowser2909 runs one case of ui/e2e/alert-routing.
func routingBrowser2909(t *testing.T, grep string, extra ...string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/alert-routing/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "ROUTING_BASE_URL="+baseURL(), "ROUTING_API_KEY="+devAPIKey()), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// TestIssue2909_APIChangeRoutingIsSetInSettingsAndReachesTheNextReport: the
// API Catalogs page links to API changes in Admin > Settings; a person added
// there is told of the next change report.
func TestIssue2909_APIChangeRoutingIsSetInSettingsAndReachesTheNextReport(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2909api", nil)
	person := newPerson2906(t, admin, p, "2909a")
	const path = "/api/v1/admin/settings/api-changes"
	status, before := admin.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the API change settings: %d %v", status, before)
	}
	t.Cleanup(func() {
		admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{"recipients": before["recipients"]}))
	})

	routingBrowser2909(t, "API Catalogs page")
	routingBrowser2909(t, "added to API changes", "ROUTING_PERSON="+person.email)
	_, saved := admin.rest(http.MethodGet, path, http.NoBody)
	if people := routing2909(saved)["people"]; !slices.Contains(people, person.email) {
		t.Fatalf("after saving in Settings the people are %v, want %s among them", people, person.email)
	}

	up := newIssue2483Upstream(t, admin, "acc-2909-up", issue2483V1, `"v1"`)
	catalog := issue2483Catalog(t, admin, "acc-2909", map[string]any{"source_kind": "url", "source_url": up.url})
	issue2483AwaitOps(t, admin, catalog, []string{"deletePet"}, nil)
	up.publish(issue2483V2, `"v2"`)
	if change, _ := issue2483Refresh(t, admin, catalog)["change"].(map[string]any); change == nil || change["status"] != "applied" {
		t.Fatalf("the refresh did not apply a change")
	}
	waitFor(t, "the change report in the person's Inbox", func() (bool, string) {
		status, body := person.do(t, http.MethodGet, "/api/v1/portal/notifications?per_page=200", nil)
		if status != http.StatusOK {
			return false, fmt.Sprintf("HTTP %d", status)
		}
		for _, r := range asList(body["data"]) {
			if title, _ := r["item_title"].(string); strings.Contains(title, catalog) {
				return true, ""
			}
		}
		return false, "no row naming " + catalog
	})
}

// TestIssue2909_TheRunFailureAlertWithNoRecipientsStillTellsTheOwner: with
// nobody named on the Run failures alert, a failed scheduled run still
// reaches its automation's owner.
func TestIssue2909_TheRunFailureAlertWithNoRecipientsStillTellsTheOwner(t *testing.T) {
	admin := connect(t)
	const path = "/api/v1/admin/settings/script-run-alert"
	status, before := admin.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the run failure settings: %d %v", status, before)
	}
	t.Cleanup(func() {
		admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{"recipients": before["recipients"]}))
	})
	if got := routing2909(putSettings(t, admin, path, map[string]any{
		"recipients": map[string]any{"people": []string{}, "personas": []string{}, "channels": []string{}},
	})); !equalRouting2909(got, map[string][]string{"people": {}, "personas": {}, "channels": {}}) {
		t.Fatalf("clearing the recipients read back %v", got)
	}

	name := fmt.Sprintf("acc-2909-failing-%d", time.Now().UnixNano())
	admin.saveScript(map[string]any{
		"command": "create", "name": name, "display_name": name,
		"source": `
def main():
    """Fails the way a nightly load does when the warehouse is short."""
    fail("the warehouse returned 0 rows for yesterday", retryable = False)
`,
	}, nil)
	t.Cleanup(func() { admin.call("manage_script", map[string]any{"command": "delete", "name": name}) })
	got := admin.call("manage_script", map[string]any{"command": "get", "name": name})
	scriptID, _ := got["id"].(string)
	admin.scheduleSet(name, "* * * * *", "UTC", nil)
	t.Cleanup(func() { admin.schedulesOff(name) })
	fireNow1986(t, scriptID)

	waitFor(t, "the failure in the owner's Inbox", func() (bool, string) {
		for _, r := range inbox2906(t, clientInbox(admin), "admin@example.com", name) {
			if r["kind"] == "script_run" {
				return true, ""
			}
		}
		return false, "no run failure row"
	})
}

// TestIssue2909_TheDeliveryHistoryOpensFilteredToTheChannel: from Admin >
// Settings > Channels, a channel's Delivery history opens the Dashboard's
// history filtered to that channel.
func TestIssue2909_TheDeliveryHistoryOpensFilteredToTheChannel(t *testing.T) {
	admin := connect(t)
	channel := "acc-2909-hist-" + strings.ToLower(unique1579())
	putChannel(t, admin, channel, map[string]any{"kind": "email", "recipients": []string{"acc-2909-hist@example.com"}})
	t.Cleanup(func() { deleteChannel(t, admin, channel) })
	if out := admin.call("notify", map[string]any{"action": "send", "channel": channel, "title": "acc-2909 delivery " + channel}); out["channel"] != channel {
		t.Fatalf("sending to the channel answered %v", out)
	}
	waitFor(t, "the send in the channel's history", func() (bool, string) {
		_, out := admin.rest(http.MethodGet, "/api/v1/admin/notifications?channel="+url.QueryEscape(channel), http.NoBody)
		return len(asList(out["data"])) > 0, fmt.Sprintf("%v", out["data"])
	})
	routingBrowser2909(t, "Delivery history opens filtered", "ROUTING_CHANNEL="+channel)
}

// TestIssue2909_TheUpgradeKeepsEveryAlertsRecipients: settings saved in the
// shape before #2909 read back, after the migration, as the same people,
// personas and channels, decoded by each alert's own settings type. The rows
// are written to a database of their own, migrated to the revision before
// the change.
func TestIssue2909_TheUpgradeKeepsEveryAlertsRecipients(t *testing.T) {
	const alertRecipientsVersion = 289
	dev := devDB(t)
	name := fmt.Sprintf("acc_2909_alerts_%d", time.Now().UnixNano())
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
	if err := dbmigrate.Steps(db, alertRecipientsVersion-1); err != nil {
		t.Fatalf("migrating to the revision before the change: %v", err)
	}

	old := map[string]string{
		"review_queue_alert":    `{"enabled":true,"cooldown_hours":24,"recipients":["a@example.com"],"channels":["ops"]}`,
		"approval_queue_alert":  `{"enabled":true,"recipients":["b@example.com"],"channels":[]}`,
		"connection_auth_alert": `{"enabled":true,"escalate_after_hours":12,"recipients":["c@example.com"],"channels":["ops"]}`,
		"script_run_alert":      `{"channels":["ops","eng"]}`,
		"storage":               `{"channels":["ops"],"history_days":90}`,
		"webhook_alert":         `{"channels":["hooks"]}`,
		"appdb_health":          `{"channels":["db"],"interval_seconds":300}`,
		"api_changes":           `{"channels":["api"]}`,
		"platform_feedback":     `{"enabled":true,"channels":["ops"],"personas":["analyst"]}`,
		"general_feedback":      `{"personas":["admin"],"recipients":["d@example.com"],"channels":["ops"],"acknowledge_author":true}`,
	}
	for section, value := range old {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO platform_settings (section, value) VALUES ($1, $2)`, section, value); err != nil {
			t.Fatalf("saving %s in the old shape: %v", section, err)
		}
	}
	if err := dbmigrate.Steps(db, 1); err != nil {
		t.Fatalf("applying the change: %v", err)
	}

	read := func(section string, into any) {
		t.Helper()
		var raw []byte
		if err := db.QueryRowContext(t.Context(), `SELECT value FROM platform_settings WHERE section = $1`, section).Scan(&raw); err != nil {
			t.Fatalf("reading %s: %v", section, err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("decoding %s with its settings type: %v (%s)", section, err, raw)
		}
	}
	type check struct {
		section string
		got     func() notification.Routing
		want    notification.Routing
	}
	r := func(people, personas, channels []string) notification.Routing {
		return notification.Routing{People: people, Personas: personas, Channels: channels}.Normalized()
	}
	var (
		review     reviewalert.Settings
		approval   reviewalert.Settings
		conn       connalert.Settings
		script     scriptalert.Settings
		storage    storagecap.Settings
		webhook    whalert.Settings
		appdb      appdbwatch.Settings
		api        apichange.Settings
		platformFB platformfeedback.Settings
		general    generalfeedback.Settings
	)
	checks := []check{
		{"review_queue_alert", func() notification.Routing { read("review_queue_alert", &review); return review.Recipients }, r([]string{"a@example.com"}, nil, []string{"ops"})},
		{"approval_queue_alert", func() notification.Routing { read("approval_queue_alert", &approval); return approval.Recipients }, r([]string{"b@example.com"}, nil, nil)},
		{"connection_auth_alert", func() notification.Routing { read("connection_auth_alert", &conn); return conn.Recipients }, r([]string{"c@example.com"}, nil, []string{"ops"})},
		{"script_run_alert", func() notification.Routing { read("script_run_alert", &script); return script.Recipients }, r(nil, nil, []string{"ops", "eng"})},
		{"storage", func() notification.Routing { read("storage", &storage); return storage.Recipients }, r(nil, nil, []string{"ops"})},
		{"webhook_alert", func() notification.Routing { read("webhook_alert", &webhook); return webhook.Recipients }, r(nil, nil, []string{"hooks"})},
		{"appdb_health", func() notification.Routing { read("appdb_health", &appdb); return appdb.Recipients }, r(nil, nil, []string{"db"})},
		{"api_changes", func() notification.Routing { read("api_changes", &api); return api.Recipients }, r(nil, nil, []string{"api"})},
		{"platform_feedback", func() notification.Routing { read("platform_feedback", &platformFB); return platformFB.Recipients }, r(nil, nil, []string{"ops"})},
		{"general_feedback", func() notification.Routing { read("general_feedback", &general); return general.Recipients }, r([]string{"d@example.com"}, []string{"admin"}, []string{"ops"})},
	}
	for _, c := range checks {
		got := c.got().Normalized()
		if !slices.Equal(got.People, c.want.People) || !slices.Equal(got.Personas, c.want.Personas) || !slices.Equal(got.Channels, c.want.Channels) {
			t.Errorf("%s reads back %+v after the upgrade, want %+v", c.section, got, c.want)
		}
	}
	if !slices.Equal(platformFB.Personas, []string{"analyst"}) {
		t.Errorf("platform feedback's posting personas read back %v, want [analyst]", platformFB.Personas)
	}
	if conn.EscalateAfterHours != 12 || storage.HistoryDays != 90 || !general.AcknowledgeAuthor {
		t.Errorf("a setting beside the recipients changed: escalate %d, history %d, acknowledge %v",
			conn.EscalateAfterHours, storage.HistoryDays, general.AcknowledgeAuthor)
	}
}
