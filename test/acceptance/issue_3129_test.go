//go:build integration

package acceptance

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3129: an administrator creates a mailbox source naming the
// one person who sets its password, with no password; it is saved disabled
// and cannot be enabled until that person sets the password from the Mailbox
// password card on their Profile page; then it is enabled and polls. The
// card, the editor's "A person sets it" choice and the source page's
// "Waiting for a password" are the vitest cases of
// ui/src/pages/profile/MailboxPasswordCards.test.tsx and
// ui/src/pages/webhooks/mailboxPassword.test.tsx, which read these routes.
//
// The password is the dev Dovecot account's (issue2247Password): the one a
// poll can sign in with. The threat model's sinks are each searched for it, as
// written and in base64, hex, URL- and JSON-escaped forms (forms2363): every
// API answer of the criteria, the audit rows and call records written since
// the test began, each replica's log lines written since then, and the events
// the source filed.
//
// Wire forms: POST /api/v1/admin/webhooks/sources takes the admin API's JSON
// object with auth {mode, username, secret_setter} and no secret, enabled sent
// as false and left out; PUT /api/v1/admin/webhooks/sources/{name} takes the
// same object with enabled true and an empty or absent auth.secret, which
// keeps the stored one; PUT /api/v1/portal/mailbox-passwords/{name} takes a
// JSON object {password: string}; GET /api/v1/portal/mailbox-passwords takes
// no parameters.

// source3129 is a mailbox source on the dev server naming setter as the
// person who sets its password, reading folder, holding no password.
func source3129(t *testing.T, name, folder, setter string) map[string]any {
	t.Helper()
	body := issue2247Source(t, name, folder, "")
	body["auth"] = map[string]any{"mode": "imap", "username": issue2247User, "secret_setter": setter}
	return body
}

// folder3129 makes a folder holding one message an allowed sender sent.
func folder3129(t *testing.T) (folder, run string) {
	t.Helper()
	run = strconv.FormatInt(time.Now().UnixNano()%1_000_000_000_000, 36)
	folder = "Password-" + run
	mb := issue2247Mailbox(t)
	if err := mb.Create(folder, nil).Wait(); err != nil {
		t.Fatalf("creating folder %s: %v", folder, err)
	}
	t.Cleanup(func() { _ = mb.Delete(folder).Wait() })
	kept, _ := issue2247Messages(run)
	issue2247Append(t, mb, folder, kept)
	return folder, run
}

// sourceAuth3129 is the source's auth as the admin API shows it.
func sourceAuth3129(t *testing.T, c *client, name string) (map[string]any, map[string]any) {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/admin/webhooks/sources/"+name, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading %s: %d %v", name, status, out)
	}
	src, _ := out["source"].(map[string]any)
	auth, _ := src["auth"].(map[string]any)
	return src, auth
}

// enable3129 sends the source's settings with enabled true, as the portal's
// Enable does: no password, so the stored one is kept.
func enable3129(t *testing.T, c *client, name, folder, setter string) (int, map[string]any) {
	t.Helper()
	body := source3129(t, name, folder, setter)
	delete(body, "name")
	delete(body, "connection")
	body["enabled"] = true
	return c.rest(http.MethodPut, "/api/v1/admin/webhooks/sources/"+name, jsonBody(t, body))
}

// cards3129 is the Mailbox password cards c's person sees.
func cards3129(t *testing.T, c *client) (string, []map[string]any) {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/mailbox-passwords", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the Mailbox password cards: %d %v", status, out)
	}
	return stringOf(out), asList(out["cards"])
}

// TestIssue3129_AMailboxWaitsForItsPasswordAndCannotBeEnabled: a source
// naming a person and holding no password is created, disabled, whether
// enabled is sent false or left out; enabling it is refused with a message
// saying the password is missing and who sets it; its page says who sets it
// and that no password is set.
func TestIssue3129_AMailboxWaitsForItsPasswordAndCannotBeEnabled(t *testing.T) {
	admin := connect(t)
	folder, _ := folder3129(t)
	for _, form := range []string{"enabled false", "enabled left out"} {
		t.Run(form, func(t *testing.T) {
			name := issue1870Name("pw-3129")
			body := source3129(t, name, folder, devOwnerEmail)
			if form == "enabled false" {
				body["enabled"] = false
			}
			issue1870Create(t, admin, body)
			src, auth := sourceAuth3129(t, admin, name)
			if src["enabled"] != false || auth["secret_set"] != false || auth["secret_setter"] != devOwnerEmail {
				t.Errorf("the source is not saved disabled, waiting for %s: %v", devOwnerEmail, src)
			}
			status, out := enable3129(t, admin, name, folder, devOwnerEmail)
			text := stringOf(out)
			if status < 400 || !strings.Contains(text, "has no password") || !strings.Contains(text, devOwnerEmail) {
				t.Errorf("enabling a source with no password answered %d %s", status, text)
			}
			if src, _ := sourceAuth3129(t, admin, name); src["enabled"] != false {
				t.Errorf("the refused enable left the source enabled: %v", src)
			}
		})
	}
}

