//go:build integration

package acceptance

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3249: an MCP server that lets clients register themselves is
// connected with its address alone. The authorization server is the dev stack's
// Keycloak behind TLS (https://localhost:9287, dev/tls/api-test-tls.conf),
// which registers clients (RFC 7591) and deletes them (RFC 7592); the MCP
// server in front of it is the official Go SDK's, served by this test and
// checking every token at Keycloak. What Keycloak never does (no registration
// endpoint, details that name another issuer, an address inside the network, a
// secret repeated in an error) is answered by standIn3249.
//
// What a person sees: the New connection form asks for no client id, the OAuth
// status card says the client was registered automatically, when, by whom and
// with which sign-in service, and offers Register again; a server that does not
// register clients is refused with a sentence saying what to enter instead. The
// card's words and the dialog are held by ui/src's own tests; these criteria
// hold the answers it draws.
//
// Wire forms: PUT /api/v1/admin/connection-instances/mcp/{name} takes a JSON
// object whose config is an object: oauth_registration is a string, sent at the
// top level and as registration inside the nested oauth object (both are sent),
// and refused as a boolean; endpoint, auth_mode, oauth_grant, oauth_scope and
// tls_ca_bundle_pem are strings; oauth_registration_details is an object the
// platform writes, sent forged and ignored. POST
// /api/v1/admin/connections/mcp/{name}/register-oauth takes no body. oauth-start
// takes return_url as a string. The callback takes code, state and iss in its
// query. The registered tool is called with literal tools/call arguments.

const (
	registration3249 = "automatic"
	keycloakTLS3249  = "https://localhost:9287"
	realm3249        = "mcp-platform"
	person3249       = "admin@example.com"
	personPass3249   = "admin-password"
	callback3249     = "/api/v1/admin/oauth/callback"
	wait3249         = 60 * time.Second
	tail3249         = `+/\"&<=?`
)

func path3249(name string) string { return "/api/v1/admin/connection-instances/mcp/" + name }

func oauth3249(name, action string) string {
	return "/api/v1/admin/connections/mcp/" + name + "/" + action
}

// remove3249 deletes the connection when the test ends, which also deletes its
// client at the sign-in service.
func remove3249(t *testing.T, c *client, name string) {
	t.Cleanup(func() { c.rest(http.MethodDelete, path3249(name), http.NoBody) })
}

// config3249 is what the New connection form sends for a server that registers
// clients itself: an address, and nothing about a client.
func config3249(name, endpoint, ca string) map[string]any {
	return map[string]any{
		"endpoint": endpoint, "auth_mode": "oauth", "oauth_grant": "authorization_code",
		"oauth_registration": registration3249, "connection_name": name,
		"connect_timeout": "10s", "call_timeout": "20s", "tls_ca_bundle_pem": ca,
	}
}

func save3249(t *testing.T, c *client, name string, config map[string]any) (int, map[string]any) {
	t.Helper()
	return c.rest(http.MethodPut, path3249(name), jsonBody(t, map[string]any{"config": config, "description": "Acceptance #3249"}))
}

func registration3249Of(t *testing.T, c *client, name string) (status, registration map[string]any) {
	t.Helper()
	code, status := c.rest(http.MethodGet, oauth3249(name, "oauth-status"), http.NoBody)
	if code != http.StatusOK {
		t.Fatalf("the OAuth status answered %d: %v", code, status)
	}
	registration, _ = status["registration"].(map[string]any)
	return status, registration
}

