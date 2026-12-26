//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Issue #3238: a browser sign-in always sent PKCE, so a provider that
// refuses it from a web app could not be signed in to at all. An api or
// graphql connection may now set oauth_pkce to false; unset or true keeps
// PKCE, and an mcp connection refuses the key.
//
// The provider is an authorization server this test serves. It records what
// each token request carried and, when refusesPKCE is set, refuses any that
// carries a code_verifier with invalid_client, as such providers do.
//
// Wire forms: oauth_pkce is a boolean inside a connection's config, which the
// save route takes as an untyped object, so every JSON form is sent: true,
// false, a string, a number, null, an array and an object. The other config
// keys are strings; oauth-start's return_url is a string; the callback's code
// and state are query parameters. api_invoke_endpoint is sent its
// connection, method, path and purpose, all strings.

const analystKey3238 = analystKey1892

// token3238 is what one token request carried.
type token3238 struct {
	verifier    bool
	client, key string
}

type idp3238 struct {
	server      *httptest.Server
	refusesPKCE bool
	mu          sync.Mutex
	tokens      []token3238
}

func newIDP3238(t *testing.T, refusesPKCE bool) *idp3238 {
	t.Helper()
	p := &idp3238{refusesPKCE: refusesPKCE}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		user, pass, _ := r.BasicAuth()
		_, verifier := r.PostForm["code_verifier"]
		p.mu.Lock()
		p.tokens = append(p.tokens, token3238{verifier: verifier, client: user, key: pass})
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if verifier && p.refusesPKCE {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprintf(w, `{"error":"invalid_client","error_description":"client %s secret %s refused"}`, user, pass)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"acc-3238-at","refresh_token":"acc-3238-rt","expires_in":3600,"token_type":"Bearer"}`))
	})
	mux.HandleFunc("/v1/me", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer acc-3238-at" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"me":"signed in"}`))
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

func (p *idp3238) requests() []token3238 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]token3238(nil), p.tokens...)
}

// conn3238 is one criterion's connection.
type conn3238 struct {
	admin              *client
	kind, name, secret string
	idp                *idp3238
}

func newConn3238(t *testing.T, kind string, idp *idp3238) *conn3238 {
	t.Helper()
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	c := &conn3238{admin: connect(t), kind: kind, name: "acc-3238-" + stamp, secret: "s3cr3t/3238+" + stamp + "=&Zq!", idp: idp}
	t.Cleanup(func() { c.admin.rest(http.MethodDelete, c.path(), http.NoBody) })
	return c
}

func (c *conn3238) path() string {
	return "/api/v1/admin/connection-instances/" + c.kind + "/" + c.name
}

// put saves the connection with extra config keys and returns the answer.
func (c *conn3238) put(t *testing.T, as *client, extra map[string]any) (int, map[string]any) {
	t.Helper()
	config := map[string]any{
		"auth_mode":               "oauth",
		"oauth_grant":             "authorization_code",
		"oauth_authorization_url": c.idp.server.URL + "/authorize",
		"oauth_token_url":         c.idp.server.URL + "/token",
		"oauth_client_id":         "client-3238",
		"oauth_client_secret":     c.secret,
	}
	switch c.kind {
	case "mcp":
		config["endpoint"] = c.idp.server.URL + "/mcp"
	case "graphql":
		config["endpoint_url"] = c.idp.server.URL + "/graphql"
	default:
		config["base_url"] = c.idp.server.URL
	}
	for k, v := range extra {
		config[k] = v
	}
	return as.rest(http.MethodPut, c.path(), jsonBody(t, map[string]any{
		"config": config, "description": "Acceptance #3238: a browser sign-in with PKCE on or off.",
	}))
}

func (c *conn3238) save(t *testing.T, extra map[string]any) {
	t.Helper()
	if status, body := c.put(t, c.admin, extra); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving the connection with %v answered %d: %v", extra, status, body)
	}
}

// start is the Connect button; it returns the provider's address and state.
func (c *conn3238) start(t *testing.T) (authURL, state string) {
	t.Helper()
	status, out := c.admin.rest(http.MethodPost, "/api/v1/admin/connections/"+c.kind+"/"+c.name+"/oauth-start", jsonBody(t, map[string]any{"return_url": "/portal/admin/connections"}))
	if status != http.StatusOK {
		t.Fatalf("Connect answered %d: %v", status, out)
	}
	authURL, _ = out["authorization_url"].(string)
	state, _ = out["state"].(string)
	return authURL, state
}