// TestIssue3129_TheNamedPersonSetsThePasswordAndTheSourcePolls: the named
// person's Profile lists the source; another person sees no card and is
// refused setting it; the named person sets it; the source then shows who set
// it, is enabled, and files the folder's message; and no answer, audit row,
// call record, log line or event holds the password.
func TestIssue3129_TheNamedPersonSetsThePasswordAndTheSourcePolls(t *testing.T) {
	start := time.Now().UTC()
	logs := logOffsets3116(t)
	admin, owner, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	folder, run := folder3129(t)
	name := issue1870Name("pw-3129")
	issue1870Create(t, admin, source3129(t, name, folder, devOwnerEmail))
	var answers []string

	text, cards := cards3129(t, owner)
	answers = append(answers, text)
	var card map[string]any
	for _, c := range cards {
		if c["source"] == name {
			card = c
		}
	}
	if card == nil || card["set"] != false || card["enabled"] != false {
		t.Fatalf("the named person's Profile does not list %s waiting for its password: %s", name, text)
	}
	if text, _ := cards3129(t, peer); strings.Contains(text, name) {
		t.Errorf("another person's Profile lists %s: %s", name, text)
	}

	status, out := peer.rest(http.MethodPut, "/api/v1/portal/mailbox-passwords/"+name, jsonBody(t, map[string]any{"password": issue2247Password}))
	answers = append(answers, stringOf(out))
	if status != http.StatusForbidden {
		t.Errorf("another person set the password: %d %v", status, out)
	}
	if _, auth := sourceAuth3129(t, admin, name); auth["secret_set"] != false {
		t.Fatalf("another person's attempt set a password: %v", auth)
	}

	status, out = owner.rest(http.MethodPut, "/api/v1/portal/mailbox-passwords/"+name, jsonBody(t, map[string]any{"password": issue2247Password}))
	answers = append(answers, stringOf(out))
	if status != http.StatusOK || out["set"] != true || out["set_by"] != devOwnerEmail {
		t.Fatalf("the named person's password was not saved: %d %v", status, out)
	}

	src, auth := sourceAuth3129(t, admin, name)
	answers = append(answers, stringOf(src))
	if auth["secret_set"] != true || auth["secret_set_by"] != devOwnerEmail || asString(auth["secret_set_at"]) == "" {
		t.Errorf("the source does not show who set its password and when: %v", auth)
	}
	status, out = enable3129(t, admin, name, folder, devOwnerEmail)
	answers = append(answers, stringOf(out))
	if status != http.StatusOK {
		t.Fatalf("enabling the source once its password is set answered %d %v", status, out)
	}
	rows := issue2247Await(t, admin, name)
	if len(rows) != 1 || !strings.Contains(stringOf(rows[0]), run) {
		t.Errorf("the source did not file the folder's message: %v", rows)
	}
	text, _ = cards3129(t, owner)
	answers = append(answers, text)

	waitFor(t, "the audit row of the person's save, naming them", func() (bool, string) {
		n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE timestamp >= $1 AND tool_name = 'secret_set' AND user_email = $2`, start, devOwnerEmail)
		return n >= 1, strconv.Itoa(n) + " rows"
	})
	canaries := map[string]string{"mailbox password": issue2247Password}
	noCanary(t, "the criteria's answers", []byte(strings.Join(answers, "\n")), canaries)
	noCanary(t, "the source's events", []byte(stringOf(rows)), canaries)
	noCanary(t, "audit rows", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a WHERE a.timestamp >= $1`, start)), canaries)
	noCanary(t, "call records", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(c)::text, E'\n'), '') FROM call_records c WHERE c.created_at >= $1`, start)), canaries)
	noCanary(t, "the replicas' log lines", []byte(logsSince3116(t, logs)), canaries)
	// The mailbox fixture's password is a fixed word other criteria also send,
	// so a whole-store search for it would find their rows. The setter this
	// route stores through is the one #3116's criterion searches every table,
	// object and log for with a value unique to its run (everyStoreHoldsNo).
}
