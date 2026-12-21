//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// #3199: an administrator creates a secret before its value is known, and a
// connection naming it saves. Every use is refused, before anything is sent,
// naming the connection and the secret, until an administrator enters the
// value; the connection then works with no other change, on every replica.
//
// The upstreams are servers of this test, so what they were sent is counted
// and read: an API that keeps the Authorization header of each request, an
// OAuth token endpoint, and a Trino coordinator that counts connections. The s3
// connection is the dev stack's SeaweedFS and the application database its
// target PostgreSQL.
//
// Wire forms: the admin routes take one JSON object each, waiting a boolean
// and value a string. Through platform-admin, api_invoke_endpoint's body
// admits an object and a string of JSON, and the secret and its connection
// are created once in each form. A call through a waiting connection is sent
// with its body as an object and as a string of JSON. api_export, s3_list and
// trino_query take one JSON object, and a script's platform.call and
// platform.query are run from run_draft.

// refused3199 is the sentence a caller reads.
func refused3199(connection, secret string) string {
	return connection + " was not called: its secret " + secret + " has no value yet. An administrator enters it under Admin, Secrets."
}

// upstream3199 is an API that keeps what it is sent.
type upstream3199 struct {
	server *httptest.Server
	mu     sync.Mutex
	auth   []string
	bodies []string
}

func newUpstream3199(t *testing.T) *upstream3199 {
	t.Helper()
	u := &upstream3199{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		raw := make([]byte, 4096)
		n, _ := r.Body.Read(raw)
		u.mu.Lock()
		u.auth = append(u.auth, r.Header.Get("Authorization"))
		u.bodies = append(u.bodies, string(raw[:n]))
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rates":[{"service":"ground","price":7}]}`))
	})
	u.server = httptest.NewServer(mux)
	t.Cleanup(u.server.Close)
	return u
}

// got is the Authorization header and the body of each request received.
func (u *upstream3199) got() (auth, bodies []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.auth...), append([]string(nil), u.bodies...)
}

// none fails the test when the upstream was sent anything.
func (u *upstream3199) none(t *testing.T, after string) {
	t.Helper()
	if auth, bodies := u.got(); len(auth) != 0 {
		t.Fatalf("after %s the upstream had received %d requests: %q %q", after, len(auth), auth, bodies)
	}
}

// name3199 is a fresh name for a connection and its secret.
func name3199(what string) string {
	return "acc3199-" + what + "-" + strings.ToLower(unique1579())
}

// waitingSecret3199 creates a secret with no value, allowed on connection,
// and removes it after the test.
func waitingSecret3199(t *testing.T, c *client, connection, kind string) string {
	t.Helper()
	name := name3199("key")
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/admin/secrets/"+name, http.NoBody) })
	status, body := c.rest(http.MethodPut, "/api/v1/admin/secrets/"+name, jsonBody(t, map[string]any{
		"description": "Acceptance #3199: a credential entered later.", "kind": kind, "waiting": true, "allow_connections": []string{connection},
	}))
	if status != http.StatusCreated || body["waiting"] != true || body["created_by_agent"] != false {
		t.Fatalf("creating a waiting secret answered %d: %v", status, body)
	}
	if _, has := body["value"]; has {
		t.Fatalf("the answer has a value field: %v", body)
	}
	return name
}

// connection3199 saves a connection and removes it after the test, returning
// what the save answered.
func connection3199(t *testing.T, c *client, kind, name string, cfg map[string]any) map[string]any {
	t.Helper()
	path := "/api/v1/admin/connection-instances/" + kind + "/" + name
	t.Cleanup(func() { c.rest(http.MethodDelete, path, http.NoBody) })
	status, body := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": cfg, "description": "Acceptance #3199"}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving %s/%s answered %d: %v", kind, name, status, body)
	}
	return body
}

// enter3199 enters a waiting secret's value the way the portal does: the
// secret's own page sends the value with the connections it shows.
func enter3199(t *testing.T, c *client, secret, kind, value, connection string) map[string]any {
	t.Helper()
	status, body := c.rest(http.MethodPut, "/api/v1/admin/secrets/"+secret, jsonBody(t, map[string]any{
		"description": "Acceptance #3199: a credential entered later.", "kind": kind, "value": value, "allow_connections": []string{connection},
	}))
	if status != http.StatusOK || body["waiting"] != false {
		t.Fatalf("entering the value answered %d: %v", status, body)
	}
	return body
}