// callback is the provider's redirect of the browser, not followed.
func (c *conn3238) callback(t *testing.T, state string) (int, string) {
	t.Helper()
	return c.callbackAt(t, "/api/v1/admin/oauth/callback", state)
}

func (c *conn3238) callbackAt(t *testing.T, route, state string) (int, string) {
	t.Helper()
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	target := c.admin.base + route + "?code=acc-3238-code"
	if state != "" {
		target += "&state=" + url.QueryEscape(state)
	}
	req, err := http.NewRequestWithContext(c.admin.ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		t.Fatalf("building the callback: %v", err)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatalf("the callback: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Location") + "\n" + string(raw)
}

func (c *conn3238) status(t *testing.T) map[string]any {
	t.Helper()
	status, body := c.admin.rest(http.MethodGet, "/api/v1/admin/connections/"+c.kind+"/"+c.name+"/oauth-status", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("oauth-status answered %d: %v", status, body)
	}
	return body
}

// challenge3238 reports whether the provider's address carries a PKCE challenge,
// and fails when it carries half of one.
func challenge3238(t *testing.T, authURL string) bool {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("the provider's address does not parse: %v", err)
	}
	q := u.Query()
	if q.Has("code_challenge") != (q.Get("code_challenge_method") == "S256") {
		t.Fatalf("the provider's address carries half a challenge: %s", authURL)
	}
	return q.Has("code_challenge")
}

// TestIssue3238_AProviderThatRefusesPKCESignsInWithItOff: with PKCE on the
// provider refuses the exchange; with oauth_pkce false the same connection
// signs in, neither request carries PKCE, the client still authenticates by
// HTTP Basic, and its first api_invoke_endpoint call succeeds.
func TestIssue3238_AProviderThatRefusesPKCESignsInWithItOff(t *testing.T) {
	c := newConn3238(t, "api", newIDP3238(t, true))
	c.save(t, nil)
	_, state := c.start(t)
	if code, page := c.callback(t, state); code == http.StatusFound || !strings.Contains(page, "invalid_client") {
		t.Fatalf("the provider did not refuse PKCE: %d %s", code, page)
	}

	c.save(t, map[string]any{"oauth_pkce": false})
	authURL, state := c.start(t)
	if challenge3238(t, authURL) {
		t.Fatalf("the provider's address carries a challenge with PKCE off: %s", authURL)
	}
	if code, page := c.callback(t, state); code != http.StatusFound {
		t.Fatalf("the callback answered %d: %s", code, page)
	}
	reqs := c.idp.requests()
	last := reqs[len(reqs)-1]
	if last.verifier || last.client != "client-3238" || last.key != c.secret {
		t.Fatalf("the token request carried verifier=%v client=%q, right secret=%v", last.verifier, last.client, last.key == c.secret)
	}
	res, text, err := c.admin.callRaw("api_invoke_endpoint", map[string]any{
		"connection": c.name, "method": "GET", "path": "/v1/me", "purpose": "Acceptance #3238: first call after a sign-in without PKCE",
	})
	if err != nil || res.IsError || !strings.Contains(text, "signed in") {
		t.Fatalf("the first call after sign-in failed: %v %s", err, text)
	}
}

// TestIssue3238_PKCEStaysOnUnlessTurnedOff: unset and true both send the
// challenge and the verifier and false neither, on both kinds, and through the
// older api-gateway callback address too. The older start route is served only
// by a deployment with no shared token store, which this stack is not:
// TestStartAPIGatewayOAuth_PKCEOff covers it.
func TestIssue3238_PKCEStaysOnUnlessTurnedOff(t *testing.T) {
	for _, kind := range []string{"api", "graphql"} {
		for _, tc := range []struct {
			name  string
			extra map[string]any
			on    bool
		}{
			{"unset", nil, true},
			{"true", map[string]any{"oauth_pkce": true}, true},
			{"false", map[string]any{"oauth_pkce": false}, false},
		} {
			t.Run(kind+"_"+tc.name, func(t *testing.T) {
				c := newConn3238(t, kind, newIDP3238(t, false))
				c.save(t, tc.extra)
				if off, _ := c.status(t)["pkce_off"].(bool); off == tc.on {
					t.Errorf("oauth-status says pkce_off=%v", off)
				}
				authURL, state := c.start(t)
				if got := challenge3238(t, authURL); got != tc.on {
					t.Errorf("challenge sent = %v, want %v", got, tc.on)
				}
				if code, page := c.callback(t, state); code != http.StatusFound {
					t.Fatalf("the callback answered %d: %s", code, page)
				}
				if reqs := c.idp.requests(); len(reqs) != 1 || reqs[0].verifier != tc.on {
					t.Errorf("the token requests were %d, verifier sent = %v, want %v", len(reqs), reqs[0].verifier, tc.on)
				}
				if off, _ := c.status(t)["pkce_off"].(bool); off == tc.on {
					t.Errorf("signed in, oauth-status says pkce_off=%v", off)
				}
				_, state = c.start(t)
				if code, page := c.callbackAt(t, "/api/v1/admin/api-gateway/oauth/callback", state); code != http.StatusFound {
					t.Fatalf("the older callback answered %d: %s", code, page)
				}
				if reqs := c.idp.requests(); len(reqs) != 2 || reqs[1].verifier != tc.on {
					t.Errorf("older callback: token requests %d, want 2 with verifier %v", len(reqs), tc.on)
				}
			})
		}
	}
}

