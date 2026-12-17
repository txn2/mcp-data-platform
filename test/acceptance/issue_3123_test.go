//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3123: a value api_invoke_endpoint substitutes from
// path_params has its @ sent as %40, so an operation keyed by an email
// address works by operation_id. A raw @ written into path stays refused with
// the same message, and a value holding / ? or # stays one segment.
//
// The threat model: the @ refusal guards a path a model writes against
// turning the joined URL's host into userinfo. A substituted value is escaped
// whole, so it can add no segment, query or host; the raw-@ and // refusals
// stay, and a refused call sends nothing.
//
// The upstream is a server the test starts on this machine with an OpenAPI
// catalog; it records each request's escaped path as it arrived. The
// platform's own People routes, keyed by email, are called through the
// built-in platform-admin connection. In the portal the API page's call
// example shows the operation's path template; there is nothing else to see.
//
// Wire forms: path_params is an object of strings, the one form its schema
// admits; operation_id, method and path are strings.

const purpose3123 = "Acceptance #3123: call an operation keyed by an email address."

const spec3123 = `
openapi: 3.0.3
info: {title: Members, version: "1"}
paths:
  /v1/members/{email}:
    get:
      operationId: getMember
      parameters: [{name: email, in: path, required: true, schema: {type: string}}]
      responses: {"200": {description: ok}}
`

type members3123 struct {
	mu   sync.Mutex
	seen []string
}

func (u *members3123) serve(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	u.seen = append(u.seen, r.URL.EscapedPath())
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"path": r.URL.Path})
}

func (u *members3123) paths() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.seen...)
}

func connect3123(t *testing.T, c *client) (*members3123, string) {
	t.Helper()
	up := &members3123{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	conn := "acc-3123-" + unique1579()
	catalog := "/api/v1/admin/api-catalogs"
	if status := c.restJSON(http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3123", "description": "A members API."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody) })
	if status := c.restJSON(http.MethodPut, catalog+"/"+conn+"/specs/members", map[string]any{"source_kind": "inline", "content": spec3123}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(conn, conn)
	cfg["base_url"] = srv.URL
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3123"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return up, conn
}

func member3123(t *testing.T, c *client, conn, email string) map[string]any {
	t.Helper()
	res, text, err := c.callRaw("api_invoke_endpoint", map[string]any{
		"connection": conn, "operation_id": "getMember", "path_params": map[string]any{"email": email}, "purpose": purpose3123,
	})
	if err != nil || res.IsError {
		t.Fatalf("getMember %q: %v %.400s", email, err, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestIssue3123_AnEmailInPathParamsIsSentAsPercent40: the ticket's call
// reaches the upstream with %40 and answers its result.
func TestIssue3123_AnEmailInPathParamsIsSentAsPercent40(t *testing.T) {
	c := connect(t)
	up, conn := connect3123(t, c)
	out := member3123(t, c, conn, "ana@example.com")
	if issue1915Int(out["status"]) != http.StatusOK || out["resolved_path"] != "/v1/members/ana%40example.com" {
		t.Errorf("status %v resolved_path %v", out["status"], out["resolved_path"])
	}
	body, _ := out["body"].(map[string]any)
	if body["path"] != "/v1/members/ana@example.com" {
		t.Errorf("the upstream read %v; want the address as one segment", body["path"])
	}
	if got := up.paths(); len(got) != 1 || got[0] != "/v1/members/ana%40example.com" {
		t.Errorf("the upstream received %v", got)
	}
}

// TestIssue3123_ARawAtIsStillRefused: method + path with a raw @, and with //,
// are refused with the messages they had, and send nothing.
func TestIssue3123_ARawAtIsStillRefused(t *testing.T) {
	c := connect(t)
	up, conn := connect3123(t, c)
	for path, want := range map[string]string{
		"/v1/members/ana@example.com":   "path contains a disallowed character (@, CR, LF, NUL)",
		"//evil.example.net/v1/members": "protocol-relative URLs are rejected",
		"/v1//members":                  "empty segments",
	} {
		res, text, err := c.callRaw("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": path, "purpose": purpose3123})
		if err != nil || !res.IsError || !strings.Contains(text, want) {
			t.Errorf("%s answered %v %.300s; want refused with %q", path, err, text, want)
		}
	}
	if got := up.paths(); len(got) != 0 {
		t.Errorf("refused calls reached the upstream: %v", got)
	}
}

// TestIssue3123_SlashQueryAndFragmentStayOneSegment: a value with / ? # and @
// is one escaped segment; it adds no path, query or host.
func TestIssue3123_SlashQueryAndFragmentStayOneSegment(t *testing.T) {
	c := connect(t)
	up, conn := connect3123(t, c)
	out := member3123(t, c, conn, "a/b?c#d@evil.example.net")
	if out["resolved_path"] != "/v1/members/a%2Fb%3Fc%23d%40evil.example.net" {
		t.Errorf("resolved_path = %v", out["resolved_path"])
	}
	if got := up.paths(); len(got) != 1 || got[0] != "/v1/members/a%2Fb%3Fc%23d%40evil.example.net" {
		t.Errorf("the upstream received %v", got)
	}
}

// TestIssue3123_PeopleRoutesWorkByOperationID: the platform's own People
// routes, keyed by email, answer through platform-admin by operation_id.
func TestIssue3123_PeopleRoutesWorkByOperationID(t *testing.T) {
	c := connect(t)
	email := "acc-3123-" + unique1579() + "@example.org"
	if status, out := c.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": email, "first_name": "Ana", "last_name": "Example", "personas": []string{"report-viewer"},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding a person: %d %v", status, out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	for _, op := range []string{"GET /admin/people/{email}", "GET /admin/people/{email}/access"} {
		res, text, err := c.callRaw("api_invoke_endpoint", map[string]any{
			"connection": "platform-admin", "operation_id": op, "path_params": map[string]any{"email": email}, "purpose": purpose3123,
		})
		if err != nil || res.IsError {
			t.Errorf("%s: %v %.400s", op, err, text)
			continue
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(text), &out)
		if issue1915Int(out["status"]) != http.StatusOK || !strings.Contains(asJSON(out["body"]), email) {
			t.Errorf("%s answered %v %.400s", op, out["status"], asJSON(out["body"]))
		}
	}
}