// waits3199 is what the connection's own read and its row in the portal's
// list say it waits for, which must agree.
func waits3199(t *testing.T, c *client, kind, name string) []any {
	t.Helper()
	status, one := c.rest(http.MethodGet, "/api/v1/admin/connection-instances/"+kind+"/"+name, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading %s/%s answered %d", kind, name, status)
	}
	read, isList := one["waiting_for"].([]any)
	if !isList {
		t.Fatalf("waiting_for is %v, want a list", one["waiting_for"])
	}
	status, raw := c.restText("/api/v1/admin/connection-instances/effective")
	var rows []map[string]any
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &rows) != nil {
		t.Fatalf("listing the connections answered %d", status)
	}
	for _, row := range rows {
		if row["kind"] == kind && row["name"] == name {
			if fmt.Sprint(row["waiting_for"]) != fmt.Sprint(read) {
				t.Fatalf("the list says %v and the connection's page %v", row["waiting_for"], read)
			}
			return read
		}
	}
	t.Fatalf("%s/%s is not in the list of connections", kind, name)
	return nil
}

// bearer3199 is an API connection whose bearer token is a stored secret.
func bearer3199(base, secret string) map[string]any {
	return map[string]any{"base_url": base, "auth_mode": "bearer", "credential": "{{secret:" + secret + "}}", "timeout": "10s"}
}

// refusedBy3199 calls a tool and fails unless it is refused with want.
func refusedBy3199(t *testing.T, c *client, want, tool string, args map[string]any) {
	t.Helper()
	args["purpose"] = "Acceptance #3199: a call through a connection whose secret has no value yet."
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if !res.IsError || !strings.Contains(text, want) {
		t.Fatalf("%s answered %q, want it refused with %q", tool, text, want)
	}
}

// TestIssue3199_AnAgentSetsUpAConnectionBeforeItsKeyIsKnown is the ticket's
// story, once for each JSON form an agent may send the body in: the secret
// and the connection save, every way of using the connection is refused with
// nothing sent, a person enters the value, and the next call carries it on
// whichever replica answers.
func TestIssue3199_AnAgentSetsUpAConnectionBeforeItsKeyIsKnown(t *testing.T) {
	a, b := connectReplicaPair(t)
	for _, form := range []string{"object", "string of JSON"} {
		t.Run(form, func(t *testing.T) {
			up := newUpstream3199(t)
			conn, secret := name3199("shipping"), name3199("key")
			t.Cleanup(func() {
				a.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+conn, http.NoBody)
				a.rest(http.MethodDelete, "/api/v1/admin/secrets/"+secret, http.NoBody)
			})
			save := func(path string, payload map[string]any) string {
				t.Helper()
				var body any = payload
				if form == "string of JSON" {
					body = mustJSON2066(t, payload)
				}
				out := a.call("api_invoke_endpoint", map[string]any{
					"connection": "platform-admin", "method": http.MethodPut, "path": path, "body": body,
					"headers": map[string]string{"Content-Type": "application/json"},
					"purpose": "Acceptance #3199: setting up a connection before its key is known.",
				})
				if status, _ := out["status"].(float64); status != http.StatusOK && status != http.StatusCreated {
					t.Fatalf("saving %s answered %v", path, out)
				}
				return mustJSON2066(t, out["body"])
			}
			created := save("/api/v1/admin/secrets/"+secret, map[string]any{"description": "Acceptance #3199", "waiting": true, "allow_connections": []string{conn}})
			if !strings.Contains(created, `"waiting":true`) || !strings.Contains(created, `"created_by_agent":true`) || strings.Contains(created, `"value":`) {
				t.Fatalf("creating the secret answered %s", created)
			}
			saved := save("/api/v1/admin/connection-instances/api/"+conn, map[string]any{"description": "Acceptance #3199", "config": bearer3199(up.server.URL, secret)})
			if !strings.Contains(saved, `"waiting_for":["`+secret+`"]`) {
				t.Fatalf("saving the connection answered %s", saved)
			}

			want := refused3199(conn, secret)
			for _, c := range []*client{a, b} {
				if got := waits3199(t, c, "api", conn); len(got) != 1 || got[0] != secret {
					t.Fatalf("the connection says it waits for %v", got)
				}
				refusedBy3199(t, c, want, "api_invoke_endpoint", map[string]any{"connection": conn, "method": "POST", "path": "/rates", "body": map[string]any{"weight": 2}})
				refusedBy3199(t, c, want, "api_invoke_endpoint", map[string]any{"connection": conn, "method": "POST", "path": "/rates", "body": `{"weight": 2}`})
				refusedBy3199(t, c, want, "api_export", map[string]any{"connection": conn, "method": "GET", "path": "/rates", "name": "acc-3199-rates.json"})
				status, tested := c.rest(http.MethodPost, "/api/v1/admin/connection-instances/api/"+conn+"/test", http.NoBody)
				if status != http.StatusServiceUnavailable || tested["ok"] != false || tested["error"] != "Not tested: "+secret+" has no value yet" {
					t.Fatalf("the connection test answered %d: %v", status, tested)
				}
			}
			draft := draft2428(a, "acceptance-3199-"+unique1579(), `def main():
    """Asks the waiting connection for rates."""
    platform.call("api_invoke_endpoint", {"connection": "`+conn+`", "method": "GET", "path": "/rates", "purpose": "Acceptance #3199"})
`, false)
			if draft["status"] == "succeeded" || !strings.Contains(stringOf(draft), "its secret "+secret+" has no value yet") {
				t.Fatalf("the script's run was not refused: %v", draft)
			}
			up.none(t, "every refused call")

			value := "acc3199/" + unique1579() + "+Zq!"
			enter3199(t, a, secret, "", value, conn)
			for i, c := range []*client{a, b} {
				out := c.call("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/rates", "purpose": "Acceptance #3199: the value was entered."})
				if !strings.Contains(stringOf(out["body"]), "ground") {
					t.Fatalf("the call after the value was entered answered %v", out)
				}
				if auth, _ := up.got(); len(auth) != i+1 || auth[i] != "Bearer "+value {
					t.Fatalf("the upstream received %q, not the value", auth)
				}
				if got := waits3199(t, c, "api", conn); len(got) != 0 {
					t.Fatalf("the connection still says it waits for %v", got)
				}
			}
			if status, tested := a.rest(http.MethodPost, "/api/v1/admin/connection-instances/api/"+conn+"/test", http.NoBody); status != http.StatusOK {
				t.Fatalf("the connection test answered %d: %v", status, tested)
			}
		})
	}
}

