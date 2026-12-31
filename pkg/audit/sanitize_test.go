package audit

import (
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// Every secret in a call's arguments is replaced, however deep, and in a body
// sent as JSON text; what names or describes a secret is kept (#2356).
func TestSanitizeParametersRedactsAtAnyDepth(t *testing.T) {
	got := SanitizeParameters(map[string]any{
		"connection": "platform-admin",
		"method":     "POST",
		"path":       "/api/v1/admin/webhooks/sources",
		"headers":    map[string]any{"Authorization": "Bearer abc", "X-API-Key": "k1", "Ocp-Apim-Subscription-Key": "k2", "Accept": "application/json"},
		"body": map[string]any{
			"name": "orders",
			"auth": map[string]any{"preset": "mattermost", "secret": "s1", "previous_secret": "s0", "token_path": "token", "secret_name": "named"},
			"items": []any{
				map[string]any{"password": "p1", "username": "u"},
			},
		},
		"query_params": map[string]any{"api_key": "q1", "page": "2"},
		"key":          "objects/report.csv",
	})
	text, err := json.Marshal(got)
	require.NoError(t, err)
	for _, secret := range []string{"Bearer abc", "k1", "k2", "s1", "s0", "p1", "q1"} {
		assert.NotContains(t, string(text), secret)
	}
	for _, kept := range []string{"platform-admin", "application/json", "orders", "mattermost", `"token_path":"token"`, "named", `"username":"u"`, `"page":"2"`, "objects/report.csv"} {
		assert.Contains(t, string(text), kept)
	}
}

func TestSanitizeParametersReadsJSONText(t *testing.T) {
	got := SanitizeParameters(map[string]any{
		"body":  `{"config":{"password":"p1","host":"db"},"list":[{"client_secret":"c1"}]}`,
		"sql":   "SELECT 'password' FROM t",
		"plain": "{not json",
		"array": `[{"token":"t1"}]`,
	})
	body, _ := got["body"].(string)
	array, _ := got["array"].(string)
	assert.JSONEq(t, `{"config":{"host":"db","password":"[REDACTED]"},"list":[{"client_secret":"[REDACTED]"}]}`, body)
	assert.JSONEq(t, `[{"token":"[REDACTED]"}]`, array)
	assert.Equal(t, "SELECT 'password' FROM t", got["sql"], "a string that is not JSON is kept")
	assert.Equal(t, "{not json", got["plain"])
}

// A stored secret's value is sent under "value", which is only a secret on
// the route that sets one.
func TestSanitizeParametersStoredSecretValue(t *testing.T) {
	set := SanitizeParameters(map[string]any{
		"path": "/api/v1/admin/secrets/github-token", "method": "PUT",
		"body": `{"value":"ghp_secret","allow_connections":["github"]}`,
	})
	setBody, _ := set["body"].(string)
	assert.JSONEq(t, `{"allow_connections":["github"],"value":"[REDACTED]"}`, setBody)

	byOperation := SanitizeParameters(map[string]any{
		"operation_id": "PUT /admin/secrets/{name}", "path_params": map[string]any{"name": "gh"},
		"body": map[string]any{"value": "ghp_secret"},
	})
	assert.Equal(t, map[string]any{"value": "[REDACTED]"}, byOperation["body"], "a call naming the route by operation_id")

	other := SanitizeParameters(map[string]any{"path": "/api/v1/admin/personas/x", "body": map[string]any{"value": "kept"}})
	assert.Equal(t, map[string]any{"value": "kept"}, other["body"])
}

// A credential written in a query string, in a path or a form-encoded body,
// is redacted; prose and SQL holding "=" are kept as written.
func TestSanitizeParametersReadsQueryText(t *testing.T) {
	got := SanitizeParameters(map[string]any{
		"path": "/v1/items?page=2&api_key=q1",
		"body": "user=ann&password=p%40ss&remember=1",
		"sql":  "SELECT * FROM t WHERE token = 'abc'",
		"url":  "https://api.example.com/x?client_secret=c1",
		"note": "a=b",
	})
	assert.Equal(t, "/v1/items?page=2&api_key=[REDACTED]", got["path"])
	assert.Equal(t, "user=ann&password=[REDACTED]&remember=1", got["body"])
	assert.Equal(t, "SELECT * FROM t WHERE token = 'abc'", got["sql"])
	assert.Equal(t, "https://api.example.com/x?client_secret=[REDACTED]", got["url"])
	assert.Equal(t, "a=b", got["note"])
}

// A credential under a key that does not say so (a project field's value) is
// found by its shape and kept nowhere in the row (#2892).
func TestSanitizeParametersRedactsCredentialShapes(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----"
	got := SanitizeParameters(map[string]any{
		"command": "update",
		"fields":  map[string]any{"pf_1": pem, "pf_2": "NW-204"},
		"notes":   []any{"call with Bearer abcdefghijklmnopqrstuvwx"},
	})
	fields, _ := got["fields"].(map[string]any)
	assert.Equal(t, "[REDACTED]", fields["pf_1"])
	assert.Equal(t, "NW-204", fields["pf_2"], "ordinary text is kept")
	assert.Equal(t, []any{"call with [REDACTED]"}, got["notes"])
	assert.Equal(t, "update", got["command"])
}

// Every key the platform encrypts at rest, and every key whose value is a map
// of secrets, is redacted from an audit row's arguments (#2359), so a
// connection saved through a tool call never leaves one in audit_logs.
func TestSanitizeParametersCoversEveryEncryptedKey(t *testing.T) {
	for _, k := range fieldcrypt.SensitiveConfigKeyList() {
		got := SanitizeParameters(map[string]any{"body": map[string]any{"config": map[string]any{k: "v4lue"}}})
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "v4lue", "key %s", k)
	}
	for _, k := range fieldcrypt.SensitiveNestedMapKeyList() {
		got := SanitizeParameters(map[string]any{"body": map[string]any{k: map[string]any{"X-Anything": "v4lue"}}})
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "v4lue", "nested key %s", k)
	}
}

