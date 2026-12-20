//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2903: a Reply-To for email notifications. A script's
// platform.notify(reply_to=) on an email channel delivers with that Reply-To
// header and From left the platform's own; a value holding a line break, a
// list, a name or angle brackets is never written into a header: the message
// is still delivered, with the channel's default Reply-To, no injected header
// and no extra recipient, and the run's posts say why; the notify tool answers
// with the Reply-To used and the reason a value was not, and a webhook channel
// ignores reply_to saying so; an email channel's default is checked, read back
// and cleared through the admin channel route, and refused on another kind;
// manage_script help documents the argument and a script test asserts on it.
//
// Wire forms: platform.notify takes reply_to as a Starlark string, and left
// out; the notify tool's reply_to is a JSON string (the schema admits no other
// form), sent and left out; the admin channel PUT takes reply_to as a JSON
// string, sent, sent empty, and left out; the run posts route takes the script
// and run in its path.

const (
	owner2903  = "acc-2903-owner@example.com"
	victim2903 = "acc-2903-victim@example.com"
)

// chan2903 is a channel name of its own for one run of one criterion. A
// channel's hourly cap counts what was sent under its name, so a name shared
// by repeated runs reaches the cap and refuses the send.
func chan2903(kind string) string { return "acc-2903-" + kind + "-" + unique1579() }

// headerValues2903 is every value Mailpit read for a header, matched without
// regard to case.
func headerValues2903(m mail2743, name string) []string {
	var out []string
	for k, v := range m.headers {
		if !strings.EqualFold(k, name) {
			continue
		}
		vals, _ := v.([]any)
		for _, x := range vals {
			s, _ := x.(string)
			out = append(out, s)
		}
	}
	return out
}

// replyTo2903 is the message's one Reply-To header value, or "" with none.
func replyTo2903(t *testing.T, m mail2743) string {
	t.Helper()
	vals := headerValues2903(m, "Reply-To")
	if len(vals) > 1 {
		t.Fatalf("the message carries %d Reply-To headers: %v", len(vals), vals)
	}
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

// runScript2903 saves and runs a script that calls body inside main, and
// returns the script and run ids.
func runScript2903(t *testing.T, c *client, name, body string) (string, string) {
	t.Helper()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "display_name": "Acceptance 2903",
		"source": "def main():\n    \"\"\"Alerts on a contact form.\"\"\"\n" + body,
	}, nil)
	t.Cleanup(func() { c.call("manage_script", map[string]any{"command": "delete", "name": name}) })
	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	scriptID, _ := got["id"].(string)
	run := c.call("run_script", map[string]any{"name": name})
	runID, _ := run["run_id"].(string)
	if s, _ := run["status"].(string); s != "succeeded" || runID == "" {
		t.Fatalf("run: %v", run)
	}
	return scriptID, runID
}

// posts2903 waits for a run's posts to number want and returns them.
func posts2903(t *testing.T, c *client, scriptID, runID string, want int) []map[string]any {
	t.Helper()
	path := "/api/v1/portal/scripts/" + scriptID + "/runs/" + runID + "/posts"
	var out []map[string]any
	waitFor(t, "the run's posts", func() (bool, string) {
		code, body := c.rest(http.MethodGet, path, nil)
		list, _ := body["posts"].([]any)
		if code != http.StatusOK || len(list) != want {
			return false, fmt.Sprint(code, " ", len(list), " posts")
		}
		out = out[:0]
		for _, p := range list {
			post, _ := p.(map[string]any)
			out = append(out, post)
		}
		return true, ""
	})
	return out
}