// TestIssue3199_TheValueReachesNoSink holds an entered value to the one place
// it belongs, sealed in its row. One is entered through the admin route the
// portal saves through and one through platform-admin in each form its body
// admits; each is sent to the upstream, and none is in any table, log, span
// or response, in any spelling (#2363's search, which first finds a control
// value it wrote in clear).
func TestIssue3199_TheValueReachesNoSink(t *testing.T) {
	c := connectFor(t, 10*time.Minute)
	k := newCanary2363(t)
	for _, form := range []string{"portal", "object", "string of JSON"} {
		up := newUpstream3199(t)
		conn := name3199("sink")
		secret := waitingSecret3199(t, c, conn, "")
		path := "/api/v1/admin/connection-instances/api/" + conn
		t.Cleanup(func() { c.rest(http.MethodDelete, path, http.NoBody) })
		if status, body := k.rest(c, http.MethodPut, path, map[string]any{"config": bearer3199(up.server.URL, secret), "description": "Acceptance #3199 " + k.control}); status != http.StatusOK && status != http.StatusCreated {
			t.Fatalf("saving the connection answered %d: %s", status, body)
		}
		ask := map[string]any{"connection": conn, "method": "GET", "path": "/rates", "purpose": "Acceptance #3199"}
		if ok, text := k.call(c, "api_invoke_endpoint", ask); ok || !strings.Contains(text, refused3199(conn, secret)) {
			t.Fatalf("the call while the secret waits answered %s", text)
		}

		value := k.plant("entered-" + form)
		write := map[string]any{"description": "Acceptance #3199", "value": value, "allow_connections": []string{conn}}
		// Refused, and the refusal repeats nothing of what it was sent.
		k.rest(c, http.MethodPut, "/api/v1/admin/secrets/"+secret, map[string]any{"value": value, "waiting": true, "allow_connections": []string{conn}})
		if form == "portal" {
			if status, body := k.rest(c, http.MethodPut, "/api/v1/admin/secrets/"+secret, write); status != http.StatusOK {
				t.Fatalf("entering the value answered %d: %s", status, body)
			}
		} else {
			var body any = write
			if form == "string of JSON" {
				body = mustJSON2066(t, write)
			}
			if ok, text := k.call(c, "api_invoke_endpoint", map[string]any{
				"connection": "platform-admin", "method": http.MethodPut, "path": "/api/v1/admin/secrets/" + secret, "body": body,
				"headers": map[string]string{"Content-Type": "application/json"}, "purpose": "Acceptance #3199: the value is entered.",
			}); !ok {
				t.Fatalf("entering the value through platform-admin answered %s", text)
			}
		}
		if ok, text := k.call(c, "api_invoke_endpoint", ask); !ok {
			t.Fatalf("the call after the value was entered answered %s", text)
		}
		if auth, _ := up.got(); len(auth) != 1 || auth[0] != "Bearer "+value {
			t.Fatalf("the upstream received %q, not the value", auth)
		}
		k.rest(c, http.MethodGet, "/api/v1/admin/secrets/"+secret, nil)
		k.rest(c, http.MethodGet, path, nil)
		k.rest(c, http.MethodPost, path+"/test", map[string]any{})
		k.call(c, "search", map[string]any{"query": "Acceptance 3199 rates " + secret, "purpose": "Acceptance #3199"})
	}
	k.rest(c, http.MethodGet, "/api/v1/admin/secrets", nil)
	k.rest(c, http.MethodGet, "/api/v1/admin/connection-instances/effective", nil)
	k.rest(c, http.MethodGet, "/api/v1/admin/config/export", nil)

	k.awaitWriters(c)
	k.searchDatabase()
	k.searchFiles()
	k.searchResponses()
	if !k.found["table"] || !k.found["response"] {
		t.Errorf("the control value was not found in a table and a response; the search would miss a leak there: %v", k.found)
	}
	if n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE success = false AND error_message LIKE '%acc3199-sink-%has no value yet%'`); n < 3 {
		t.Errorf("%d audit rows say why a call was refused, want one for each connection", n)
	}
}

// TestIssue3199_WhatIsStillRefusedAtSave: a connection naming a secret nobody
// created, one naming a waiting secret that leaves it out, and one naming an
// authenticator's code; and a secret said to wait that has a value, one sent
// an empty value, and one created by somebody who is not an administrator.
func TestIssue3199_WhatIsStillRefusedAtSave(t *testing.T) {
	c := connect(t)
	up := newUpstream3199(t)
	conn := name3199("refused")
	path := "/api/v1/admin/connection-instances/api/" + conn
	t.Cleanup(func() { c.rest(http.MethodDelete, path, http.NoBody) })
	elsewhere := waitingSecret3199(t, c, "some-other-connection", "")
	seed := waitingSecret3199(t, c, conn, "totp")
	missing := name3199("missing")
	code := bearer3199(up.server.URL, seed)
	code["credential"] = "{{totp:" + seed + "}}"
	for what, tc := range map[string]struct {
		cfg  map[string]any
		want string
	}{
		"a secret nobody created":              {bearer3199(up.server.URL, missing), missing},
		"a waiting secret that leaves it out":  {bearer3199(up.server.URL, elsewhere), "may not be used by connection"},
		"a waiting authenticator's code":       {code, "one-time code"},
		"a waiting authenticator, as a secret": {bearer3199(up.server.URL, seed), seed},
	} {
		status, body := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": tc.cfg, "description": "Acceptance #3199"}))
		if status != http.StatusBadRequest || !strings.Contains(stringOf(body), tc.want) {
			t.Errorf("%s answered %d: %v", what, status, body)
		}
	}
	if status, _ := c.rest(http.MethodGet, path, http.NoBody); status != http.StatusNotFound {
		t.Errorf("a refused connection was stored: %d", status)
	}

	held := issue2066Secret(t, c, conn, "a-value-already-entered")
	for what, tc := range map[string]struct {
		secret string
		body   map[string]any
	}{
		"waiting with a value":           {name3199("both"), map[string]any{"waiting": true, "value": "a-real-value", "allow_connections": []string{conn}}},
		"no value and not said to wait":  {name3199("neither"), map[string]any{"allow_connections": []string{conn}}},
		"an empty value":                 {name3199("empty"), map[string]any{"value": "", "allow_connections": []string{conn}}},
		"an empty value for one waiting": {elsewhere, map[string]any{"value": "", "allow_connections": []string{conn}}},
		"waiting, once it has a value":   {held, map[string]any{"waiting": true, "allow_connections": []string{conn}}},
	} {
		if status, body := c.rest(http.MethodPut, "/api/v1/admin/secrets/"+tc.secret, jsonBody(t, tc.body)); status != http.StatusBadRequest {
			t.Errorf("%s answered %d: %v", what, status, body)
		}
	}
	if n := platformCount2539(t, `SELECT count(*) FROM gateway_secrets WHERE value = ''`); n != 0 {
		t.Errorf("%d secrets are stored with an empty value", n)
	}

	peer := connectAs(t, devPeerAPIKey)
	mine := name3199("peer")
	status, body := peer.rest(http.MethodPut, "/api/v1/admin/secrets/"+mine, jsonBody(t, map[string]any{"waiting": true, "allow_connections": []string{conn}}))
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("somebody who is not an administrator was answered %d: %v", status, body)
	}
	if n := platformCount2539(t, `SELECT count(*) FROM gateway_secrets WHERE name = $1`, mine); n != 0 {
		t.Error("somebody who is not an administrator created a secret")
	}
	up.none(t, "refused saves")
}

// TestIssue3199_NoTokenIsAskedForWithAnEmptyClientSecret: a client_credentials
// connection whose client secret waits asks its identity provider for
// nothing, and asks with the value once it is entered.
func TestIssue3199_NoTokenIsAskedForWithAnEmptyClientSecret(t *testing.T) {
	c := connect(t)
	up := newUpstream3199(t)
	value := "cc-3199-" + unique1579() + "+/Zq"
	var mu sync.Mutex
	var asked []string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, _ := r.BasicAuth()
		if pass == "" {
			pass = r.PostFormValue("client_secret")
		}
		if plain, err := url.QueryUnescape(pass); err == nil && strings.Contains(pass, "%") {
			pass = plain
		}
		mu.Lock()
		asked = append(asked, pass)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if pass != value {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"acc-3199-at","expires_in":3600,"token_type":"Bearer"}`))
	}))
	t.Cleanup(idp.Close)
	conn := name3199("grant")
	secret := waitingSecret3199(t, c, conn, "")
	connection3199(t, c, "api", conn, map[string]any{
		"base_url": up.server.URL, "auth_mode": "oauth", "oauth_grant": "client_credentials",
		"oauth_token_url": idp.URL + "/token", "oauth_client_id": "acme-app", "oauth_client_secret": "{{secret:" + secret + "}}",
	})
	refusedBy3199(t, c, refused3199(conn, secret), "api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/rates"})
	mu.Lock()
	before := len(asked)
	mu.Unlock()
	if before != 0 {
		t.Fatalf("the identity provider was asked %d times with %q", before, asked)
	}
	up.none(t, "a call with no token")

	enter3199(t, c, secret, "", value, conn)
	c.call("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/rates", "purpose": "Acceptance #3199"})
	mu.Lock()
	defer mu.Unlock()
	if len(asked) == 0 || asked[len(asked)-1] != value {
		t.Fatalf("the identity provider was asked with %q, not the value", asked)
	}
	if auth, _ := up.got(); len(auth) != 1 || auth[0] != "Bearer acc-3199-at" {
		t.Fatalf("the upstream received %q", auth)
	}
}

