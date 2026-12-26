//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3492: a mailbox is tried before its source is saved, its
// folders can be chosen, and its stored password goes to no other server.
//
// Wire forms: try/mailbox takes one JSON object whose imap is the source's own
// settings. No parameter admits a second form.

func TestIssue3492_AMailboxIsTried(t *testing.T) {
	c := connect(t)
	name, folder, _ := issue2247Setup(t, c)
	settings := asMap(asMap(issue2247Source(t, name, folder, "")["config"])["imap"])
	try := func(source, password string, more map[string]any) map[string]any {
		status, out := c.rest(http.MethodPost, adminWebhooks+"try/mailbox", jsonBody(t, map[string]any{
			"source": source, "username": issue2247User, "password": password, "imap": with(settings, more),
		}))
		if status != http.StatusOK {
			t.Fatalf("trying the mailbox: %d %v", status, out)
		}
		if containsAny(asJSONString(t, out), issue2247Password) {
			t.Error("the answer holds the password")
		}
		return out
	}
	out := try("", issue2247Password, nil)
	stateIs(t, "the dev mailbox", out, "works")
	if itemNamed(rows(t, out, "folders"), folder)["messages"] != float64(4) {
		t.Errorf("its folders: %v", out["folders"])
	}
	stateIs(t, "a wrong password", try("", "wrong", nil), "refused")
	stateIs(t, "a port nothing answers at", try("", issue2247Password, map[string]any{"port": 9}), "down")
	stateIs(t, "the stored password at its server", try(name, "", nil), "works")
	stateIs(t, "the stored password at another server", try(name, "", map[string]any{"host": "localhost"}), "enter_again")
	recorded(t, "webhook_try_mailbox", name, issue2247Password)

	body := issue2247Source(t, name, folder, "")
	delete(body, "name")
	delete(body, "connection")
	body["config"] = map[string]any{"input": "imap", "imap": with(settings, map[string]any{"host": "localhost"})}
	if status, out := c.rest(http.MethodPut, adminWebhooks+"sources/"+name, jsonBody(t, body)); status != http.StatusBadRequest {
		t.Errorf("another server is saved with the stored password: %d %v", status, out)
	}
}
