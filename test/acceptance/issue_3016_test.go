//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Issue #3016: an api connection signed in through the browser
// (authorization_code) could not name a stored secret in oauth_client_id or
// oauth_client_secret, and could not be saved with them empty, so its client
// secret had to be written into the connection's config. Both fields now
// accept {{secret:<name>}}, filled only in the token request (and the client
// id in the authorization URL the operator's browser is sent to, as OAuth
// defines it); either may be left empty until the client is registered, read
// back as empty (the portal shows "Not set"), and Connect then refuses
// saying what is missing.
//
// The identity provider is a token endpoint this test serves: it accepts the
// exchange only when both stored values arrive, and in the refusal criterion
// it refuses while echoing both values, as written, JSON-escaped and
// URL-escaped, the way some providers repeat a request in an error.
//
// Wire forms: admin REST routes with typed JSON bodies, so each field admits
// one form, sent as a literal request body: the connection's config fields
// (base_url, auth_mode, oauth_grant, oauth_authorization_url,
// oauth_token_url, oauth_client_id, oauth_client_secret) are strings, the
// secret's value and description are strings and allow_connections and
// allow_personas arrays of strings; the oauth-start body is an object whose
// return_url is a string; the callback's code and state are query
// parameters, the one form a query admits.

// idp3016 is the token endpoint: it answers a token only for the stored
// client id and secret, or refuses echoing them when refuse is set.
type idp3016 struct {
	server        *httptest.Server
	id, secret    string
	refuse        atomic.Bool
	exchanges     atomic.Int32
	rightExchange atomic.Int32
}

func newIDP3016(t *testing.T, id, secret string) *idp3016 {
	t.Helper()
	p := &idp3016{id: id, secret: secret}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		p.exchanges.Add(1)
		user, pass, _ := r.BasicAuth()
		w.Header().Set("Content-Type", "application/json")
		if p.refuse.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			quoted, _ := json.Marshal(pass)
			_, _ = fmt.Fprintf(w, `{"error":"invalid_client","error_description":"client %s secret %s (%s) refused"}`,
				user, strings.Trim(string(quoted), `"`), url.QueryEscape(pass))
			return
		}
		if user != p.id || pass != p.secret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"wrong client"}`))
			return
		}
		p.rightExchange.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"acc-3016-at","refresh_token":"acc-3016-rt","expires_in":3600,"token_type":"Bearer"}`))
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

// world3016 is one criterion's connection, its two stored secrets and the
// identity provider they belong to.
type world3016 struct {
	admin      *client
	name       string
	id, secret string
	idp        *idp3016
}

// setup3016 stores a client id and secret allowed to one new connection
// and saves that connection naming both.
func setup3016(t *testing.T) *world3016 {
	t.Helper()
	admin := connect(t)
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	w := &world3016{
		admin:  admin,
		name:   "acc-3016-" + stamp,
		id:     "client-3016-" + stamp,
		secret: "s3cr3t/3016+" + stamp + "=&Zq!",
	}
	w.idp = newIDP3016(t, w.id, w.secret)
	for secret, value := range map[string]string{"acc3016_id_" + stamp: w.id, "acc3016_secret_" + stamp: w.secret} {
		status := admin.restJSON(http.MethodPut, "/api/v1/admin/secrets/"+secret, map[string]any{
			"description": "Acceptance #3016", "value": value,
			"allow_connections": []string{w.name}, "allow_personas": []string{},
		})
		if status != http.StatusCreated {
			t.Fatalf("storing secret %s answered %d", secret, status)
		}
		t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/secrets/"+secret, http.NoBody) })
	}
	w.save(t, "{{secret:acc3016_id_"+stamp+"}}", "{{secret:acc3016_secret_"+stamp+"}}")
	return w
}

func (w *world3016) path() string { return "/api/v1/admin/connection-instances/api/" + w.name }