// TestIssue3199_AnAuthenticatorWaitsForItsSeed: a request naming the code of a
// seed not entered yet is refused with nothing sent, its code is not shown,
// and once the seed is entered the request carries a six-digit code.
func TestIssue3199_AnAuthenticatorWaitsForItsSeed(t *testing.T) {
	c := connect(t)
	up := newUpstream3199(t)
	conn := name3199("portal")
	secret := waitingSecret3199(t, c, conn, "totp")
	connection3199(t, c, "api", conn, map[string]any{"base_url": up.server.URL, "auth_mode": "none"})
	want := refused3199(conn, secret)
	refusedBy3199(t, c, want, "api_invoke_endpoint", map[string]any{"connection": conn, "method": "POST", "path": "/login", "body": map[string]any{"code": "{{totp:" + secret + "}}"}})
	refusedBy3199(t, c, want, "api_invoke_endpoint", map[string]any{"connection": conn, "method": "POST", "path": "/login", "body": `{"code": "{{totp:` + secret + `}}"}`})
	up.none(t, "a request naming a waiting authenticator")
	if status, body := c.rest(http.MethodGet, "/api/v1/admin/secrets/"+secret+"/code", http.NoBody); status != http.StatusConflict || !strings.Contains(stringOf(body), "has no value yet") {
		t.Fatalf("the code of a seed not entered yet answered %d: %v", status, body)
	}

	if entered := enter3199(t, c, secret, "totp", rfcSeed2065, conn); strings.Contains(stringOf(entered), rfcSeed2065) {
		t.Fatalf("entering the seed returned it: %v", entered)
	}
	c.call("api_invoke_endpoint", map[string]any{"connection": conn, "method": "POST", "path": "/login", "body": map[string]any{"code": "{{totp:" + secret + "}}"}, "purpose": "Acceptance #3199"})
	_, bodies := up.got()
	var sent map[string]string
	if len(bodies) != 1 || json.Unmarshal([]byte(bodies[0]), &sent) != nil || len(sent["code"]) != 6 {
		t.Fatalf("the upstream received %q, not a six-digit code", bodies)
	}
}

