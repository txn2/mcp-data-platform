//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Issue #3248: an agent adding an mcp or graphql connection guessed the keys
// of its config one refusal at a time. The PUT's description now names
// GET /api/v1/admin/connection-kinds/{kind}, a refused config names every
// missing key at once and that route, a key the kind does not read is a
// warning in the 200 answer, and a built-in page covers adding a connection.
// A refusal and a warning name keys, never values.
//
// Wire forms: config is an untyped object on the save route; it is sent as an
// object of string values, with the misspelled key's value a string, a number
// and an object, and with a secret inside the nested oauth object the portal
// sends. api_discover is sent connection and query, then connection and
// operation_id, all strings; search is sent intent and purpose, strings;
// fetch is sent reference and purpose, strings.

func path3248(kind, name string) string {
	return "/api/v1/admin/connection-instances/" + kind + "/" + name
}

func name3248() string { return fmt.Sprintf("acc-3248-%d", time.Now().UnixNano()) }

func TestIssue3248_DiscoverFindsThePutAndNamesTheSchemaRoute(t *testing.T) {
	c := connect(t)
	out := c.call("api_discover", map[string]any{"connection": "platform-admin", "query": "add an MCP server connection"})
	text := asJSON(out)
	if !strings.Contains(text, "/admin/connection-instances/{kind}/{name}") {
		t.Fatalf("api_discover did not return the connection PUT: %s", text)
	}
	// The operation discover found, read as its next step says: its
	// description names the schema route.
	detail := asJSON(c.call("api_discover", map[string]any{"connection": "platform-admin", "operation_id": "PUT /admin/connection-instances/{kind}/{name}"}))
	if !strings.Contains(detail, "connection-kinds/{kind}") {
		t.Errorf("the PUT's description does not name the schema route: %s", detail)
	}
}

func TestIssue3248_AnOAuthMCPConfigWithNothingElseNamesEveryMissingKey(t *testing.T) {
	c := connect(t)
	name := name3248()
	t.Cleanup(func() { c.rest(http.MethodDelete, path3248("mcp", name), http.NoBody) })
	status, body := c.rest(http.MethodPut, path3248("mcp", name), jsonBody(t, map[string]any{
		"config": map[string]any{"auth_mode": "oauth"},
	}))
	if status != http.StatusBadRequest {
		t.Fatalf("an oauth config with nothing else answered %d: %v", status, body)
	}
	detail, _ := body["detail"].(string)
	for _, want := range []string{"endpoint", "oauth_token_url", "oauth_client_id", "oauth_client_secret", "GET /api/v1/admin/connection-kinds/mcp"} {
		if !strings.Contains(detail, want) {
			t.Errorf("the refusal does not name %s: %s", want, detail)
		}
	}
	if got, _ := c.rest(http.MethodGet, path3248("mcp", name), http.NoBody); got == http.StatusOK {
		t.Error("a refused config was saved")
	}
}

func TestIssue3248_AMisspelledKeyIsSavedWithAWarningNamingIt(t *testing.T) {
	c := connect(t)
	for form, value := range map[string]any{"string": "https://tools.example.com/mcp", "number": 42, "object": map[string]any{"url": "x"}} {
		name := name3248()
		t.Cleanup(func() { c.rest(http.MethodDelete, path3248("mcp", name), http.NoBody) })
		status, body := c.rest(http.MethodPut, path3248("mcp", name), jsonBody(t, map[string]any{
			"config": map[string]any{"endpoint": "https://tools.example.com/mcp", "end_point": value},
		}))
		if status != http.StatusOK {
			t.Fatalf("%s: a valid config beside end_point answered %d: %v", form, status, body)
		}
		warnings := asJSON(body["warnings"])
		if !strings.Contains(warnings, `\"end_point\" is not a key the mcp kind reads`) || !strings.Contains(warnings, `Did you mean \"endpoint\"?`) {
			t.Errorf("%s: the warnings do not name end_point and endpoint: %s", form, warnings)
		}
	}
}

// TestIssue3248_ASecretUnderTheWrongKeyIsNeverRepeated: a token sent under a
// key the kind does not read, and one sent under a key whose value is refused,
// reach neither the answer, the audit rows nor the logs, in any encoding.
func TestIssue3248_ASecretUnderTheWrongKeyIsNeverRepeated(t *testing.T) {
	c := connect(t)
	secret := fmt.Sprintf("sk-live-3248/%d+Zq=&", time.Now().UnixNano())
	sinks := map[string]string{}
	name := name3248()
	t.Cleanup(func() { c.rest(http.MethodDelete, path3248("mcp", name), http.NoBody) })
	_, saved := c.rest(http.MethodPut, path3248("mcp", name), jsonBody(t, map[string]any{
		"config": map[string]any{"endpoint": "https://tools.example.com/mcp", "bearer_token": secret},
	}))
	sinks["warning answer"] = asJSON(saved["warnings"])
	status, refused := c.rest(http.MethodPut, path3248("mcp", name3248()), jsonBody(t, map[string]any{
		"config": map[string]any{"auth_mode": secret, "trust_level": secret},
	}))
	if status != http.StatusBadRequest {
		t.Fatalf("a config with a token as its auth_mode answered %d", status)
	}
	raw, _ := json.Marshal(refused)
	sinks["refusal"] = string(raw)
	sinks["audit rows"] = asJSON(c.list("/api/v1/admin/audit/events?per_page=200"))
	sinks["logs and spans"] = devSinkText(t)
	for sink, text := range sinks {
		for _, form := range secretForms(secret) {
			if strings.Contains(text, form) {
				t.Errorf("the token reached the %s", sink)
			}
		}
	}
}