// TestIssue3238_ASignInFinishesAsItStarted: changing the setting between
// Connect and the callback changes the next sign-in, not the one under way.
func TestIssue3238_ASignInFinishesAsItStarted(t *testing.T) {
	c := newConn3238(t, "api", newIDP3238(t, false))
	for i, startedOn := range []bool{true, false} {
		c.save(t, map[string]any{"oauth_pkce": startedOn})
		_, state := c.start(t)
		c.save(t, map[string]any{"oauth_pkce": !startedOn})
		if code, page := c.callback(t, state); code != http.StatusFound {
			t.Fatalf("started with PKCE %v: the callback answered %d: %s", startedOn, code, page)
		}
		if reqs := c.idp.requests(); len(reqs) != i+1 || reqs[i].verifier != startedOn {
			t.Fatalf("started with PKCE %v: verifier sent = %v", startedOn, reqs[len(reqs)-1].verifier)
		}
	}
}

// TestIssue3238_ACallbackStillNeedsALiveState: with PKCE off, a callback with
// no state, one never issued, one already used and one expired are refused
// and the provider is not asked.
func TestIssue3238_ACallbackStillNeedsALiveState(t *testing.T) {
	c := newConn3238(t, "api", newIDP3238(t, false))
	c.save(t, map[string]any{"oauth_pkce": false})
	_, used := c.start(t)
	if code, page := c.callback(t, used); code != http.StatusFound {
		t.Fatalf("the first callback answered %d: %s", code, page)
	}
	_, expired := c.start(t)
	db := devDB(t)
	var verifier string
	var without bool
	if err := db.QueryRow(`UPDATE oauth_pkce_states SET expires_at = NOW() - INTERVAL '1 second' WHERE state = $1
		RETURNING code_verifier, without_pkce`, expired).Scan(&verifier, &without); err != nil {
		t.Fatalf("expiring the state: %v", err)
	}
	if verifier != "" || !without {
		t.Errorf("the pending sign-in stores a verifier (%d bytes), without_pkce=%v", len(verifier), without)
	}
	for what, state := range map[string]string{"missing": "", "never issued": "acc-3238-invented", "used": used, "expired": expired} {
		for _, route := range []string{"/api/v1/admin/oauth/callback", "/api/v1/admin/api-gateway/oauth/callback"} {
			code, page := c.callbackAt(t, route, state)
			if code != http.StatusBadRequest || !strings.Contains(page, "This sign-in is not open any more") {
				t.Errorf("%s state on %s answered %d: %s", what, route, code, page)
			}
		}
	}
	if n := len(c.idp.requests()); n != 1 {
		t.Errorf("the provider was asked %d times, want once", n)
	}
}

// TestIssue3238_OnlyABooleanAndNeverOnMCP: every other JSON form is refused
// naming the key on api and graphql, an mcp connection refuses the key in any
// form and in its nested oauth block, and a refused save stores nothing.
func TestIssue3238_OnlyABooleanAndNeverOnMCP(t *testing.T) {
	idp := newIDP3238(t, false)
	forms := map[string]any{
		`"false"`: "false", `"true"`: "true", `0`: 0, `null`: nil, `[]`: []any{false}, `{}`: map[string]any{"on": false},
	}
	refused := func(c *conn3238, form string, extra map[string]any, want string) {
		t.Helper()
		status, body := c.put(t, c.admin, extra)
		detail := fmt.Sprint(body["detail"])
		if status != http.StatusBadRequest || !strings.Contains(detail, want) {
			t.Errorf("%s with oauth_pkce %s answered %d %q, want 400 saying %q", c.kind, form, status, detail, want)
		}
		if status, _ := c.admin.rest(http.MethodGet, c.path(), http.NoBody); status != http.StatusNotFound {
			t.Errorf("%s with oauth_pkce %s: the refused connection reads %d", c.kind, form, status)
		}
	}
	for _, kind := range []string{"api", "graphql"} {
		c := newConn3238(t, kind, idp)
		for form, v := range forms {
			refused(c, form, map[string]any{"oauth_pkce": v}, "oauth_pkce must be true or false")
		}
	}
	forms["false"], forms["true"] = false, true
	c := newConn3238(t, "mcp", idp)
	const want = "oauth_pkce is not available on an mcp connection"
	for form, v := range forms {
		refused(c, form, map[string]any{"oauth_pkce": v}, want)
	}
	refused(c, "nested false", map[string]any{"oauth": map[string]any{"pkce": false}}, want)
	refused(c, "nested oauth_pkce", map[string]any{"oauth": map[string]any{"oauth_pkce": false}}, want)
}