// trino3199 is a coordinator's address that counts the connections opened to
// it. A password is sent only over TLS, and the platform's Trino client
// verifies every certificate, so against this one a query ends in the
// handshake: that a connection was opened is what shows the client was built.
// The password it is built with is pinned in the package's own test, against
// a coordinator whose certificate is trusted.
func trino3199(t *testing.T) (host, port string, opened func() int64) {
	t.Helper()
	var n atomic.Int64
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			n.Add(1)
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Hostname(), u.Port(), n.Load
}

// TestIssue3199_ATrinoConnectionIsBuiltWhenItsPasswordIsEntered: a kind that
// reads its credential once, as it builds its client. It saves with no client
// built, a query through it is refused on every replica with nothing opened to
// the coordinator, and entering the password through one replica puts it into
// service on both.
func TestIssue3199_ATrinoConnectionIsBuiltWhenItsPasswordIsEntered(t *testing.T) {
	a, b := connectReplicaPair(t)
	host, port, opened := trino3199(t)
	conn := name3199("trino")
	secret := waitingSecret3199(t, a, conn, "")
	saved := connection3199(t, a, "trino", conn, map[string]any{
		"host": host, "port": json.Number(port), "user": "svc", "ssl": true, "catalog": "memory", "schema": "default",
		"password": "{{secret:" + secret + "}}",
	})
	if fmt.Sprint(saved["waiting_for"]) != "["+secret+"]" {
		t.Fatalf("the save answered waiting_for %v", saved["waiting_for"])
	}
	for _, c := range []*client{a, b} {
		refusedBy3199(t, c, refused3199(conn, secret), "trino_query", map[string]any{"connection": conn, "sql": "SELECT 1 AS n"})
	}
	if n := opened(); n != 0 {
		t.Fatalf("%d connections were opened to the coordinator while the password waited", n)
	}

	enter3199(t, a, secret, "", "trino-3199-"+unique1579(), conn)
	for _, c := range []*client{a, b} {
		before := opened()
		_, text, err := c.callRaw("trino_query", map[string]any{
			"connection": conn, "sql": "SELECT 1 AS n", "timeout_seconds": 5, "purpose": "Acceptance #3199: the password was entered.",
		})
		if err != nil || strings.Contains(text, "has no value yet") {
			t.Fatalf("the query after the password was entered: %v %s", err, text)
		}
		if opened() == before {
			t.Fatal("the query opened no connection to the coordinator")
		}
		if got := waits3199(t, c, "trino", conn); len(got) != 0 {
			t.Fatalf("the connection still says it waits for %v", got)
		}
	}
}

