//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2876: every notification says what happened. A site share
// reads as a site shared, not a comment; approval emails are their own
// category, which turning shares off does not silence; a webhook condition
// whose source was disabled is posted as no longer checked, not resolved, and
// a JSON receiver gets the platform's alert as platform.alert, not a person's
// notify.sent; a held API change is not titled "changed"; a send to an email
// channel whose recipients cannot be mailed says so, and so does its test.
//
// Wire forms: PUT /api/v1/portal/sites/{site}/access takes email and level as
// strings and notify as a boolean, true; PUT /api/v1/portal/notification-prefs
// takes categories as a JSON object, share "off" and then the object read
// back (#2906);
// PUT /api/v1/admin/settings/webhook-alert and .../api-changes take one JSON
// object each (thresholds as numbers, recipients' channels as an array of strings);
// PUT /api/v1/admin/webhooks/sources/{name} takes enabled as a boolean, false;
// /hooks/{source} takes a raw JSON body with a signature that does not verify;
// notify send takes action, channel, title and body as strings, sent as
// literal tools/call params; POST .../notification-channels/{name}/test takes
// no body.

// issue2876Await polls check until it holds or bound passes: the alerts are
// written by background loops a criterion does not drive.
func issue2876Await(t *testing.T, what string, bound time.Duration, check func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(bound)
	var last string
	for time.Now().Before(deadline) {
		ok, detail := check()
		if ok {
			return
		}
		last = detail
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("%s did not happen within %v; last look: %s", what, bound, last)
}

// issue2876History is the notification history's rows to recipient whose
// subject contains text, as "subject [category]".
func issue2876History(t *testing.T, recipient, text string) []string {
	t.Helper()
	status, body := connect(t).rest(http.MethodGet, "/api/v1/admin/notifications?per_page=200&recipient="+recipient, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the notification history: %d %v", status, body)
	}
	rows, _ := body["data"].([]any)
	var out []string
	for _, r := range rows {
		row, _ := r.(map[string]any)
		if s := fmt.Sprint(row["subject"]); strings.Contains(s, text) {
			out = append(out, s+" ["+fmt.Sprint(row["category"])+"]")
		}
	}
	return out
}

// TestIssue2876_ASiteShareSaysASiteWasShared: the owner shares a site with a
// person and asks for the email; it says the owner shared the site, under
// the share category, with nothing quoted as if the owner had written it.
func TestIssue2876_ASiteShareSaysASiteWasShared(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2876-share-")
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "notify": true})
	want := devOwnerEmail + ` shared the site "` + s.name + `" with you`
	got := issue2876History(t, emailPeer2604, s.name)
	if len(got) != 1 || got[0] != want+" [share]" {
		t.Fatalf("the share email reads %v; want %q under share", got, want)
	}
	for _, sub := range got {
		if strings.Contains(sub, "commented on") {
			t.Errorf("a site share reads as a comment: %s", sub)
		}
	}
}

// TestIssue2876_ApprovalEmailsReachAnAdministratorWithSharesOff: an
// administrator turns "Shares" off; a request for their approval still
// reaches them, queued as an approval, and the history's category says so.
func TestIssue2876_ApprovalEmailsReachAnAdministratorWithSharesOff(t *testing.T) {
	admin := connect(t)
	const prefs = "/api/v1/portal/notification-prefs"
	status, before := admin.rest(http.MethodGet, prefs, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the administrator's preferences: %d %v", status, before)
	}
	t.Cleanup(func() {
		_, _ = admin.rest(http.MethodPut, prefs, jsonBody(t, map[string]any{"categories": before["categories"]}))
	})
	status, off := admin.rest(http.MethodPut, prefs, jsonBody(t, map[string]any{"categories": map[string]any{"share": "off", "approval": "immediate"}}))
	if categories, _ := off["categories"].(map[string]any); status != http.StatusOK || categories["share"] != "off" {
		t.Fatalf("turning shares off: %d %v", status, off)
	}

	s := newSite2604(t, keyOwner2604, "acc2876-approve-")
	s.setEnv(t, s.key, "prod", map[string]any{"requires_approval": true})
	s.publish(t, s.key, "one")
	status, got := s.rest(t, s.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod", "reason": "acceptance 2876"})
	want2559(t, "the owner promoting to prod", status, http.StatusOK, got)
	if got["status"] != "awaiting_approval" {
		t.Fatalf("the promote did not wait on Approvals: %v", got["_raw"])
	}
	asked := issue2876History(t, emailAdminKC2604, "release 1 of site "+s.name)
	if len(asked) != 1 || !strings.HasSuffix(asked[0], "[approval]") {
		t.Fatalf("an administrator with shares off was sent %v; want one approval request under approval", asked)
	}
}

// TestIssue2876_ADisabledSourcesConditionIsNoLongerChecked: a webhook source
// gets requests whose signature does not verify until its unauthorized share
// alerts; the warning reaches a Mattermost channel and, as platform.alert, a
// JSON channel. The source is then disabled: the channel is told the
// condition is no longer checked because the source was disabled, and is
// never told it resolved.
func TestIssue2876_ADisabledSourcesConditionIsNoLongerChecked(t *testing.T) {
	c := connectFor(t, 10*time.Minute)
	mm := "acc-2876-mm-" + unique1579()
	env := issue2148Channel(t, c, mm)
	receiver := issue1996Source(t, c, 300)
	hook := issue1996Connection(t, c, issue1996SelfURL()+"/hooks/"+receiver, map[string]any{"hmac_preset": "platform"})
	jsonCh := issue1997Channel(t, c, hook, "json")

	src := issue2121Source(t, c, "acc2876-off")
	body := issue2149Quiet(mm)
	body["recipients"] = map[string]any{"channels": []string{mm, jsonCh}}
	body["sources"] = map[string]any{src: map[string]any{"unauthorized_percent": map[string]any{"warning": 50, "critical": 0}}}
	putSettings(t, c, issue2149Path, body)

	for i := range 25 {
		payload := []byte(fmt.Sprintf(`{"id":"bad-%d","type":"x"}`, i))
		res, _ := issue1870Post(t, baseURL(), src, "application/json", payload, map[string]string{"X-Signature": "sha256=00"})
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("a request that does not verify answered %d", res.StatusCode)
		}
	}
	title := "100% of webhook source " + src + "'s requests were unauthorized"
	issue2876Await(t, "the unauthorized warning", 4*time.Minute, func() (bool, string) {
		n := issue2148Count(t, env, "WARNING: "+title)
		return n == 1, fmt.Sprintf("%d warning posts", n)
	})
	ev := issue1997Landed(t, c, receiver, "WARNING: "+title)
	if ev.typ != "platform.alert" || ev.payload["type"] != "platform.alert" {
		t.Errorf("the JSON receiver got the platform's alert as %q (envelope %v); want platform.alert", ev.typ, ev.payload["type"])
	}

	status, out := c.rest(http.MethodPut, "/api/v1/admin/webhooks/sources/"+src, jsonBody(t, map[string]any{
		"enabled": false,
		"auth":    map[string]any{"mode": "hmac", "secret": "", "signature_header": "X-Signature", "prefix": "sha256="},
		"config":  map[string]any{"event_id_path": "$.id", "event_type_path": "$.type"},
	}))
	if status != http.StatusOK || out["enabled"] != false {
		t.Fatalf("disabling the source: %d %v", status, out)
	}
	issue2876Await(t, "the no-longer-checked post", 4*time.Minute, func() (bool, string) {
		n := issue2148Count(t, env, "No longer checked: "+title, "was disabled")
		return n == 1, fmt.Sprintf("%d no-longer-checked posts", n)
	})
	if n := issue2148Count(t, env, "Resolved: "+title); n != 0 {
		t.Errorf("a condition nobody fixed was posted as resolved %d times", n)
	}
}