// TestIssue2903_AScriptsReplyToReachesTheEmail: platform.notify(reply_to=)
// on an email channel delivers with that address as the Reply-To, From stays
// the platform's sender, and the run's post names the Reply-To as the
// script's.
func TestIssue2903_AScriptsReplyToReachesTheEmail(t *testing.T) {
	chanForms2903 := chan2903("forms")
	c := connect(t)
	putChannel(t, c, chanForms2903, map[string]any{"kind": "email", "recipients": []string{owner2903}})
	t.Cleanup(func() { deleteChannel(t, c, chanForms2903) })

	marker := fmt.Sprintf("acc-2903 visitor %d", time.Now().UnixNano())
	scriptID, runID := runScript2903(t, c, fmt.Sprintf("acc-2903-visitor-%s", unique1579()), fmt.Sprintf(
		"    platform.notify(channel = %q, title = %q, body = \"Pricing question\", reply_to = \"dana.reyes@example.org\")\n",
		chanForms2903, marker))

	m := mailTo2743(t, marker, owner2903)
	if rt := replyTo2903(t, m); !strings.Contains(rt, "dana.reyes@example.org") {
		t.Errorf("Reply-To = %q, want the visitor's address", rt)
	}
	for _, from := range headerValues2903(m, "From") {
		if strings.Contains(from, "dana.reyes") {
			t.Errorf("From %q carries the visitor's address; it must stay the platform's sender", from)
		}
	}
	post := posts2903(t, c, scriptID, runID, 1)[0]
	if post["reply_to"] != "dana.reyes@example.org" || post["reply_to_from"] != "sender" || post["reply_to_refused"] != nil {
		t.Errorf("the run's post reads %v", post)
	}
}

// TestIssue2903_AValueThatIsNotOneAddressIsNeverAHeader: four values a form
// visitor could type, each delivered with the channel's default Reply-To, no
// Bcc header and nothing sent to the address the value tried to add; the
// run's posts give each reason without the value.
func TestIssue2903_AValueThatIsNotOneAddressIsNeverAHeader(t *testing.T) {
	chanDefault2903 := chan2903("default")
	c := connect(t)
	putChannel(t, c, chanDefault2903, map[string]any{
		"kind": "email", "recipients": []string{owner2903}, "reply_to": "web-team@example.com",
	})
	t.Cleanup(func() { deleteChannel(t, c, chanDefault2903) })

	stamp := time.Now().UnixNano()
	values := []struct{ form, value, reason string }{
		{"crlf", "dana@example.org\r\nBcc: " + victim2903, "held a line break"},
		{"list", "dana@example.org, " + victim2903, "held more than one address"},
		{"name", `Dana <dana@example.org>`, "held a name or angle brackets; give the address alone"},
		{"noat", "dana.example.org", "is not an email address"},
	}
	var body strings.Builder
	for _, v := range values {
		fmt.Fprintf(&body, "    platform.notify(channel = %q, title = %q, body = \"hello\", reply_to = %q)\n",
			chanDefault2903, fmt.Sprintf("acc-2903 %s %d", v.form, stamp), v.value)
	}
	// %q writes the carriage return and line feed as \r\n escapes, which
	// Starlark reads back as the two characters a form value would carry.
	scriptID, runID := runScript2903(t, c, fmt.Sprintf("acc-2903-bad-%s", unique1579()), body.String())

	for _, v := range values {
		m := mailTo2743(t, fmt.Sprintf("acc-2903 %s %d", v.form, stamp), owner2903)
		if rt := replyTo2903(t, m); !strings.Contains(rt, "web-team@example.com") || strings.Contains(rt, "dana") {
			t.Errorf("%s: Reply-To = %q, want the channel's web-team@example.com", v.form, rt)
		}
		if bcc := headerValues2903(m, "Bcc"); len(bcc) > 0 {
			t.Errorf("%s: the message carries a Bcc header %v", v.form, bcc)
		}
	}
	out := getJSON(t, mailpitBase()+"/api/v1/search?query="+url.QueryEscape("to:"+victim2903), "")
	if msgs, _ := out["messages"].([]any); len(msgs) != 0 {
		t.Errorf("%d message(s) reached the address a value tried to add", len(msgs))
	}

	got := map[string]bool{}
	for _, p := range posts2903(t, c, scriptID, runID, len(values)) {
		reason, _ := p["reply_to_refused"].(string)
		got[reason] = true
		if p["reply_to"] != "web-team@example.com" || p["reply_to_from"] != "channel" {
			t.Errorf("a post went with %v from %v, want the channel's", p["reply_to"], p["reply_to_from"])
		}
		if strings.Contains(fmt.Sprint(p), "victim") {
			t.Errorf("a post repeats the refused value: %v", p)
		}
	}
	for _, v := range values {
		if !got[v.reason] {
			t.Errorf("no post says reply_to %s; posts said %v", v.reason, got)
		}
	}
}