// TestIssue3199_AnS3ConnectionIsBuiltWhenBothItsKeysAreEntered: a connection
// that names two waiting secrets says so, still waits after the first, and
// lists its buckets on both replicas after the second.
func TestIssue3199_AnS3ConnectionIsBuiltWhenBothItsKeysAreEntered(t *testing.T) {
	a, b := connectReplicaPair(t)
	conn := name3199("s3")
	idSecret, keySecret := waitingSecret3199(t, a, conn, ""), waitingSecret3199(t, a, conn, "")
	connection3199(t, a, "s3", conn, s3Config1806(idSecret, keySecret))
	if got := waits3199(t, b, "s3", conn); len(got) != 2 {
		t.Fatalf("the connection says it waits for %v, want both keys", got)
	}
	_, tested := b.rest(http.MethodPost, "/api/v1/admin/connection-instances/s3/"+conn+"/test", http.NoBody)
	if text := fmt.Sprint(tested["error"]); !strings.HasPrefix(text, "Not tested: ") || !strings.HasSuffix(text, " have no value yet") {
		t.Fatalf("the connection test answered %v", tested)
	}
	for _, c := range []*client{a, b} {
		refusedBy3199(t, c, conn+" was not called: its secret ", "s3_list", map[string]any{"connection": conn})
	}
	enter3199(t, a, idSecret, "", "dev-access-key", conn)
	for _, c := range []*client{a, b} {
		refusedBy3199(t, c, refused3199(conn, keySecret), "s3_list", map[string]any{"connection": conn})
	}
	enter3199(t, a, keySecret, "", "dev-secret-key", conn)
	for _, c := range []*client{a, b} {
		if res, text, err := c.callRaw("s3_list", map[string]any{"connection": conn, "purpose": "Acceptance #3199: both keys were entered."}); err != nil || res.IsError {
			t.Fatalf("s3_list after both keys were entered: %v %s", err, text)
		}
	}
}