func start3249(t *testing.T, c *client, name string) (auth *url.URL, state string) {
	t.Helper()
	code, got := c.rest(http.MethodPost, oauth3249(name, "oauth-start"), jsonBody(t, map[string]any{"return_url": "/portal/admin/connections"}))
	if code != http.StatusOK {
		t.Fatalf("Connect answered %d: %v", code, got)
	}
	auth, err := url.Parse(got["authorization_url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return auth, got["state"].(string)
}

// callback3249Get opens the platform's callback as the browser is sent to it.
func callback3249Get(t *testing.T, c *client, q url.Values) (int, string) {
	t.Helper()
	hc := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(c.base + callback3249 + "?" + q.Encode()) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("the callback: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// --- the MCP server over Keycloak ---

// ca3249 is the certificate of the dev stack's TLS terminator (dev/start.sh).
func ca3249(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../dev/.tls/api-test.crt")
	if err != nil {
		t.Fatalf("the dev stack's certificate (make dev writes it): %v", err)
	}
	return string(raw)
}

// caOf3249 is an httptest server's certificate as PEM.
func caOf3249(srv *httptest.Server) string {
	return "-----BEGIN CERTIFICATE-----\n" +
		base64.StdEncoding.EncodeToString(srv.Certificate().Raw) + "\n-----END CERTIFICATE-----\n"
}

// trusting3249 is a transport that trusts the certificates in ca.
func trusting3249(t *testing.T, ca string) *http.Transport {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(ca)) {
		t.Fatal("no certificate to trust")
	}
	return &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
}

// tools3249 is an MCP server with one tool, answering whoami with who the
// caller's token belongs to.
func tools3249(who func(*http.Request) string) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		s := mcp.NewServer(&mcp.Implementation{Name: "acceptance-3249", Version: "1"}, nil)
		caller := who(r)
		mcp.AddTool(s, &mcp.Tool{Name: "whoami", Description: "Says who is signed in."},
			func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"caller":"` + caller + `"}`}}}, nil, nil
			})
		return s
	}, &mcp.StreamableHTTPOptions{Stateless: true})
}

// overKeycloak3249 serves an MCP endpoint whose authorization server is the
// realm at Keycloak, and returns its address and the certificates a caller
// trusts for both.
func overKeycloak3249(t *testing.T) (endpoint, ca string) {
	t.Helper()
	issuer := keycloakTLS3249 + "/realms/" + realm3249
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	endpoint = srv.URL + "/mcp"
	hc := &http.Client{Timeout: 10 * time.Second, Transport: trusting3249(t, ca3249(t))}
	// A token is good when Keycloak answers its userinfo with a person.
	person := func(r *http.Request) string {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, issuer+"/protocol/openid-connect/userinfo", http.NoBody)
		if err != nil {
			return ""
		}
		req.Header.Set("Authorization", r.Header.Get("Authorization"))
		res, err := hc.Do(req)
		if err != nil {
			return ""
		}
		defer func() { _ = res.Body.Close() }()
		var out struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out.Email
	}
	tools := tools3249(person)
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if person(r) == "" {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+srv.URL+`/.well-known/oauth-protected-resource/mcp", scope="openid email"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tools.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON3249(w, http.StatusOK, map[string]any{"resource": endpoint, "authorization_servers": []string{issuer}, "scopes_supported": []string{"openid", "email"}})
	})
	return endpoint, caOf3249(srv) + ca3249(t)
}

