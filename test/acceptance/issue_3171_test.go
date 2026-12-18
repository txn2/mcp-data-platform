//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3171: manage_script handler_call sends one request to an
// endpoint as the person who makes the call, through the path any request
// takes. It runs in the environment named, its writes land in that
// environment's tables alone, the endpoint's own refusals come back as it
// answers them, an endpoint whose callers are the application's own users is
// refused saying so, and the call is in the audit log as the caller's without
// what they sent.
//
// Wire forms: manage_script handler_call takes command, endpoint,
// environment, method and path as JSON strings; query as an object whose
// values are sent as a string, a number, a boolean and an array; and body,
// which its schema leaves untyped, as an object, an array, a string of JSON, a
// string that is not JSON, a number and left out. An object and the same
// object as a string of JSON are asserted to reach the handler alike.

// call3171 is handler_call as c, and its answer.
func call3171(c *client, endpoint string, args map[string]any) map[string]any {
	c.t.Helper()
	params := map[string]any{"command": "handler_call", "endpoint": endpoint}
	for k, v := range args {
		params[k] = v
	}
	return c.call("manage_script", params)
}

// refused3171 is handler_call as c, and its refusal.
func refused3171(t *testing.T, c *client, endpoint string, args map[string]any) string {
	t.Helper()
	params := map[string]any{"command": "handler_call", "endpoint": endpoint}
	for k, v := range args {
		params[k] = v
	}
	return refused2539(t, c, "manage_script", params)
}

// recount3171 makes an application's endpoint answer POST /recount to the
// callers named.
func recount3171(t *testing.T, admin *client, endpoint, mode string, callers ...string) {
	t.Helper()
	args := map[string]any{"endpoint": endpoint, "methods": []string{"POST"}, "path": "/recount", "auth_mode": mode}
	if len(callers) > 0 {
		args["callers"] = callers
	}
	bindEndpoint(t, admin, endpoint, "", args)
}

// Criteria 1 and 2: an administrator's POST /recount in dev writes dev's
// tables and not prod's, and one in prod, prod's; a caller the endpoint does
// not admit gets its 403 and writes nothing; one it admits who does not release
// the application, and a call naming no environment, are refused and write
// nothing.
func TestIssue3171_ACallWritesInItsOwnEnvironment(t *testing.T) {
	s := newSchemaApp2709(t)
	s.admin.application(map[string]any{"command": "add_environment", "application": s.name, "environment": "dev"})
	api := s.endpoint(t, "recount", "INSERT INTO invoices VALUES (9, 'recount')", "SELECT count(*) AS n FROM invoices")
	recount3171(t, s.admin, api, "authenticated", "persona:admin")
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "the endpoint"})
	s.admin.application(map[string]any{"command": "promote", "application": s.name, "environment": "dev"})
	dev, prod := s.schema+"_dev", s.schema
	devBefore, prodBefore := rows2709(t, dev), rows2709(t, prod)
	post := map[string]any{"method": "POST", "path": "/recount", "environment": "dev"}

	peer := connectAs(t, devPeerAPIKey)
	if out := call3171(peer, api, post); out["status"] != float64(http.StatusForbidden) || !strings.Contains(asJSON(out["body"]), "does not admit this caller") {
		t.Errorf("a caller the endpoint does not admit was answered %v", out)
	}
	recount3171(t, s.admin, api, "authenticated", "*")
	if text := refused3171(t, peer, api, post); !strings.Contains(text, "owner and administrators release") {
		t.Errorf("a person who does not release the application: %s", text)
	}
	if text := refused3171(t, s.admin, api, map[string]any{"method": "POST", "path": "/recount"}); !strings.Contains(text, "dev, prod") {
		t.Errorf("a call naming no environment does not say which there are: %s", text)
	}
	if rows2709(t, dev) != devBefore || rows2709(t, prod) != prodBefore {
		t.Fatalf("a refused call wrote: dev %s to %s, prod %s to %s", devBefore, rows2709(t, dev), prodBefore, rows2709(t, prod))
	}

	out := call3171(s.admin, api, post)
	if out["status"] != float64(http.StatusOK) || !strings.Contains(asJSON(out["body"]), `\"env\":\"dev\"`) || asMap(out["headers"])["Content-Type"] == nil {
		t.Fatalf("POST /recount in dev answered %v", out)
	}
	devAfter := rows2709(t, dev)
	if devAfter == devBefore || rows2709(t, prod) != prodBefore {
		t.Errorf("POST /recount in dev: dev holds %s (was %s), prod %s (was %s)", devAfter, devBefore, rows2709(t, prod), prodBefore)
	}
	if out = call3171(s.admin, api, map[string]any{"method": "POST", "path": "/recount", "environment": "prod"}); out["status"] != float64(http.StatusOK) {
		t.Errorf("POST /recount in prod answered %v", out)
	}
	if rows2709(t, prod) == prodBefore || rows2709(t, dev) != devAfter {
		t.Errorf("POST /recount in prod: prod holds %s (was %s), dev %s (was %s)", rows2709(t, prod), prodBefore, rows2709(t, dev), devAfter)
	}
	if out = call3171(s.admin, api, map[string]any{"method": "POST", "path": "/recount", "environment": "nowhere"}); out["status"] != float64(http.StatusNotFound) {
		t.Errorf("an environment the application lacks answered %v", out)
	}

	// Criterion 3: the application's own users are its callers.
	recount3171(t, s.admin, api, "application")
	if text := refused3171(t, s.admin, api, post); !strings.Contains(text, "auth_mode application") || !strings.Contains(text, "the application's own users") {
		t.Errorf("an application endpoint's refusal does not say why: %s", text)
	}
	if rows2709(t, dev) != devAfter {
		t.Errorf("a refused call wrote to dev")
	}
}