// TestIssue2903_TheNotifyToolSaysWhatItSentWith: the notify tool answers with
// the Reply-To an email post carries, says why a value was not used, and a
// webhook channel ignores reply_to saying so.
func TestIssue2903_TheNotifyToolSaysWhatItSentWith(t *testing.T) {
	chanDefault2903 := chan2903("default")
	chanHook2903 := chan2903("hook")
	c := connect(t)
	putChannel(t, c, chanDefault2903, map[string]any{
		"kind": "email", "recipients": []string{owner2903}, "reply_to": "web-team@example.com",
	})
	t.Cleanup(func() { deleteChannel(t, c, chanDefault2903) })
	putChannel(t, c, chanHook2903, map[string]any{"kind": "webhook", "connection": "api-test"})
	t.Cleanup(func() { deleteChannel(t, c, chanHook2903) })

	stamp := time.Now().UnixNano()
	send := func(channel, form string, replyTo *string) map[string]any {
		args := map[string]any{"action": "send", "channel": channel, "title": fmt.Sprintf("acc-2903 tool %s %d", form, stamp)}
		if replyTo != nil {
			args["reply_to"] = *replyTo
		}
		return c.call("notify", args)
	}
	plain, crlf := "dana@example.org", "dana@example.org\r\nBcc: "+victim2903

	if out := send(chanDefault2903, "plain", &plain); out["reply_to"] != plain || out["reply_to_from"] != "sender" {
		t.Errorf("a plain reply_to answered %v", out)
	}
	if out := send(chanDefault2903, "absent", nil); out["reply_to"] != "web-team@example.com" || out["reply_to_from"] != "channel" {
		t.Errorf("no reply_to answered %v, want the channel's", out)
	}
	out := send(chanDefault2903, "crlf", &crlf)
	detail, _ := out["detail"].(string)
	if out["reply_to"] != "web-team@example.com" ||
		!strings.Contains(detail, "reply_to held a line break, so it was not used; sent with the channel's Reply-To, web-team@example.com") {
		t.Errorf("a line break answered %v", out)
	}
	if strings.Contains(detail, "victim") {
		t.Errorf("the answer repeats the refused value: %q", detail)
	}
	if m := mailTo2743(t, fmt.Sprintf("acc-2903 tool crlf %d", stamp), owner2903); !strings.Contains(replyTo2903(t, m), "web-team@example.com") {
		t.Errorf("the tool's post went with Reply-To %q", replyTo2903(t, m))
	}

	hook := send(chanHook2903, "hook", &plain)
	hookDetail, _ := hook["detail"].(string)
	if hook["reply_to"] != nil || !strings.Contains(hookDetail, "only an email channel has a Reply-To") {
		t.Errorf("a webhook channel answered %v", hook)
	}
}