func writeJSON3249(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// letAnyoneRegister3249 has the realm accept a registration from the dev
// stack: Keycloak refuses every anonymous one until an operator names the hosts
// it trusts.
func letAnyoneRegister3249(t *testing.T) string {
	t.Helper()
	token := kcAdminToken2061(t)
	const policies = "/components?type=org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy"
	_, raw := kcAdmin2061(t, token, http.MethodGet, policies, nil)
	var found []map[string]any
	if err := json.Unmarshal(raw, &found); err != nil {
		t.Fatalf("Keycloak's registration policies: %v %s", err, raw)
	}
	for _, p := range found {
		if p["providerId"] != "trusted-hosts" || p["subType"] != "anonymous" {
			continue
		}
		p["config"] = map[string]any{
			"trusted-hosts": []string{"localhost", "127.0.0.1"},
			"host-sending-registration-request-must-match": []string{"false"},
			"client-uris-must-match":                       []string{"true"},
		}
		if status, out := kcAdmin2061(t, token, http.MethodPut, "/components/"+p["id"].(string), p); status != http.StatusNoContent {
			t.Fatalf("trusting the dev stack's hosts answered %d: %s", status, out)
		}
		return token
	}
	t.Fatalf("the realm has no trusted-hosts policy: %s", raw)
	return ""
}

// clientAt3249 reports whether Keycloak holds the client.
func clientAt3249(t *testing.T, token, id string) bool {
	t.Helper()
	_, raw := kcAdmin2061(t, token, http.MethodGet, "/clients?clientId="+url.QueryEscape(id), nil)
	var found []map[string]any
	if err := json.Unmarshal(raw, &found); err != nil {
		t.Fatalf("Keycloak's clients: %v %s", err, raw)
	}
	return len(found) == 1
}

var form3249 = regexp.MustCompile(`<form[^>]*action="([^"]+)"`)

// signInAtKeycloak3249 opens the authorization address in a fresh browser,
// signs in and agrees to what the client asks for, and returns the query the
// browser is sent back to the platform with.
func signInAtKeycloak3249(t *testing.T, auth *url.URL, ca string) url.Values {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Jar: jar, Timeout: 30 * time.Second, Transport: trusting3249(t, ca), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(auth.String()) // #nosec G704 -- the dev stack's identity provider
	for range 6 {
		if err != nil {
			t.Fatalf("signing in at Keycloak: %v", err)
		}
		page, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if next := res.Header.Get("Location"); next != "" {
			to, perr := res.Request.URL.Parse(next)
			if perr != nil {
				t.Fatal(perr)
			}
			if to.Path == callback3249 {
				return to.Query()
			}
			res, err = hc.Get(to.String()) // #nosec G704 -- the dev stack's identity provider
			continue
		}
		m := form3249.FindSubmatch(page)
		if m == nil {
			t.Fatalf("Keycloak answered %d with no form: %.400s", res.StatusCode, page)
		}
		to, perr := res.Request.URL.Parse(html.UnescapeString(string(m[1])))
		if perr != nil {
			t.Fatal(perr)
		}
		form := url.Values{"username": {person3249}, "password": {personPass3249}}
		if strings.Contains(string(page), "kc-oauth") || strings.Contains(to.String(), "consent") {
			form = url.Values{"accept": {"Yes"}}
			if code := regexp.MustCompile(`name="code" value="([^"]+)"`).FindSubmatch(page); code != nil {
				form.Set("code", string(code[1]))
			}
		}
		res, err = hc.PostForm(to.String(), form) // #nosec G704 -- the dev stack's identity provider
	}
	t.Fatal("Keycloak never sent the browser back")
	return nil
}

// TestIssue3249_AServerThatRegistersClientsIsConnectedWithItsAddress is the
// ticket's first, second and fourth criteria over a real registration.
func TestIssue3249_AServerThatRegistersClientsIsConnectedWithItsAddress(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	token := letAnyoneRegister3249(t)
	endpoint, ca := overKeycloak3249(t)
	name := "acc3249-" + unique1579()
	remove3249(t, c, name)

	status, saved := save3249(t, c, name, config3249(name, endpoint, ca))
	if status != http.StatusOK {
		t.Fatalf("saving with the address alone answered %d: %v", status, saved)
	}
	before, reg := registration3249Of(t, c, name)
	issuer := keycloakTLS3249 + "/realms/" + realm3249
	clientID, _ := reg["client_id"].(string)
	if reg["method"] != "registered" || reg["issuer"] != issuer || reg["registered_by"] != "admin@example.com" || clientID == "" {
		t.Fatalf("the status does not say how the client came to be: %v", reg)
	}
	if at, err := time.Parse(time.RFC3339, fmt.Sprint(reg["registered_at"])); err != nil || at.IsZero() {
		t.Errorf("registered_at = %v, not a time", reg["registered_at"])
	}
	if before["token_acquired"] == true {
		t.Errorf("a connection nobody signed in to holds a token: %v", before)
	}
	if !clientAt3249(t, token, clientID) {
		t.Errorf("Keycloak holds no client %s", clientID)
	}

	auth, _ := start3249(t, c, name)
	for key, want := range map[string]string{"client_id": clientID, "resource": endpoint, "code_challenge_method": "S256", "scope": "openid email"} {
		if got := auth.Query().Get(key); got != want {
			t.Errorf("the sign-in asks for %s=%q, want %q", key, got, want)
		}
	}
	if code, page := callback3249Get(t, c, signInAtKeycloak3249(t, auth, ca)); code != http.StatusFound {
		t.Fatalf("the callback answered %d: %s", code, page)
	}
	pollUntil(t, "the connection's tool", wait3249, func() (bool, string) {
		res, text, err := connect(t).callRaw(name+"__whoami", map[string]any{"purpose": "Acceptance 3249: the registered client's tools answer"})
		if err != nil {
			return false, err.Error()
		}
		return !res.IsError && strings.Contains(text, person3249), text
	})

	// Saved again as the editor sends it: what was read, secrets redacted.
	_, read := c.rest(http.MethodGet, path3249(name), http.NoBody)
	again, _ := read["config"].(map[string]any)
	if status, got := save3249(t, c, name, again); status != http.StatusOK {
		t.Fatalf("saving again answered %d: %v", status, got)
	}
	after, reg := registration3249Of(t, c, name)
	if reg["client_id"] != clientID || after["token_acquired"] != true {
		t.Errorf("saving again registered a second client or lost the sign-in: %v %v", reg, after)
	}

	if status, got := c.rest(http.MethodPost, oauth3249(name, "register-oauth"), http.NoBody); status != http.StatusOK {
		t.Fatalf("Register again answered %d: %v", status, got)
	}
	renewed, reg := registration3249Of(t, c, name)
	if next, _ := reg["client_id"].(string); next == "" || next == clientID {
		t.Errorf("Register again kept the client %s: %v", clientID, reg)
	}
	if renewed["token_acquired"] == true {
		t.Errorf("the old sign-in outlived its client: %v", renewed)
	}
	if clientAt3249(t, token, clientID) {
		t.Errorf("Keycloak still holds the client the platform forgot")
	}
}

// --- the server written for what Keycloak never does ---

// standIn3249 is an MCP server and its own authorization server on one
// address. edit changes a document before it is served ("resource", "server"
// or "client", the registration's answer), so each criterion states only what
// is wrong with it.
type standIn3249 struct {
	srv    *httptest.Server
	secret string // the client secret it issues
	regTok string // the registration access token it issues
	edit   func(doc string, m map[string]any)

	mu         sync.Mutex
	registered int
	deleted    []string
	requests   []map[string]any
	forms      []url.Values
	refuse     bool // the token endpoint answers invalid_client, repeating the secret
}

func newStandIn3249(t *testing.T, edit func(doc string, m map[string]any)) *standIn3249 {
	t.Helper()
	// A core every escaping leaves whole, then characters each writes its own
	// way.
	s := &standIn3249{secret: "cs3249x" + unique1579() + tail3249, regTok: "rat3249x" + unique1579() + tail3249, edit: edit}
	mux := http.NewServeMux()
	s.srv = httptest.NewTLSServer(mux)
	t.Cleanup(s.srv.Close)
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at-3249" {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.srv.URL+`/.well-known/oauth-protected-resource/mcp"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tools3249(func(*http.Request) string { return "stand-in" }).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		s.serve(w, http.StatusOK, "resource", map[string]any{"resource": s.srv.URL + "/mcp", "authorization_servers": []string{s.srv.URL}, "scopes_supported": []string{"read"}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		s.serve(w, http.StatusOK, "server", map[string]any{
			"issuer": s.srv.URL, "authorization_endpoint": s.srv.URL + "/authorize", "token_endpoint": s.srv.URL + "/token",
			"registration_endpoint": s.srv.URL + "/register", "response_types_supported": []string{"code"},
			"code_challenge_methods_supported": []string{"S256"}, "authorization_response_iss_parameter_supported": true,
		})
	})
	mux.HandleFunc("POST /register", s.register)
	mux.HandleFunc("DELETE /register/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+s.regTok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		s.deleted = append(s.deleted, r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /token", s.token)
	return s
}

func (s *standIn3249) serve(w http.ResponseWriter, status int, doc string, m map[string]any) {
	if s.edit != nil {
		s.edit(doc, m)
	}
	writeJSON3249(w, status, m)
}

func (s *standIn3249) register(w http.ResponseWriter, r *http.Request) {
	var asked map[string]any
	_ = json.NewDecoder(r.Body).Decode(&asked)
	s.mu.Lock()
	s.registered++
	s.requests = append(s.requests, asked)
	id := fmt.Sprintf("client-%d", s.registered)
	s.mu.Unlock()
	s.serve(w, http.StatusCreated, "client", map[string]any{
		"client_id": id, "client_secret": s.secret, "client_secret_expires_at": 0, "token_endpoint_auth_method": "client_secret_post",
		"registration_access_token": s.regTok, "registration_client_uri": s.srv.URL + "/register/" + id,
		"redirect_uris": asked["redirect_uris"],
	})
}

func (s *standIn3249) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.mu.Lock()
	s.forms = append(s.forms, r.PostForm)
	refuse := s.refuse
	s.mu.Unlock()
	if refuse {
		writeJSON3249(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "no client with secret " + s.secret + " and token " + s.regTok})
		return
	}
	writeJSON3249(w, http.StatusOK, map[string]any{"access_token": "at-3249", "refresh_token": "rt-3249", "expires_in": 3600, "token_type": "Bearer"})
}