// echo3171 answers what reached it.
const echo3171 = `def handle(req):
    """Answers the request as it reached the handler."""
    caller = req["caller"]
    return {"json": {
        "method": req["method"], "query": req["query"], "json": req["json"], "text": str(req["body"]),
        "headers": req["headers"], "cookies": req["cookies"], "ip": req["client_ip"],
        "caller": caller["email"] if caller else None,
    }}
`

func echoed3171(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	body, _ := out["body"].(string)
	got := map[string]any{}
	if err := json.Unmarshal([]byte(body), &got); err != nil || out["status"] != float64(http.StatusOK) {
		t.Fatalf("the endpoint answered %v", out)
	}
	return got
}

// Every form of body and query reaches the handler, with the caller the
// platform found, and no header, cookie or address of the call's choosing; the
// audit log names the caller on both rows and holds nothing they sent.
func TestIssue3171_TheRequestIsTheCallersAndTheAuditHoldsNoneOfIt(t *testing.T) {
	admin, start := connect(t), time.Now().Add(-time.Minute)
	name := endpointName("acc-3171")
	saveEndpointScript(t, admin, name, echo3171,
		`{"method": "GET", "query": {}, "json": None, "body": "", "headers": {}, "cookies": {}, "client_ip": "", "caller": None}`)
	bindEndpoint(t, admin, name, "", map[string]any{
		"endpoint": name, "methods": []string{"GET", "POST"}, "path": "/{id}", "auth_mode": "authenticated", "callers": []string{"*"},
	})
	owner := connectAs(t, devOwnerAPIKey)
	marker := "marker3171x" + unique1579()

	object := map[string]any{"full": true, "who": marker}
	for what, body := range map[string]any{"an object": object, "a string of JSON": asJSON(object)} {
		got := echoed3171(t, call3171(owner, name, map[string]any{"method": "POST", "path": "/" + marker, "body": body}))
		if asJSON(got["json"]) != asJSON(object) || asJSON(got["headers"]) != `{"content-type":"application/json"}` {
			t.Errorf("%s reached the handler as %v", what, got)
		}
		if got["caller"] != "asset.owner@example.com" || got["ip"] != "" || asJSON(got["cookies"]) != "{}" {
			t.Errorf("%s: the handler read a caller, address or cookie that is not the caller's: %v", what, got)
		}
	}
	for what, tc := range map[string]struct {
		body any
		text string
	}{"an array": {[]any{"a", 1}, `["a",1]`}, "text": {"a=1 " + marker, "a=1 " + marker}, "a number": {7, "7"}, "nothing": {nil, ""}} {
		args := map[string]any{"method": "POST", "path": "/1"}
		if tc.body != nil {
			args["body"] = tc.body
		}
		if got := echoed3171(t, call3171(owner, name, args)); got["text"] != tc.text {
			t.Errorf("%s reached the handler as %v, want %q", what, got["text"], tc.text)
		}
	}
	got := echoed3171(t, call3171(owner, name, map[string]any{
		"path": "/1", "query": map[string]any{"text": marker, "number": 5, "flag": true, "list": []any{"a", "b c"}},
	}))
	if query := asJSON(got["query"]); got["method"] != "GET" || !strings.Contains(query, marker) || !strings.Contains(query, `"5"`) ||
		!strings.Contains(query, `"true"`) || !strings.Contains(query, `"list":"a"`) {
		t.Errorf("the query reached the handler as %s %v", query, got["method"])
	}

	db := devDB(t)
	waitFor(t, "both audit rows of the call, as the caller's", func() (bool, string) {
		var tool, endpoint int
		err := db.QueryRowContext(t.Context(), `SELECT
			count(*) FILTER (WHERE tool_name = 'manage_script' AND parameters->>'command' = 'handler_call' AND user_email = $2),
			count(*) FILTER (WHERE tool_name = 'endpoint:' || $1 AND parameters->>'caller' = $2)
			FROM audit_logs WHERE timestamp >= $3 AND parameters->>'endpoint' = $1`, name, "asset.owner@example.com", start).Scan(&tool, &endpoint)
		if err != nil {
			return false, err.Error()
		}
		return tool == 7 && endpoint == 7, asJSON([]int{tool, endpoint})
	})
	for _, table := range []string{"audit_logs", "call_records", "script_endpoint_failures"} {
		var kept int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM `+table+` r WHERE r::text LIKE '%' || $1 || '%'`, marker).Scan(&kept); err != nil || kept != 0 {
			t.Errorf("%s holds what the caller sent in %d rows (%v)", table, kept, err)
		}
	}
}

// What the endpoint refuses anyone, it refuses a tool call: a bot check with
// no answer, a method, a path, its own rate limit. What is not a request to
// an endpoint is refused before it is sent.
func TestIssue3171_TheEndpointsChecksHold(t *testing.T) {
	admin := connect(t)
	checked := checkedEndpoint(t, admin, "acc-3171-checked", putBotCheck(t, admin, issue2173Quick))
	if out := call3171(admin, checked, map[string]any{"method": "POST"}); out["status"] != float64(http.StatusForbidden) || !strings.Contains(asJSON(out["body"]), "bot check") {
		t.Errorf("a bot_check endpoint sent no answer answered %v", out)
	}

	name := endpointName("acc-3171-limited")
	saveEndpointScript(t, admin, name, issue2171EchoHandler, `{"params": {}, "caller": None}`)
	bindEndpoint(t, admin, name, "", map[string]any{
		"endpoint": name, "methods": []string{"GET"}, "path": "/{id}", "auth_mode": "authenticated", "callers": []string{"*"}, "caller_rate_limit": 2,
	})
	for what, want := range map[string]struct {
		args   map[string]any
		status float64
	}{
		"a method it does not answer": {map[string]any{"method": "DELETE", "path": "/1"}, http.StatusMethodNotAllowed},
		"a path it does not answer":   {map[string]any{"path": "/1/2/3"}, http.StatusNotFound},
	} {
		if out := call3171(admin, name, want.args); out["status"] != want.status {
			t.Errorf("%s answered %v, want %v", what, out["status"], want.status)
		}
	}
	// Two a minute on each replica: past it on every one, a call is 429.
	waitFor(t, "the caller's own limit", func() (bool, string) {
		out := call3171(admin, name, map[string]any{"path": "/1"})
		return out["status"] == float64(http.StatusTooManyRequests), asJSON(out["status"])
	})

	for what, args := range map[string]map[string]any{
		"a query in the path": {"path": "/1?id=2"},
		"a host in the path":  {"path": "https://example.com/1"},
	} {
		if text := refused3171(t, admin, name, args); !strings.Contains(text, "path is what follows") {
			t.Errorf("%s: %s", what, text)
		}
	}
	// No header is an argument: nothing a call sends claims an identity.
	for _, tool := range admin.tools() {
		if tool.Name != "manage_script" {
			continue
		}
		schema := asMap(asMap(tool.InputSchema)["properties"])
		if schema["endpoint"] == nil {
			t.Errorf("manage_script's schema does not list endpoint: %v", schema)
		}
		for _, claim := range []string{"headers", "cookies", "host"} {
			if schema[claim] != nil {
				t.Errorf("manage_script takes %s", claim)
			}
		}
	}
}
