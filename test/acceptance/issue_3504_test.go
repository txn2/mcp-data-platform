//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3504: a failed test of the mail server says what kind of failure it
// is, and a stored password is not used with another server.
//
// Wire forms: PUT /api/v1/admin/settings/smtp takes a JSON object with port as a
// number and enabled as a boolean; POST .../smtp/test takes {"to"}.

func TestIssue3504_AFailedTestSaysItsKindOnly(t *testing.T) {
	const path = "/api/v1/admin/settings/smtp"
	c := connect(t)
	restore := smtpOff2906(t, c)
	body := map[string]any{"enabled": true, "host": "127.0.0.1", "port": 1, "from": "platform@example.com", "tls_mode": "none"}
	if status, out := c.rest(http.MethodPut, path, jsonBody(t, body)); status != http.StatusOK {
		t.Fatalf("saving the mail server: %d %v", status, out)
	}
	status, out := c.rest(http.MethodPost, path+"/test", jsonBody(t, map[string]any{"to": devOwnerEmail}))
	if status != http.StatusServiceUnavailable || out["failure"] != "unreachable" {
		t.Errorf("a server that does not answer: %d %v", status, out)
	}
	if text := asJSON(out); strings.Contains(text, "dial tcp") || strings.Contains(text, "refused:") {
		t.Errorf("the answer holds the raw error: %s", text)
	}

	body["username"], body["password"], body["enabled"] = "mailer", "kept-"+unique1579(), false
	if status, out := c.rest(http.MethodPut, path, jsonBody(t, body)); status != http.StatusOK {
		t.Fatalf("saving a password: %d %v", status, out)
	}
	if by := facts3502(c, "email")["password_changed_by"]; asString(by) == "" {
		t.Error("the page cannot say who changed the password last")
	}
	delete(body, "password")
	body["host"] = "elsewhere.example.com"
	if status, out := c.rest(http.MethodPut, path, jsonBody(t, body)); status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "Enter the password again") {
		t.Errorf("another server got the stored password: %d %v", status, out)
	}
	restore()
}