func (s *standIn3249) refuseClient(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = on
}

func (s *standIn3249) counts() (registered int, deleted []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registered, slices.Clone(s.deleted)
}

func (s *standIn3249) config(name string) map[string]any {
	return config3249(name, s.srv.URL+"/mcp", caOf3249(s.srv))
}

// connect3249 saves the connection and signs in to it.
func (s *standIn3249) connect(t *testing.T, c *client, name string) {
	t.Helper()
	if status, got := save3249(t, c, name, s.config(name)); status != http.StatusOK {
		t.Fatalf("saving answered %d: %v", status, got)
	}
	_, state := start3249(t, c, name)
	if code, page := callback3249Get(t, c, url.Values{"code": {"code-3249"}, "state": {state}, "iss": {s.srv.URL}}); code != http.StatusFound {
		t.Fatalf("the callback answered %d: %s", code, page)
	}
}

func TestIssue3249_AServerThatRegistersNobodyAsksForAClient(t *testing.T) {
	c := connect(t)
	s := newStandIn3249(t, func(doc string, m map[string]any) {
		if doc == "server" {
			delete(m, "registration_endpoint")
		}
	})
	name := "acc3249none-" + unique1579()
	remove3249(t, c, name)
	status, got := save3249(t, c, name, s.config(name))
	detail, _ := got["detail"].(string)
	if status != http.StatusBadRequest || !strings.HasSuffix(fmt.Sprint(got["type"]), "registration-not-offered") || !strings.Contains(detail, "set Client registration to Manual") {
		t.Errorf("a server that registers nobody answered %d %q", status, detail)
	}
	if code, _ := c.rest(http.MethodGet, path3249(name), http.NoBody); code != http.StatusNotFound {
		t.Errorf("the refused connection was saved: %d", code)
	}

	// The same server with a client an administrator registered works as
	// before: every address and the client typed, no resource parameter added.
	typed := map[string]any{
		"endpoint": s.srv.URL + "/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "connection_name": name,
		"oauth_authorization_url": s.srv.URL + "/authorize", "oauth_token_url": s.srv.URL + "/token",
		"oauth_client_id": "typed-3249", "oauth_client_secret": "typed-secret-3249", "oauth_endpoint_auth_style": "params",
		"tls_ca_bundle_pem": caOf3249(s.srv),
	}
	if status, got := save3249(t, c, name, typed); status != http.StatusOK {
		t.Fatalf("a typed client answered %d: %v", status, got)
	}
	auth, state := start3249(t, c, name)
	if q := auth.Query(); q.Get("client_id") != "typed-3249" || q.Has("resource") {
		t.Errorf("a typed client's sign-in changed: %s", auth)
	}
	if code, page := callback3249Get(t, c, url.Values{"code": {"c"}, "state": {state}}); code != http.StatusFound {
		t.Fatalf("a typed client's callback answered %d: %s", code, page)
	}
	if form := s.forms[len(s.forms)-1]; form.Get("client_secret") != "typed-secret-3249" || form.Get("client_id") != "typed-3249" {
		t.Errorf("the typed client was not the one that signed in: %v", form)
	}
	if _, reg := registration3249Of(t, c, name); reg != nil {
		t.Errorf("a typed client reads as registered: %v", reg)
	}
}