// TestIssue3238_OnlyAnAdministratorChangesIt: a caller who is not an
// administrator can neither turn PKCE off nor start the sign-in nor read the
// setting, and the setting is unchanged after.
func TestIssue3238_OnlyAnAdministratorChangesIt(t *testing.T) {
	c := newConn3238(t, "api", newIDP3238(t, false))
	c.save(t, nil)
	analyst := connectAs(t, analystKey3238)
	if status, body := c.put(t, analyst, map[string]any{"oauth_pkce": false}); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("an analyst's save answered %d: %v", status, body)
	}
	base := "/api/v1/admin/connections/api/" + c.name
	for route, method := range map[string]string{base + "/oauth-start": http.MethodPost, base + "/oauth-status": http.MethodGet, c.path(): http.MethodGet} {
		if status, body := analyst.rest(method, route, http.NoBody); status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("an analyst's %s %s answered %d: %v", method, route, status, body)
		}
	}
	if authURL, _ := c.start(t); !challenge3238(t, authURL) {
		t.Error("the refused save turned PKCE off")
	}
}

// TestIssue3238_TheClientSecretReachesNoSink: after a sign-in with PKCE off
// and a refused one whose provider echoes the secret, the connection reads
// back with the setting, and the secret is in none of the provider's
// address, the callback pages, the status, the read, the export, the audit
// rows or the logs, as written, base64, hex, URL-, JSON- or HTML-escaped.
func TestIssue3238_TheClientSecretReachesNoSink(t *testing.T) {
	c := newConn3238(t, "api", newIDP3238(t, true))
	sinks := map[string]string{}
	for what, on := range map[string]bool{"signed in": false, "refused": true} {
		c.save(t, map[string]any{"oauth_pkce": on})
		authURL, state := c.start(t)
		code, page := c.callback(t, state)
		if (code == http.StatusFound) == on {
			t.Fatalf("%s: the callback answered %d: %s", what, code, page)
		}
		sinks[what+" address"], sinks[what+" callback page"] = authURL, page
	}
	c.save(t, map[string]any{"oauth_pkce": false})
	status, body := c.admin.rest(http.MethodGet, c.path(), http.NoBody)
	cfg, _ := body["config"].(map[string]any)
	if v, ok := cfg["oauth_pkce"].(bool); status != http.StatusOK || !ok || v {
		t.Errorf("the connection reads %d with oauth_pkce %v, want false", status, cfg["oauth_pkce"])
	}
	add := func(sink string, v any) {
		raw, _ := json.Marshal(v)
		sinks[sink] = string(raw)
	}
	add("connection read", body)
	add("oauth status", c.status(t))
	res, export := issue3238Export(t, c.admin)
	if res != http.StatusOK {
		t.Errorf("the config export answered %d", res)
	}
	sinks["config export"] = export
	add("audit rows", c.admin.list("/api/v1/admin/audit/events?per_page=200"))
	_, events := issue3238Get(t, c.admin, "/api/v1/admin/connections/api/"+c.name+"/auth-events")
	sinks["sign-in history"] = events
	sinks["logs and spans"] = devSinkText(t)
	for sink, text := range sinks {
		for _, form := range append(secretForms(c.secret), html.EscapeString(c.secret)) {
			if strings.Contains(text, form) {
				t.Errorf("the client secret reached the %s", sink)
			}
		}
	}
}

func issue3238Export(t *testing.T, c *client) (int, string) {
	t.Helper()
	return issue3238Get(t, c, "/api/v1/admin/config/export")
}

// issue3238Get reads a route's body as text: the export is YAML and the
// history an array.
func issue3238Get(t *testing.T, c *client, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, c.base+path, http.NoBody)
	if err != nil {
		t.Fatalf("building %s: %v", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}