// The portal sends an mcp connection's OAuth settings as a nested oauth
// object, which the kind moves up to its oauth_ keys before checking them. A
// secret pasted into oauth.grant is refused, named by its key, and never
// repeated, raw or escaped, in the refusal or any sink (#3248).
func TestIssue3248_ASecretInsideTheOAuthObjectIsNeverRepeated(t *testing.T) {
	c := connect(t)
	secret := fmt.Sprintf("cs-3248-oauth/%d+Zq=&", time.Now().UnixNano())
	status, refused := c.rest(http.MethodPut, path3248("mcp", name3248()), jsonBody(t, map[string]any{
		"config": map[string]any{
			"endpoint":  "https://tools.example.com/mcp",
			"auth_mode": "oauth",
			"oauth":     map[string]any{"grant": secret, "endpoint_auth_style": secret},
		},
	}))
	if status != http.StatusBadRequest {
		t.Fatalf("a config with a secret as its oauth grant answered %d", status)
	}
	raw, _ := json.Marshal(refused)
	if !strings.Contains(string(raw), "oauth_grant") {
		t.Errorf("the refusal does not name the key it refused: %s", raw)
	}
	sinks := map[string]string{
		"refusal":        string(raw),
		"audit rows":     asJSON(c.list("/api/v1/admin/audit/events?per_page=200")),
		"logs and spans": devSinkText(t),
	}
	for sink, text := range sinks {
		for _, form := range secretForms(secret) {
			if strings.Contains(text, form) {
				t.Errorf("the secret reached the %s", sink)
			}
		}
	}
}

func TestIssue3248_SearchFindsThePageAndItsStepsWork(t *testing.T) {
	c := connect(t)
	found := asJSON(c.call("search", map[string]any{"intent": "add a connection", "purpose": "Acceptance #3248: finding the page on adding a connection."}))
	if !strings.Contains(found, "platform-adding-a-connection") && !strings.Contains(found, "Adding a connection") {
		t.Fatalf("search for add a connection did not find the page: %s", found)
	}
	page := asJSON(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-adding-a-connection", "purpose": "Acceptance #3248: reading the steps for adding a connection."}))
	for _, step := range []string{"GET /api/v1/admin/connection-kinds/mcp", "PUT /api/v1/admin/connection-instances/mcp/vendor-tools", "{{secret:", "oauth-start", "/test", "connections.allow"} {
		if !strings.Contains(page, step) {
			t.Errorf("the page does not cover %s", step)
		}
	}
	// The page's steps as written: read the kind, save, test.
	if status, kind := c.rest(http.MethodGet, "/api/v1/admin/connection-kinds/mcp", http.NoBody); status != http.StatusOK || kind["config_schema"] == nil {
		t.Fatalf("the schema route answered %d: %v", status, kind)
	}
	name := name3248()
	t.Cleanup(func() { c.rest(http.MethodDelete, path3248("mcp", name), http.NoBody) })
	if status, body := c.rest(http.MethodPut, path3248("mcp", name), jsonBody(t, map[string]any{
		"description": "Acceptance #3248: the page's steps.",
		"config": map[string]any{
			"endpoint": "http://localhost:9281/", "auth_mode": "api_key", "credential": issue3248FixtureKey(),
			"connection_name": name, "connect_timeout": "5s", "call_timeout": "10s",
		},
	})); status != http.StatusOK {
		t.Fatalf("saving as the page says answered %d: %v", status, body)
	}
	// The gateway connects a saved connection in the background, on every
	// replica, so the test route answers once it has.
	deadline := time.Now().Add(60 * time.Second)
	for {
		status, body := c.rest(http.MethodPost, path3248("mcp", name)+"/test", http.NoBody)
		if status == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the test route still answered %d after 60s: %v", status, body)
		}
		time.Sleep(time.Second)
	}
}

// issue3248FixtureKey is the mcp-test fixture's key, as dev/start.sh sends it.
func issue3248FixtureKey() string {
	if k := os.Getenv("MCPTEST_DEV_KEY"); k != "" {
		return k
	}
	return "mcptest-dev-key-2024"
}