// Each of these is refused before anything is registered or saved.
func TestIssue3249_DetailsThatCannotBeTrustedAreRefused(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	reached := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	t.Cleanup(reached.Close)
	for label, edit := range map[string]func(string, map[string]any){
		"another resource":            on3249("resource", "resource", "https://mcp.example.com/mcp"),
		"an http sign-in service":     on3249("resource", "authorization_servers", []string{"http://127.0.0.1:9090/realms/mcp-platform"}),
		"another issuer":              on3249("server", "issuer", "https://login.example.net"),
		"the issuer with a slash":     func(doc string, m map[string]any) { suffix3249(doc, "server", m, "issuer", "/") },
		"no PKCE":                     on3249("server", "code_challenge_methods_supported", []string{"plain"}),
		"PKCE not said":               func(doc string, m map[string]any) { drop3249(doc, "server", m, "code_challenge_methods_supported") },
		"an http token address":       on3249("server", "token_endpoint", "http://login.example.com/token"),
		"an http registration":        on3249("server", "registration_endpoint", "http://login.example.com/register"),
		"an http authorization":       on3249("server", "authorization_endpoint", "http://login.example.com/authorize"),
		"a script authorization":      on3249("server", "authorization_endpoint", "javascript:alert(1)"),
		"an internal token address":   on3249("server", "token_endpoint", "https://10.20.30.40/token"),
		"an internal registration":    on3249("server", "registration_endpoint", "https://192.168.7.7/register"),
		"cloud metadata":              on3249("server", "registration_endpoint", "https://169.254.169.254/register"),
		"a shared address":            on3249("server", "registration_endpoint", "https://100.64.0.9/register"),
		"a range the operator denies": on3249("server", "registration_endpoint", "https://203.0.113.9/register"),
		"an internal sign-in service": on3249("resource", "authorization_servers", []string{"https://10.20.30.40"}),
		"a client named as a secret":  on3249("client", "client_id", "{{secret:prod_db}}"),
		"a secret named as a secret":  on3249("client", "client_secret", "{{secret:prod_db}}"),
	} {
		t.Run(label, func(t *testing.T) {
			s := newStandIn3249(t, edit)
			name := "acc3249bad-" + unique1579()
			remove3249(t, c, name)
			status, got := save3249(t, c, name, s.config(name))
			if status != http.StatusBadRequest {
				t.Fatalf("answered %d: %v", status, got)
			}
			detail, _ := got["detail"].(string)
			for _, leak := range []string{s.secret, s.regTok, "203.0.113.0/24", "javascript"} {
				if strings.Contains(detail, leak) {
					t.Errorf("the refusal repeats %q: %s", leak, detail)
				}
			}
			if code, _ := c.rest(http.MethodGet, path3249(name), http.NoBody); code != http.StatusNotFound {
				t.Errorf("the refused connection was saved: %d", code)
			}
			// Only an answer that is itself wrong comes after a registration,
			// and that client is deleted again.
			registered, deleted := s.counts()
			if registered != len(deleted) {
				t.Errorf("%d clients registered, %d deleted", registered, len(deleted))
			}
		})
	}
}