// TestIssue3199_AnApplicationDatabaseIsBuiltWhenItsPasswordIsEntered: a
// script's statement on it is refused naming the secret, not sent to Trino as
// a connection no database has, and reads the database once the password is
// entered.
func TestIssue3199_AnApplicationDatabaseIsBuiltWhenItsPasswordIsEntered(t *testing.T) {
	a, b := connectReplicaPair(t)
	conn := name3199("appdb")
	secret := waitingSecret3199(t, a, conn, "")
	connection3199(t, a, "appdb", conn, map[string]any{
		"host": "localhost", "port": targetPort(), "database": "orders", "user": "orders_app", "password": "{{secret:" + secret + "}}",
		"sslmode": "disable", "max_conns": 2,
	})
	source := `def main():
    """Asks the application database who it is connected as."""
    print(json.encode(platform.query("SELECT current_user AS who", connection="` + conn + `")))
`
	for _, c := range []*client{a, b} {
		draft := draft2428(c, "acceptance-3199-appdb-"+unique1579(), source, false)
		if draft["status"] == "succeeded" || !strings.Contains(stringOf(draft), "its secret "+secret+" has no value yet") {
			t.Fatalf("the statement was not refused naming the secret: %v", draft)
		}
	}
	enter3199(t, a, secret, "", "orders_secret", conn)
	for _, c := range []*client{a, b} {
		draft := draft2428(c, "acceptance-3199-appdb-"+unique1579(), source, false)
		if draft["status"] != "succeeded" || !strings.Contains(stringOf(draft["log"]), "orders_app") {
			t.Fatalf("the statement after the password was entered: %v", draft)
		}
	}
}

// TestIssue3199_AWaitingConnectionDoesNotStopTheStart: a platform whose only
// Trino connection waits for its password starts, and says what the
// connection waits for.
func TestIssue3199_AWaitingConnectionDoesNotStopTheStart(t *testing.T) {
	db := fmt.Sprintf("acceptance_3199_%d", time.Now().UnixNano())
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+db)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + db + "?sslmode=disable"
	config := fmt.Sprintf(config3199, dsn)

	first := startPlatform(t, config)
	first.serving(t, 3*time.Minute)
	first.stop(t)

	devPSQL(t, db, `INSERT INTO gateway_secrets (name, value, allow_connections) VALUES ('warehouse-key', NULL, '{warehouse}')`)
	devPSQL(t, db, `INSERT INTO connection_instances (kind, name, config, created_by) VALUES ('trino', 'warehouse', `+
		`'{"host": "trino.internal", "port": 8443, "user": "svc", "password": "{{secret:warehouse-key}}", "ssl": true}', 'acceptance')`)

	second := startPlatform(t, config)
	second.serving(t, 3*time.Minute)
	c := connectAt(t, second.base, "acceptance-3199-key")
	refusedBy3199(t, c, refused3199("warehouse", "warehouse-key"), "trino_query", map[string]any{"connection": "warehouse", "sql": "SELECT 1"})
}

const config3199 = `
server:
  name: acceptance-3199
  transport: http
  address: "%%s"
auth:
  api_keys:
    enabled: true
    keys:
      - key: "acceptance-3199-key"
        name: "acceptance"
        roles: ["admin"]
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
database:
  dsn: "%s"
scripts:
  worker:
    enabled: false
notifications:
  enabled: false
thumbnails:
  enabled: false
`