func TestSanitizeParametersSecretMaps(t *testing.T) {
	got := SanitizeParameters(map[string]any{"config": map[string]any{
		"static_headers": map[string]any{"X-Quota": "q1"}, "session_login_headers": "not-a-map",
	}})
	cfg, _ := got["config"].(map[string]any)
	assert.Equal(t, map[string]any{"X-Quota": "[REDACTED]"}, cfg["static_headers"], "names kept, values replaced")
	assert.Equal(t, "[REDACTED]", cfg["session_login_headers"])
}

// A manage_schema call's up and down, and a statement in a list, are stored
// with a role's password replaced and every other statement as sent (#2475).
func TestSanitizeParametersRedactsAPasswordInSQL(t *testing.T) {
	const canary = "audit-canary-2475"
	plain := "CREATE TABLE orders (id bigint PRIMARY KEY)"
	got := SanitizeParameters(map[string]any{
		"command":    "add",
		"up":         plain + ";\nCREATE ROLE r LOGIN PASSWORD '" + canary + "'",
		"down":       "ALTER ROLE r PASSWORD '" + canary + "'",
		"statements": []any{"ALTER USER r WITH PASSWORD '" + canary + "'", plain},
		"name":       plain,
	})
	b, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(b), canary)
	assert.Equal(t, plain+";\nCREATE ROLE r LOGIN PASSWORD '[REDACTED]'", got["up"])
	assert.Equal(t, "ALTER ROLE r PASSWORD '[REDACTED]'", got["down"])
	assert.Equal(t, []any{"ALTER USER r WITH PASSWORD '[REDACTED]'", plain}, got["statements"])
	assert.Equal(t, plain, got["name"], "SQL with no credential is kept as sent")
}