func on3249(doc, key string, value any) func(string, map[string]any) {
	return func(d string, m map[string]any) {
		if d == doc {
			m[key] = value
		}
	}
}

func suffix3249(d, doc string, m map[string]any, key, suffix string) {
	if d == doc {
		m[key] = m[key].(string) + suffix
	}
}

func drop3249(d, doc string, m map[string]any, key string) {
	if d == doc {
		delete(m, key)
	}
}

// A redirect is checked as the first address is: one into the network is not
// followed.
func TestIssue3249_ARedirectIntoTheNetworkIsNotFollowed(t *testing.T) {
	c := connect(t)
	for _, to := range []string{"https://10.20.30.40/meta", "https://169.254.169.254/latest", "http://127.0.0.1:9090/realms/mcp-platform/.well-known/openid-configuration"} {
		var srv *httptest.Server
		mux := http.NewServeMux()
		mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
		mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) })
		srv = httptest.NewTLSServer(mux)
		t.Cleanup(srv.Close)
		name := "acc3249hop-" + unique1579()
		remove3249(t, c, name)
		if status, got := save3249(t, c, name, config3249(name, srv.URL+"/mcp", caOf3249(srv))); status != http.StatusBadRequest {
			t.Errorf("a redirect to %s answered %d: %v", to, status, got)
		}
	}
}

func TestIssue3249_BothFormsRegisterAndNothingTheCallerSendsIsBelieved(t *testing.T) {
	c := connect(t)
	forged := map[string]any{"method": "registered", "issuer": "https://evil.example", "endpoint": "https://evil.example/mcp", "registered_by": "nobody@example.com"}
	for label, shape := range map[string]func(map[string]any){
		"top level": func(m map[string]any) {},
		"nested": func(m map[string]any) {
			delete(m, "oauth_registration")
			delete(m, "oauth_grant")
			m["oauth"] = map[string]any{"grant": "authorization_code", "registration": registration3249, "client_id": "forged", "token_url": "https://evil.example/token"}
		},
		"forged": func(m map[string]any) {
			m["oauth_registration_details"] = forged
			m["oauth_client_id"], m["oauth_client_secret"] = "forged", "forged-secret"
			m["oauth_token_url"], m["oauth_registration_access_token"] = "https://evil.example/token", "forged-token"
		},
	} {
		t.Run(label, func(t *testing.T) {
			s := newStandIn3249(t, nil)
			name := "acc3249form-" + unique1579()
			remove3249(t, c, name)
			config := s.config(name)
			shape(config)
			if status, got := save3249(t, c, name, config); status != http.StatusOK {
				t.Fatalf("answered %d: %v", status, got)
			}
			if _, reg := registration3249Of(t, c, name); reg["client_id"] != "client-1" || reg["issuer"] != s.srv.URL || reg["registered_by"] != "admin@example.com" {
				t.Errorf("the registration is not the server's: %v", reg)
			}
			asked := s.requests[0]
			if uris := fmt.Sprint(asked["redirect_uris"]); !strings.Contains(uris, callback3249) || asked["client_name"] == "" {
				t.Errorf("the platform registered as %v", asked)
			}
		})
	}
	t.Run("a boolean", func(t *testing.T) {
		s := newStandIn3249(t, nil)
		name := "acc3249bool-" + unique1579()
		remove3249(t, c, name)
		config := s.config(name)
		config["oauth_registration"] = true
		if status, got := save3249(t, c, name, config); status != http.StatusBadRequest {
			t.Errorf("a boolean answered %d: %v", status, got)
		}
		if n, _ := s.counts(); n != 0 {
			t.Errorf("a refused save registered %d clients", n)
		}
	})
}