// TestIssue2876_AHeldAPIChangeIsNotCalledChanged: a spec checked with
// hold_changes finds a change; the channel is told it waits for review, not
// that the spec changed, since the copy in use did not.
func TestIssue2876_AHeldAPIChangeIsNotCalledChanged(t *testing.T) {
	admin := connect(t)
	env := alertChannel(t, admin)
	putSettings(t, admin, "/api/v1/admin/settings/api-changes", alertChannels(chanAlerts))
	up := newIssue2483Upstream(t, admin, "acc-2876-hold", issue2483V1, `"v1"`)
	catalog := issue2483Catalog(t, admin, "acc-2876-hold", map[string]any{"source_kind": "url", "source_url": up.url})
	issue2483Watch(t, admin, catalog, map[string]any{"refresh_interval": "24h", "hold_changes": true, "upstream_url": ""})
	up.publish(issue2483V2, `"v2"`)
	change, _ := issue2483Refresh(t, admin, catalog)["change"].(map[string]any)
	if change == nil || change["status"] != "pending" {
		t.Fatalf("a held change: want pending, got %v", change)
	}
	held := "API spec change waiting for review: " + catalog + "/pets"
	issue2876Await(t, "the held change's report", 90*time.Second, func() (bool, string) {
		return postsContain(t, env, held), "not posted yet"
	})
	if postsContain(t, env, "API spec changed: "+catalog+"/pets") {
		t.Error("a held change was reported as the spec having changed")
	}
}

// TestIssue2876_AnEmailChannelNobodyCanBeMailedSaysSo: an email channel whose
// only recipient is an API key's address that mail cannot reach: a send
// through notify queues nothing and says the recipients cannot be mailed, not
// that the session sent too many; Send test fails saying the same.
func TestIssue2876_AnEmailChannelNobodyCanBeMailedSaysSo(t *testing.T) {
	c := connect(t)
	name := "acc-2876-keys-" + unique1579()
	putChannel(t, c, name, map[string]any{"kind": "email", "recipients": []string{"acc-2876-svc@apikey.local"}})
	t.Cleanup(func() { deleteChannel(t, c, name) })

	out := c.call("notify", map[string]any{"action": "send", "channel": name, "title": "acc-2876", "body": "nobody can read this"})
	detail := fmt.Sprint(out["detail"])
	if q, _ := out["queued"].(float64); q != 0 || !strings.Contains(detail, "has an address mail can be sent to") {
		t.Fatalf("the send to an unmailable list: %v", out)
	}
	if strings.Contains(detail, "too many messages") {
		t.Errorf("the empty send was blamed on the session's rate: %s", detail)
	}
	status, tested := testChannel(t, c, name)
	if status == http.StatusOK && tested["delivered"] == true {
		t.Fatalf("Send test reported a list nobody can be mailed as delivered: %v", tested)
	}
	if !strings.Contains(fmt.Sprint(tested), "no recipient mail can be sent to") {
		t.Errorf("Send test does not say why it failed: %d %v", status, tested)
	}
}