// A site copy's address keeps no credentials or query in the audit row (#2559).
func TestSanitizeParametersCopiedSiteAddress(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"a password":      {"https://user:hunter2@old.example/a", "https://old.example/a"},
		"a query token":   {"https://old.example/?token=s3cr3t", "https://old.example/"},
		"a plain address": {"https://old.example/a/", "https://old.example/a/"},
		"not parseable":   {"http://[bad", redactedSentinel},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := SanitizeParameters(map[string]any{"command": "crawl", "url": tc.in})
			if got["url"] != tc.want {
				t.Fatalf("url = %v, want %q", got["url"], tc.want)
			}
		})
	}
	other := SanitizeParameters(map[string]any{"command": "fetch", "url": "https://a.example/?q=1"})
	if other["url"] != "https://a.example/?q=1" {
		t.Fatalf("another command's url was changed: %v", other["url"])
	}
}

// A migration's SQL passing a role's password to EXECUTE or dblink_exec, or
// building one at run time, is stored with no form of the password (#2750).
func TestSanitizeParametersRedactsPasswordsInDynamicSQL(t *testing.T) {
	const pw = "dyn-2750-value"
	for _, up := range []string{
		"DO $$ BEGIN EXECUTE 'ALTER USER app WITH PASSWORD ''" + pw + "'''; END $$",
		"DO $$ BEGIN EXECUTE format('ALTER ROLE %I PASSWORD %L', 'app', '" + pw + "'); END $$",
		"DO $$ BEGIN EXECUTE 'ALTER ROLE app PASSWORD ' || quote_literal('" + pw + "'); END $$",
		"DO $$ BEGIN PERFORM dblink_exec('c', 'ALTER ROLE app PASSWORD ''" + pw + "'''); END $$",
	} {
		got := SanitizeParameters(map[string]any{"command": "add", "up": up})
		assert.NotContains(t, got["up"], pw, up)
		assert.Contains(t, got["up"], "[REDACTED]", up)
	}
}

// TestSanitizeParameters_PlatformFeedbackText is #2820: a platform feedback
// post's free text never reaches the audit row, refused or not; the same keys
// on another call are left alone.
func TestSanitizeParameters_PlatformFeedbackText(t *testing.T) {
	got := SanitizeParameters(map[string]any{
		"action": "create", "topic": "platform", "trying_to": "list shared assets",
		"blocked_by": "it said hunter22", "suggestion": "x", "tool": "manage_asset",
		"observed": "o", "proposal": "p", "benefit": "b",
	})
	for _, k := range []string{"trying_to", "blocked_by", "suggestion", "observed", "proposal", "benefit"} {
		if got[k] != redactedSentinel {
			t.Errorf("%s = %v, want redacted", k, got[k])
		}
	}
	if got["tool"] != "manage_asset" || got["action"] != "create" {
		t.Errorf("a non-text field was redacted: %v", got)
	}
	if other := SanitizeParameters(map[string]any{"suggestion": "keep"}); other["suggestion"] != "keep" {
		t.Errorf("suggestion redacted outside a platform post: %v", other)
	}
	// action=report, and a create refused for carrying a report's field,
	// keep no free text either (#2891).
	for _, call := range []map[string]any{
		{"action": "report", "trying_to": "t", "suggestion": "s", "calls": []any{"mcp:call:a"}},
		{"action": "create", "target_type": "standalone", "body": "gap", "blocked_by": "it said hunter22", "suggestion": "s"},
		{"action": "create", "proposal": "p"},
	} {
		got := SanitizeParameters(call)
		for _, k := range []string{"trying_to", "blocked_by", "suggestion", "proposal"} {
			if _, sent := call[k]; sent && got[k] != redactedSentinel {
				t.Errorf("%v: %s = %v, want redacted", call, k, got[k])
			}
		}
		if got["action"] != call["action"] {
			t.Errorf("action redacted: %v", got)
		}
	}
	if other := SanitizeParameters(map[string]any{"action": "create", "kind": "suggestion", "body": "keep", "suggestion": "keep"}); other["suggestion"] != "keep" {
		t.Errorf("a thread's fields are not a report's: %v", other)
	}
}

