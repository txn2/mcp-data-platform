//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2970: an audit row records what was called, not what was
// carried. A call whose arguments hold a 2 MB request body writes a row whose
// parameters stay under the per-row bound, name the body's full length, and
// keep method, path and connection whole; a secret in the body is redacted
// before anything is cut, so no prefix of it survives; and request_chars is
// the call's full size.
//
// Wire forms: api_invoke_endpoint takes connection, method and path as
// strings, and body both as a JSON object and as a string holding JSON (each
// sent); manage_script takes command, name, description and source as
// strings; run_script takes name a string and wait_seconds a number. GET
// /api/v1/admin/audit/events takes tool_name, session_id, source, user_id and
// per_page in the query.

const (
	bodyChars2970 = 2_000_000
	secret2970    = "s3cret-2970-do-not-store-7f3a"
	// rowBound2970 is audit.max_parameters_chars' default with room for the
	// row's JSON framing as the admin API returns it.
	rowBound2970 = 65536 + 4096
)

// body2970 is a request body holding a secret under a sensitive key, first,
// and two megabytes of data after it.
func body2970() map[string]any {
	return map[string]any{"password": secret2970, "data": strings.Repeat("a", bodyChars2970)}
}

// awaitRow2970 waits for the newest audit row of tool in this session.
func awaitRow2970(t *testing.T, admin *client, query string) map[string]any {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		if rows := admin.list("/api/v1/admin/audit/events?" + query + "&per_page=5"); len(rows) > 0 {
			row, _ := rows[0].(map[string]any)
			return row
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("no audit row for %s within 30s", query)
	return nil
}

// noSecret2970 fails when the row holds the secret in any form a sink check
// searches for.
func noSecret2970(t *testing.T, raw string) {
	t.Helper()
	for form, v := range map[string]string{
		"as written": secret2970,
		"base64":     base64.StdEncoding.EncodeToString([]byte(secret2970)),
		"hex":        hex.EncodeToString([]byte(secret2970)),
		"URL":        url.QueryEscape(secret2970),
		"a prefix":   secret2970[:12],
	} {
		if strings.Contains(raw, v) {
			t.Errorf("the audit row holds the secret (%s)", form)
		}
	}
}

// truncated2970 is the marker a cut value ends with, naming its full length.
var truncated2970 = regexp.MustCompile(`\[truncated: (\d+) chars\]`)

// checkRow2970 holds one row to the bound: small arguments whole, the body
// cut with its full length named, and the secret nowhere.
func checkRow2970(t *testing.T, row map[string]any) {
	t.Helper()
	params, _ := row["parameters"].(map[string]any)
	if params == nil {
		t.Fatalf("the row has no parameters: %v", row)
	}
	raw, _ := json.Marshal(params)
	if len(raw) > rowBound2970 {
		t.Errorf("the row's parameters take %d characters, over the bound", len(raw))
	}
	if params["method"] != "POST" || params["path"] != "/v1/echo" || params["connection"] != "api-test-fixture" {
		t.Errorf("method, path and connection are not whole: %v %v %v", params["method"], params["path"], params["connection"])
	}
	m := truncated2970.FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatalf("nothing in the row says it was cut: %.400s", raw)
	}
	if n, _ := strconv.Atoi(m[1]); n < bodyChars2970 {
		t.Errorf("the row names %d characters for the cut body, want its full length, at least %d", n, bodyChars2970)
	}
	noSecret2970(t, string(raw))
}

// TestIssue2970_ALargeBodyIsCutAndNamedInTheRow sends the body as an object
// and as a string of JSON: each row stays under the bound, keeps the call's
// small arguments, names the body's length, holds no part of the secret, and
// records the call's full size in request_chars.
func TestIssue2970_ALargeBodyIsCutAndNamedInTheRow(t *testing.T) {
	admin := connect(t)
	asText, _ := json.Marshal(body2970())
	for name, body := range map[string]any{"object": body2970(), "string": string(asText)} {
		t.Run(name, func(t *testing.T) {
			c := connect(t)
			args := map[string]any{"connection": "api-test-fixture", "method": "POST", "path": "/v1/echo", "body": body}
			if _, _, err := c.callRaw("api_invoke_endpoint", args); err != nil {
				t.Fatalf("api_invoke_endpoint: %v", err)
			}
			// The platform takes session_id off the arguments before the
			// call is measured; the rest is what the tool was sent.
			delete(args, "session_id")
			sent, _ := json.Marshal(args)
			row := awaitRow2970(t, admin, "tool_name=api_invoke_endpoint&session_id="+url.QueryEscape(c.sessionID))
			checkRow2970(t, row)
			if got, _ := row["request_chars"].(float64); int(got) != len(sent) {
				t.Errorf("request_chars = %v, want the call's full size %d", row["request_chars"], len(sent))
			}
		})
	}
}

// script2970 sends the same body from a managed script.
const script2970 = `def main():
    """Posts a large body with a secret in it to the fixture."""
    platform.call("api_invoke_endpoint", {
        "connection": "api-test-fixture",
        "method": "POST",
        "path": "/v1/echo",
        "body": {"password": "` + secret2970 + `", "data": "a" * 2000000},
        "purpose": "Acceptance #2970: a run posts a large body.",
    })
`

// TestIssue2970_AScriptsLargeBodyIsCutInItsRow is the ticket's report: a
// script's call with a 2 MB body is held to the same bound, and its row says
// the call was over two million characters.
func TestIssue2970_AScriptsLargeBodyIsCutInItsRow(t *testing.T) {
	admin := connect(t)
	name := "acceptance-2970-" + unique1579()
	admin.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #2970: a run posts a large body.", "source": script2970}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	admin.call("run_script", map[string]any{"name": name, "wait_seconds": 120})
	row := awaitRow2970(t, admin, "tool_name=api_invoke_endpoint&source=script&user_id="+url.QueryEscape("script:"+name))
	checkRow2970(t, row)
	if got, _ := row["request_chars"].(float64); got < bodyChars2970 {
		t.Errorf("request_chars = %v, want the call's full size, over %d", row["request_chars"], bodyChars2970)
	}
}