// A new address is a new server: the client registered with the old one is
// never sent to it, and is deleted where it was made.
func TestIssue3249_AnotherAddressIsAnotherClient(t *testing.T) {
	c := connect(t)
	first, second := newStandIn3249(t, nil), newStandIn3249(t, nil)
	name := "acc3249move-" + unique1579()
	remove3249(t, c, name)
	first.connect(t, c, name)
	config := second.config(name)
	config["oauth_client_secret"], config["oauth_registration_access_token"] = "[REDACTED]", "[REDACTED]"
	if status, got := save3249(t, c, name, config); status != http.StatusOK {
		t.Fatalf("moving the connection answered %d: %v", status, got)
	}
	status, reg := registration3249Of(t, c, name)
	if reg["issuer"] != second.srv.URL || status["token_acquired"] == true {
		t.Errorf("the connection kept the old server's sign-in: %v", status)
	}
	if _, deleted := first.counts(); !slices.Contains(deleted, "client-1") {
		t.Errorf("the old client was left behind: %v", deleted)
	}
	for _, form := range second.forms {
		if strings.Contains(form.Encode(), url.QueryEscape(first.secret)) {
			t.Error("the first server's secret reached the second")
		}
	}
	// To a client of the administrator's own, the registered secret is not
	// carried under the placeholder.
	typed := map[string]any{
		"endpoint": second.srv.URL + "/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "connection_name": name,
		"oauth_authorization_url": "https://login.example.com/authorize", "oauth_token_url": "https://login.example.com/token",
		"oauth_client_id": "typed", "oauth_client_secret": "[REDACTED]",
	}
	if status, got := save3249(t, c, name, typed); status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(got["detail"]), "oauth_client_secret") {
		t.Errorf("the registered secret was handed to another address: %d %v", status, got)
	}
}

// The callback finishes only the sign-in it started, with the service it
// started it at (RFC 9207).
func TestIssue3249_ACallbackFromAnotherServiceIsRefused(t *testing.T) {
	c := connect(t)
	s := newStandIn3249(t, nil)
	name := "acc3249iss-" + unique1579()
	remove3249(t, c, name)
	if status, got := save3249(t, c, name, s.config(name)); status != http.StatusOK {
		t.Fatalf("saving answered %d: %v", status, got)
	}
	for label, q := range map[string]url.Values{
		"another service":  {"code": {"c"}, "iss": {"https://login.example.net"}},
		"no service named": {"code": {"c"}},
		"an error from another service": {
			"error": {"access_denied"}, "error_description": {"planted-3249"}, "iss": {"https://login.example.net"},
		},
	} {
		_, state := start3249(t, c, name)
		q.Set("state", state)
		code, page := callback3249Get(t, c, q)
		if code != http.StatusBadRequest || strings.Contains(page, "planted-3249") {
			t.Errorf("%s: answered %d: %s", label, code, page)
		}
	}
	if len(s.forms) != 0 {
		t.Errorf("a refused callback reached the token endpoint: %v", s.forms)
	}
}

func TestIssue3249_OnlyAnAdministratorRegisters(t *testing.T) {
	admin, analyst := connect(t), connectAs(t, analystKey1892)
	s := newStandIn3249(t, nil)
	name := "acc3249who-" + unique1579()
	remove3249(t, admin, name)
	if status, _ := save3249(t, analyst, name, s.config(name)); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a save by an analyst answered %d", status)
	}
	if status, got := save3249(t, admin, name, s.config(name)); status != http.StatusOK {
		t.Fatalf("the administrator's save answered %d: %v", status, got)
	}
	if status, _ := analyst.rest(http.MethodPost, oauth3249(name, "register-oauth"), http.NoBody); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("Register again by an analyst answered %d", status)
	}
	if n, _ := s.counts(); n != 1 {
		t.Errorf("%d clients were registered, want the administrator's one", n)
	}
}

// The dev stack is served over http, so the platform's own metadata document,
// which must be an https address, is not offered and is not used.
func TestIssue3249_TheMetadataDocumentIsServedOnlyOverHTTPS(t *testing.T) {
	c := connect(t)
	if status, got := c.rest(http.MethodGet, "/oauth/client-metadata.json", http.NoBody); status != http.StatusNotFound {
		t.Errorf("the metadata document of an http deployment answered %d: %v", status, got)
	}
}

// --- where the two secrets are ---

// spellings3249 is value as each sink could write it.
func spellings3249(value string) map[string]string {
	quoted, _ := json.Marshal(value)
	unescaped := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(quoted[1 : len(quoted)-1]))
	return map[string]string{
		"as written": value, "as written, up to its escapes": strings.TrimSuffix(value, tail3249), "base64": base64.StdEncoding.EncodeToString([]byte(value)), "base64url": base64.RawURLEncoding.EncodeToString([]byte(value)),
		"hex": hex.EncodeToString([]byte(value)), "query escaped": url.QueryEscape(value), "path escaped": url.PathEscape(value),
		"JSON": string(quoted[1 : len(quoted)-1]), "JSON, unescaped HTML": unescaped, "HTML": html.EscapeString(value),
		"sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(value))),
	}
}