func TestSanitizeParametersDropsTheTextACaptureStepTypes(t *testing.T) {
	got := SanitizeParameters(map[string]any{
		"command": "capture",
		"steps": []any{
			map[string]any{"fill": "#q", "value": "jane-private-search"},
			map[string]any{"action": "fill", "selector": "#name", "value": "Jane Doe"},
			map[string]any{"click": "#go"},
		},
	})
	steps, _ := got["steps"].([]any)
	if len(steps) != 3 {
		t.Fatalf("steps = %v", got["steps"])
	}
	for i, want := range []map[string]any{
		{"fill": "#q", "value": redactedSentinel},
		{"action": "fill", "selector": "#name", "value": redactedSentinel},
		{"click": "#go"},
	} {
		if !reflect.DeepEqual(steps[i], want) {
			t.Errorf("step %d = %v, want %v", i, steps[i], want)
		}
	}
	if n := SanitizeParameters(map[string]any{"steps": float64(12)}); n["steps"] != float64(12) {
		t.Errorf("a count of steps changed: %v", n["steps"])
	}
}

// #3171: a tool call to an endpoint keeps what the endpoint's own row keeps of
// a request: never the path, query or body a person sent. Every other command
// keeps its path.
func TestSanitizeParameters_AnEndpointCallKeepsNoRequest(t *testing.T) {
	got := SanitizeParameters(map[string]any{
		"command": "handler_call", "endpoint": "shop-api", "environment": "dev", "method": "POST",
		"path": "/members/4111", "query": map[string]any{"phone": "555"}, "body": "ssn=1",
	})
	want := map[string]any{
		"command": "handler_call", "endpoint": "shop-api", "environment": "dev", "method": "POST",
		"path": "[REDACTED]", "query": "[REDACTED]", "body": "[REDACTED]",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	got = SanitizeParameters(map[string]any{"command": "handler_set", "path": "/{id}"})
	if got["path"] != "/{id}" {
		t.Errorf("a binding's path template is kept, got %v", got["path"])
	}
	if got = SanitizeParameters(map[string]any{"command": "handler_call", "endpoint": "x"}); len(got) != 2 {
		t.Errorf("nothing is added for what was not sent: %v", got)
	}
}

// TestSanitizeParameters_AQueryInPathIsReadAsQueryParams is #3728: a secret in
// the query of path is hidden wherever one in query_params is, however it is
// written, and the rest of the query is kept as it is.
func TestSanitizeParameters_AQueryInPathIsReadAsQueryParams(t *testing.T) {
	for _, c := range []struct {
		name, path, want string
		params           map[string]any
	}{
		{"a sensitive name", "/v1/orders?api_key=k-998877&page=2", "/v1/orders?api_key=[REDACTED]&page=2", map[string]any{"api_key": "k-998877"}},
		{"an escaped name", "/v1/orders?api%5Fkey=k-998877", "/v1/orders?api%5Fkey=[REDACTED]", map[string]any{"api_key": "k-998877"}},
		{"a name beside a malformed escape", "/v1/orders?%zz&%api_key=k-998877", "/v1/orders?%zz&%api_key=[REDACTED]", map[string]any{"%api_key": "k-998877"}},
		{"another separator", "/v1/orders?page=2;token=k-998877", "/v1/orders?page=2;token=[REDACTED]", map[string]any{"token": "k-998877"}},
		{"a query that is refused for a space", "/v1/orders?q=a b&token=k-998877", "/v1/orders?q=a b&token=[REDACTED]", map[string]any{"token": "k-998877"}},
		{"a repeated name", "/v1/orders?token=k-998877&token=k-998877b", "/v1/orders?token=[REDACTED]&token=[REDACTED]", map[string]any{"token": []any{"k-998877"}}},
		{"JSON", `/v1/orders?f=%7B%22token%22%3A%22k-998877%22%7D&page=2`, "/v1/orders?f=%7B%22token%22%3A%22[REDACTED]%22%7D&page=2", map[string]any{"f": `{"token":"k-998877"}`}},
		{"an address inside a value", "/v1/orders?next=%2Fx%3Ftoken%3Dk-998877", "/v1/orders?next=%2Fx%3Ftoken%3D[REDACTED]", map[string]any{"next": "/x?token=k-998877"}},
		{"the shape of a credential, escaped", "/v1/orders?note=gh%70_abcdefghijklmnopqrstuvwxyz0123456789", "/v1/orders?note=[REDACTED]", map[string]any{"note": "ghp_abcdefghijklmnopqrstuvwxyz0123456789"}},
		{"nothing to hide", "/v1/orders?fields=(id,l:(sku))&q=a%20b", "/v1/orders?fields=(id,l:(sku))&q=a%20b", nil},
		{"no query", "/v1/files/a=1", "/v1/files/a=1", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := SanitizeParameters(map[string]any{"path": c.path, "query_params": c.params})
			assert.Equal(t, c.want, got["path"])
			text, err := json.Marshal(got)
			require.NoError(t, err)
			assert.NotContains(t, string(text), "998877")
			assert.NotContains(t, string(text), "abcdefghijklmnopqrstuvwxyz0123456789")
		})
	}
}