// TestIssue2903_AChannelDefaultIsCheckedReadBackAndCleared: the admin route
// stores an email channel's Reply-To trimmed and reads it back; a PUT, which
// replaces the channel, clears it with an empty value and with none; and a
// value that is not one plain address, or one set on a webhook channel, is
// refused.
func TestIssue2903_AChannelDefaultIsCheckedReadBackAndCleared(t *testing.T) {
	chanForms2903 := chan2903("forms")
	c := connect(t)
	t.Cleanup(func() { deleteChannel(t, c, chanForms2903) })
	view := putChannel(t, c, chanForms2903, map[string]any{
		"kind": "email", "recipients": []string{owner2903}, "reply_to": "  web-team@example.com ",
	})
	if view["reply_to"] != "web-team@example.com" {
		t.Errorf("the stored channel reads reply_to %v", view["reply_to"])
	}
	_, got := c.rest(http.MethodGet, "/api/v1/admin/notification-channels/"+chanForms2903, nil)
	if got["reply_to"] != "web-team@example.com" {
		t.Errorf("GET reads reply_to %v", got["reply_to"])
	}
	if view := putChannel(t, c, chanForms2903, map[string]any{"kind": "email", "recipients": []string{owner2903}, "reply_to": ""}); view["reply_to"] != nil {
		t.Errorf("an empty reply_to left %v", view["reply_to"])
	}
	if view := putChannel(t, c, chanForms2903, map[string]any{"kind": "email", "recipients": []string{owner2903}}); view["reply_to"] != nil {
		t.Errorf("a body with no reply_to stored %v", view["reply_to"])
	}

	refusals := []struct {
		name string
		body map[string]any
		want string
	}{
		{
			"a name and a list",
			map[string]any{"kind": "email", "recipients": []string{owner2903}, "reply_to": "Web <web@example.com>, s@example.com"},
			"enter one address with no name, such as support@example.com",
		},
		{
			"a line break",
			map[string]any{"kind": "email", "recipients": []string{owner2903}, "reply_to": "web@example.com\r\nBcc: " + victim2903},
			"reply_to held a line break",
		},
		{
			"a webhook",
			map[string]any{"kind": "webhook", "connection": "api-test", "reply_to": "web@example.com"},
			"reply_to is for an email channel",
		},
	}
	for _, r := range refusals {
		status, out := c.rest(http.MethodPut, "/api/v1/admin/notification-channels/acc-2903-refused", jsonBody(t, r.body))
		if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out), r.want) {
			t.Errorf("%s answered %d %v, want 400 saying %q", r.name, status, out, r.want)
		}
	}
}

// TestIssue2903_HelpDocumentsItAndATestAssertsOnIt: manage_script help names
// reply_to on platform.notify, and a script's test replaying a draft reads the
// value the script sent from testing.outputs().notifies.
func TestIssue2903_HelpDocumentsItAndATestAssertsOnIt(t *testing.T) {
	chanForms2903 := chan2903("forms")
	c := connect(t)
	_, raw, err := c.callRaw("manage_script", map[string]any{"command": "help"})
	// The help is a JSON document, so its quotes arrive escaped.
	help := strings.ReplaceAll(raw, `\"`, `"`)
	if err != nil || !strings.Contains(help, `reply_to="", people=None)`) || !strings.Contains(help, `testing.outputs().notifies[0]["reply_to"]`) {
		t.Errorf("manage_script help does not document reply_to (err %v)", err)
	}

	putChannel(t, c, chanForms2903, map[string]any{"kind": "email", "recipients": []string{owner2903}})
	t.Cleanup(func() { deleteChannel(t, c, chanForms2903) })
	name := "acc-2903-test-" + unique1579()
	source := fmt.Sprintf(`def main():
    """Alerts on a contact form."""
    platform.notify(channel = %q, title = "acc-2903 draft", body = "hello", reply_to = "dana.reyes@example.org")
`, chanForms2903)
	ran := c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source, "allow_writes": true})
	recording, _ := ran["recording"].(string)
	if ran["status"] != "succeeded" || recording == "" {
		t.Fatalf("the draft: %v", ran)
	}
	test := fmt.Sprintf(`
def test_reply_to():
    """The alert replies to the visitor."""
    testing.replay(%q)
    main()
    assert.eq(testing.outputs().notifies[0]["reply_to"], "dana.reyes@example.org")
`, recording)
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source + test})
	if !testsPassed(out) {
		t.Errorf("the script's test did not pass: %v", out)
	}
}