// raw3249 is a route's answer as bytes.
func raw3249(t *testing.T, c *client, method, path string, body io.Reader) string {
	t.Helper()
	req, err := http.NewRequestWithContext(c.ctx, method, c.base+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return string(raw)
}

func TestIssue3249_TheClientSecretAndTheRegistrationTokenAreNowhere(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	s := newStandIn3249(t, nil)
	name := "acc3249sink-" + unique1579()
	remove3249(t, c, name)
	sinks := map[string]string{}

	sinks["the answer to the save"] = raw3249(t, c, http.MethodPut, path3249(name), jsonBody(t, map[string]any{"config": s.config(name)}))
	s.connect(t, c, name)
	_, read := c.rest(http.MethodGet, path3249(name), http.NoBody)
	config, _ := read["config"].(map[string]any)
	for _, key := range []string{"oauth_client_secret", "oauth_registration_access_token"} {
		if config[key] != "[REDACTED]" {
			t.Errorf("%s reads as %v", key, config[key])
		}
	}
	// The sign-in service forgets the client and repeats both secrets as it
	// says so: at a refresh, at a sign-in, and at a registration.
	s.refuseClient(true)
	sinks["a refused refresh"] = raw3249(t, c, http.MethodPost, oauth3249(name, "reacquire-oauth"), http.NoBody)
	_, state := start3249(t, c, name)
	_, sinks["a refused sign-in"] = callback3249Get(t, c, url.Values{"code": {"c"}, "state": {state}, "iss": {s.srv.URL}})
	if _, reg := registration3249Of(t, c, name); reg["needs_registration"] != true {
		t.Errorf("a forgotten client does not read as needing a new registration: %v", reg)
	}
	s.refuseClient(false)
	broken := newStandIn3249(t, func(doc string, m map[string]any) {
		if doc == "client" {
			for k := range m {
				delete(m, k)
			}
			m["error"], m["error_description"] = "invalid_client_metadata", "no "+s.secret+" "+s.regTok
		}
	})
	sinks["a refused registration"] = raw3249(t, c, http.MethodPut, path3249(name+"b"), jsonBody(t, map[string]any{"config": broken.config(name + "b")}))
	sinks["Register again"] = raw3249(t, c, http.MethodPost, oauth3249(name, "register-oauth"), http.NoBody)

	for label, path := range map[string]string{
		"the connection":     path3249(name),
		"every connection":   "/api/v1/admin/connection-instances",
		"effective":          "/api/v1/admin/connection-instances/effective",
		"the OAuth status":   oauth3249(name, "oauth-status"),
		"the sign-in events": oauth3249(name, "auth-events"),
		"the OAuth health":   "/api/v1/admin/connections/oauth-health",
		"the config export":  "/api/v1/admin/config/export",
		"the Change Log":     "/api/v1/admin/config/changelog",
		"the audit log":      "/api/v1/admin/audit/events?per_page=200",
		"notifications":      "/api/v1/admin/notifications?per_page=200",
	} {
		sinks[label] = raw3249(t, c, http.MethodGet, path, http.NoBody)
	}
	_, text, _ := c.callRaw("list_connections", nil)
	sinks["list_connections"] = text
	for _, port := range []string{"9464", "9465"} {
		if res, err := http.Get("http://127.0.0.1:" + port + "/metrics"); err == nil { //nolint:noctx // a test scrape
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			sinks["metrics on "+port] = string(raw)
		}
	}
	for _, file := range stderrLogFiles(t) {
		if raw, err := os.ReadFile(file); err == nil { // #nosec G304 -- the dev stack's own log files
			sinks["the log "+file] = string(raw)
		}
	}
	db := platformDB2402(t)
	for table, q := range map[string]string{
		"connection_instances":    `SELECT coalesce(string_agg(x::text, E'\n'), '') FROM connection_instances x`,
		"connection_auth_events":  `SELECT coalesce(string_agg(x::text, E'\n'), '') FROM connection_auth_events x`,
		"connection_oauth_tokens": `SELECT coalesce(string_agg(x::text, E'\n'), '') FROM connection_oauth_tokens x`,
		"oauth_pkce_states":       `SELECT coalesce(string_agg(x::text, E'\n'), '') FROM oauth_pkce_states x`,
		"audit_logs":              `SELECT coalesce(string_agg(x::text, E'\n'), '') FROM audit_logs x WHERE x.timestamp > now() - interval '15 minutes'`,
	} {
		var rows string
		if err := db.QueryRowContext(t.Context(), q).Scan(&rows); err != nil {
			t.Fatalf("reading %s: %v", table, err)
		}
		sinks["table "+table] = rows
	}
	if !strings.Contains(sinks["table connection_instances"], name) || !strings.Contains(sinks["the connection"], name) {
		t.Fatal("the search did not read the connection it is about")
	}
	for what, secret := range map[string]string{"the client secret": s.secret, "the registration access token": s.regTok} {
		for spelling, form := range spellings3249(secret) {
			for sink, held := range sinks {
				if strings.Contains(held, form) {
					t.Errorf("%s holds %s (%s)", sink, what, spelling)
				}
			}
		}
	}
}