// TestSanitizeParameters_ASecretsRouteInAnotherSpelling: the platform decodes a
// path before it routes it, so a stored secret's value is left out of the audit
// record however the route that sets it is spelled.
func TestSanitizeParameters_ASecretsRouteInAnotherSpelling(t *testing.T) {
	for _, path := range []string{"/api/v1/%61dmin/secrets/gh", "/api/v1/admin/%73ecrets/gh", "/api/v1/admin%2Fsecrets/gh"} {
		got := SanitizeParameters(map[string]any{"method": "PUT", "path": path, "body": map[string]any{"value": "hunter2-hunter2"}})
		if body, _ := got["body"].(map[string]any); body["value"] != redactedSentinel {
			t.Errorf("%s: the record keeps %v", path, body)
		}
	}
}

// TestSanitizeParameters_ALongRowOfEquals: text that is a query in a query for
// as long as it goes on takes four times the work when it is four times as long.
func TestSanitizeParameters_ALongRowOfEquals(t *testing.T) {
	work := func(n int) float64 {
		params := map[string]any{"note": strings.Repeat("abcdefgh=", n)}
		return testing.AllocsPerRun(1, func() { SanitizeParameters(params) })
	}
	if short, long := work(100), work(400); long > 6*short {
		t.Errorf("%.0f allocations for 400 and %.0f for 100", long, short)
	}
}

// TestSanitizeParameters_AnAddressInAnAddress: a credential is found in the
// query of an address that is a value of another's, two deep.
func TestSanitizeParameters_AnAddressInAnAddress(t *testing.T) {
	inner := "https://files.example.com/?token=abc123"
	middle := "https://sso.example.com/?next=" + url.QueryEscape(inner)
	got := SanitizeParameters(map[string]any{"path": "/go?to=" + url.QueryEscape(middle)})
	if text, _ := got["path"].(string); strings.Contains(text, "abc123") || !strings.Contains(text, "sso.example.com") {
		t.Errorf("the path is kept as %q", text)
	}
}

// TestSanitizeParameters_AStoredSecretInAnySpelling: the value of a stored
// secret is redacted however the path of its route is written, a call that is
// refused for its path or query included.
func TestSanitizeParameters_AStoredSecretInAnySpelling(t *testing.T) {
	for _, path := range []string{
		"/api/v1/admin/secrets/x", "/api/v1/admin/%73ecrets/x?note=100%", "/api/v1/admin%2Fsecrets/x%", "/api/v1/admin%2fsecrets/x?a=%zz",
		"https://platform.example.com/api/v1/admin/secrets%2Fx", "/api/v1/admin/;v=1/../secrets/x",
	} {
		got := SanitizeParameters(map[string]any{"path": path, "body": map[string]any{"value": "k-998877", "description": "the key"}})
		body, _ := got["body"].(map[string]any)
		if body["value"] != redactedSentinel || body["description"] != "the key" {
			t.Errorf("%s keeps %v", path, body)
		}
	}
}