func (w *world3016) save(t *testing.T, id, secret string) {
	t.Helper()
	t.Cleanup(func() { w.admin.rest(http.MethodDelete, w.path(), http.NoBody) })
	status, body := w.admin.rest(http.MethodPut, w.path(), jsonBody(t, map[string]any{
		"config": map[string]any{
			"base_url":                "https://upstream.example.com",
			"auth_mode":               "oauth",
			"oauth_grant":             "authorization_code",
			"oauth_authorization_url": w.idp.server.URL + "/authorize",
			"oauth_token_url":         w.idp.server.URL + "/token",
			"oauth_client_id":         id,
			"oauth_client_secret":     secret,
		},
		"description": "Acceptance #3016: a browser sign-in whose client is a stored secret.",
	}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving the connection answered %d: %v", status, body)
	}
}

// start calls the Connect button's route.
func (w *world3016) start(t *testing.T) (int, map[string]any) {
	t.Helper()
	return w.admin.rest(http.MethodPost, "/api/v1/admin/connections/api/"+w.name+"/oauth-start",
		jsonBody(t, map[string]any{"return_url": "/portal/admin/connections"}))
}

// callback is the provider's redirect of the operator's browser back to the
// platform, not followed: it answers 302 on success and an error page on a
// failed exchange.
func (w *world3016) callback(t *testing.T, state string) (int, string) {
	t.Helper()
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(w.admin.ctx, http.MethodGet,
		w.admin.base+"/api/v1/admin/oauth/callback?code=acc-3016-code&state="+url.QueryEscape(state), http.NoBody)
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

// noValues3016 fails when either stored value, in any of its forms, is in
// text.
func (w *world3016) noValues(t *testing.T, sink, text string) {
	t.Helper()
	for what, value := range map[string]string{"client id": w.id, "client secret": w.secret} {
		for _, form := range secretForms(value) {
			if strings.Contains(text, form) {
				t.Errorf("the %s reached the %s", what, sink)
			}
		}
	}
}

// TestIssue3016_SignInFillsBothStoredSecrets: the connection saves naming
// both secrets, Connect sends the browser to the provider with the stored
// client id, the callback's exchange carries both stored values and the
// connection holds a token.
func TestIssue3016_SignInFillsBothStoredSecrets(t *testing.T) {
	w := setup3016(t)
	status, out := w.start(t)
	if status != http.StatusOK {
		t.Fatalf("Connect answered %d: %v", status, out)
	}
	auth, _ := out["authorization_url"].(string)
	u, err := url.Parse(auth)
	if err != nil || u.Query().Get("client_id") != w.id {
		t.Fatalf("the provider is not sent the stored client id: %s", auth)
	}
	state, _ := out["state"].(string)
	if code, page := w.callback(t, state); code != http.StatusFound {
		t.Fatalf("the callback answered %d: %s", code, page)
	}
	if w.idp.rightExchange.Load() != 1 {
		t.Fatalf("the provider received %d exchanges, %d with both stored values", w.idp.exchanges.Load(), w.idp.rightExchange.Load())
	}
	status, body := w.admin.rest(http.MethodGet, "/api/v1/admin/connections/api/"+w.name+"/oauth-status", http.NoBody)
	if acquired, _ := body["token_acquired"].(bool); status != http.StatusOK || !acquired {
		t.Fatalf("the connection holds no token after Connect: %d %v", status, body)
	}
}

// TestIssue3016_TheValuesReachNoReadExportAuditOrLog: after a sign-in and a
// refused one whose provider echoes both values, the connection reads back
// with the references, and neither value is in the connection read, the
// config export, the audit rows, the callback's error page or the platform's
// logs and spans, as written, base64, hex, URL- or JSON-escaped.
func TestIssue3016_TheValuesReachNoReadExportAuditOrLog(t *testing.T) {
	w := setup3016(t)
	_, out := w.start(t)
	state, _ := out["state"].(string)
	if code, page := w.callback(t, state); code != http.StatusFound {
		t.Fatalf("the callback answered %d: %s", code, page)
	}

	w.idp.refuse.Store(true)
	_, out = w.start(t)
	state, _ = out["state"].(string)
	code, page := w.callback(t, state)
	if code == http.StatusFound || !strings.Contains(page, "invalid_client") {
		t.Fatalf("the refused exchange answered %d without the provider's refusal: %s", code, page)
	}

	sinks := map[string]string{"callback error page": page}
	status, body := w.admin.rest(http.MethodGet, w.path(), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the connection answered %d", status)
	}
	cfg, _ := body["config"].(map[string]any)
	for _, key := range []string{"oauth_client_id", "oauth_client_secret"} {
		if v, _ := cfg[key].(string); !strings.HasPrefix(v, "{{secret:acc3016_") {
			t.Errorf("%s reads %q, want the reference", key, v)
		}
	}
	raw, _ := json.Marshal(body)
	sinks["connection read"] = string(raw)
	_, export := w.admin.rest(http.MethodGet, "/api/v1/admin/config/export", http.NoBody)
	raw, _ = json.Marshal(export)
	sinks["config export"] = string(raw)
	raw, _ = json.Marshal(w.admin.list("/api/v1/admin/audit/events?per_page=200"))
	sinks["audit rows"] = string(raw)
	sinks["logs and spans"] = devSinkText(t)
	for sink, text := range sinks {
		w.noValues(t, sink, text)
	}
}

// TestIssue3016_AClientNotSetYetSavesAndConnectSaysWhatIsMissing: the
// connection saves with both client fields empty, reads them back empty
// (the portal's "Not set"), and Connect refuses naming both fields and the
// stored-secret option, asking the provider nothing.
func TestIssue3016_AClientNotSetYetSavesAndConnectSaysWhatIsMissing(t *testing.T) {
	w := setup3016(t)
	w.save(t, "", "")
	status, body := w.admin.rest(http.MethodGet, w.path(), http.NoBody)
	cfg, _ := body["config"].(map[string]any)
	if status != http.StatusOK || cfg["oauth_client_id"] != "" || cfg["oauth_client_secret"] != "" {
		t.Fatalf("the empty client does not read back empty: %d %v", status, cfg)
	}
	status, out := w.start(t)
	detail := fmt.Sprint(out["detail"])
	if status != http.StatusConflict || !strings.Contains(detail, "oauth_client_id and oauth_client_secret") ||
		!strings.Contains(detail, "{{secret:<name>}}") {
		t.Fatalf("Connect answered %d %q, want a refusal naming both fields and the stored-secret option", status, detail)
	}
	if n := w.idp.exchanges.Load(); n != 0 {
		t.Fatalf("the provider was asked %d times", n)
	}
}
