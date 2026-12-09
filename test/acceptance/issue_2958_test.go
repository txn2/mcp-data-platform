//go:build integration

package acceptance

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Issue #2958: an administrator registers, rotates and revokes the OAuth
// clients that sign people in. Two processes of this tree's binary share one
// database, as replicas do, with the dev stack's Keycloak as the identity
// provider and a client of their own in the configuration; dynamic client
// registration is off. A client is registered on one and signs a person in
// through the other.
//
// Wire forms: the admin routes take a JSON object whose name is a string and
// redirect_uris a list of strings; /oauth/register takes a JSON object and
// /oauth/token a form body, sent with the client's credentials in the form and
// in a Basic header. api_invoke_endpoint's body is an object and a string of
// JSON. No parameter touched admits another form.

const (
	acc2958Key     = "acceptance-2958-key"
	acc2958Analyst = "acceptance-2958-analyst"
	route2958      = "/api/v1/admin/oauth-clients"
)

const config2958 = `
server:
  name: acceptance-2958
  transport: http
  address: "{{ADDR}}"
auth:
  oidc:
    enabled: true
    issuer: "{{KEYCLOAK}}/realms/mcp-platform"
    client_id: "mcp-data-platform-portal"
    audience: "mcp-data-platform-portal"
    role_claim_path: "realm_access.roles"
    role_prefix: "dp_"
  api_keys:
    enabled: true
    keys:
      - {key: "` + acc2958Key + `", name: "admin", email: "admin-2958@example.com", roles: ["admin"]}
      - {key: "` + acc2958Analyst + `", name: "analyst", email: "analyst-2958@example.com", roles: ["analyst"]}
oauth:
  enabled: true
  issuer: "http://{{ISSUER}}"
  signing_key: "{{SIGNKEY}}"
  clients:
    - id: "from-the-file"
      secret: "file-secret-2958"
      redirect_uris: ["https://file.example.com/callback"]
  upstream:
    issuer: "{{KEYCLOAK}}/realms/mcp-platform"
    client_id: "{{CLIENT}}"
    client_secret: "{{SECRET}}"
    redirect_uri: "http://{{ISSUER}}/oauth/callback"
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools: {allow: ["*"]}
    connections: {allow: ["*"]}
  analyst:
    display_name: "Analyst"
    roles: ["analyst", "dp_analyst"]
    tools: {allow: ["*"]}
    connections: {allow: ["*"]}
sessions:
  store: database
database:
  dsn: "{{DSN}}"
scripts:
  worker:
    enabled: false
notifications:
  enabled: false
thumbnails:
  enabled: false
`

// pair2958 is two replicas on one database.
type pair2958 struct {
	a, b *platformProcess
	db   string
}

func start2958(t *testing.T) *pair2958 {
	t.Helper()
	stamp := strings.ToLower(unique1579())
	p := &pair2958{db: "acc2958_" + stamp}
	addrA, addrB := freeAddress(t), freeAddress(t)
	upstream, secret := "acc-2958-upstream-"+stamp, "acc2958-"+stamp
	if status, out := kcAdmin2061(t, kcAdminToken2061(t), http.MethodPost, "/clients", map[string]any{
		"clientId": upstream, "secret": secret, "publicClient": false, "protocol": "openid-connect",
		"standardFlowEnabled": true, "redirectUris": []string{"http://" + addrA + "/oauth/callback"},
	}); status != http.StatusCreated {
		t.Fatalf("creating the upstream client in Keycloak: %d %s", status, out)
	}
	t.Cleanup(func() { acc2745DeleteClient(t, upstream) })
	devPSQL(t, "postgres", "CREATE DATABASE "+p.db)
	t.Cleanup(func() { devPSQL(t, "postgres", "DROP DATABASE IF EXISTS "+p.db+" WITH (FORCE)") })
	signKey := make([]byte, 32)
	_, _ = rand.Read(signKey)
	start := func(addr string) *platformProcess {
		config := strings.NewReplacer(
			"{{ADDR}}", addr, "{{ISSUER}}", addrA, "{{KEYCLOAK}}", issue1759KeycloakBase(), "{{SIGNKEY}}", base64.StdEncoding.EncodeToString(signKey),
			"{{CLIENT}}", upstream, "{{SECRET}}", secret,
			"{{DSN}}", fmt.Sprintf("postgres://platform:platform_secret@localhost:%s/%s?sslmode=disable", devPostgresPort(), p.db),
		).Replace(config2958)
		path := filepath.Join(t.TempDir(), strings.ReplaceAll(addr, ":", "_")+".yaml")
		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatalf("writing the config: %v", err)
		}
		proc := &platformProcess{out: &syncBuffer{}, base: "http://" + addr, done: make(chan error, 1)}
		proc.cmd = exec.Command(platformBinary(t), "--config", path, "--transport", "http", "--address", addr) // #nosec G204 -- the binary this suite built
		proc.cmd.Env = append(os.Environ(), "OTEL_METRICS_ADDR="+freeAddress(t))
		proc.cmd.Stdout, proc.cmd.Stderr = proc.out, proc.out
		if err := proc.cmd.Start(); err != nil {
			t.Fatalf("starting the platform: %v", err)
		}
		go func() { proc.done <- proc.cmd.Wait() }()
		t.Cleanup(func() {
			proc.stop(t)
			proc.keepOutput(t, addr)
		})
		proc.serving(t, 3*time.Minute)
		return proc
	}
	p.a, p.b = start(addrA), start(addrB)
	return p
}

// client2958 is a registered client, and the flow that signs a person in
// through it.
type client2958 struct {
	id, secret, redirect string
}

func (p *pair2958) register(t *testing.T, on *platformProcess) client2958 {
	t.Helper()
	c := client2958{redirect: "http://" + freeAddress(t) + "/callback"}
	status, out := restOn2559(t, on.base, acc2958Key, http.MethodPost, route2958, map[string]any{"name": "Acceptance " + unique1579(), "redirect_uris": []string{c.redirect}})
	if status != http.StatusCreated {
		t.Fatalf("registering a client: %d %v", status, out)
	}
	c.id, _ = out["client_id"].(string)
	c.secret, _ = out["client_secret"].(string)
	if c.id == "" || len(c.secret) < 32 {
		t.Fatalf("the registration answered no ID or secret")
	}
	return c
}

// signIn signs a person in through the client and returns the code it is sent.
func (p *pair2958) signIn(t *testing.T, c client2958) (*acc2745Flow, string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	stopAt, _ := url.Parse(c.redirect)
	verifier := make([]byte, 32)
	_, _ = rand.Read(verifier)
	f := &acc2745Flow{
		// Begun on the other replica: the identity provider answers to the first.
		p: &acc2745Platform{platformProcess: p.b}, clientID: c.id, secret: c.secret, redirect: c.redirect,
		verifier: base64.RawURLEncoding.EncodeToString(verifier), state: "st-" + unique1579(),
	}
	f.browser = &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if req.URL.Host == stopAt.Host {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, page := f.signIn(t)
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil || loc.Host != stopAt.Host || loc.Query().Get("code") == "" || loc.Query().Get("state") != f.state {
		t.Fatalf("the sign-in did not reach the client with a code: %d %q %.300s", res.StatusCode, res.Header.Get("Location"), page)
	}
	return f, loc.Query().Get("code")
}

type tokens2958 struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}

// token posts to the token endpoint, the credentials in a Basic header or the
// form.
func token2958(t *testing.T, on *platformProcess, id, secret string, basic bool, form url.Values) (int, tokens2958) {
	t.Helper()
	if !basic {
		form.Set("client_id", id)
		form.Set("client_secret", secret)
	}
	req, _ := http.NewRequest(http.MethodPost, on.base+"/oauth/token", strings.NewReader(form.Encode())) //nolint:noctx // a loopback call
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basic {
		req.SetBasicAuth(id, secret)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("the token endpoint: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	var out tokens2958
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (p *pair2958) exchange(t *testing.T, on *platformProcess, f *acc2745Flow, code string, basic bool) (int, tokens2958) {
	t.Helper()
	return token2958(t, on, f.clientID, f.secret, basic, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {f.redirect}, "code_verifier": {f.verifier},
	})
}

func refresh2958(t *testing.T, on *platformProcess, c client2958, secret, token string) (int, tokens2958) {
	t.Helper()
	return token2958(t, on, c.id, secret, false, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}})
}

// TestIssue2958_AnAdministratorsClientSignsPeopleIn: a client registered on
// one replica signs a person in through the other with no restart, its
// credentials sent either way, and a redirect URI that is not registered
// exactly is refused.
func TestIssue2958_AnAdministratorsClientSignsPeopleIn(t *testing.T) {
	p := start2958(t)
	c := p.register(t, p.a)
	for _, basic := range []bool{false, true} {
		f, code := p.signIn(t, c)
		status, tok := p.exchange(t, p.b, f, code, basic)
		if status != http.StatusOK || tok.Access == "" || tok.Refresh == "" {
			t.Fatalf("basic=%v: the code did not exchange for tokens: %d", basic, status)
		}
		for _, on := range []*platformProcess{p.a, p.b} {
			if got := acc2745Initialize(t, on.base, tok.Access); got != http.StatusOK {
				t.Errorf("basic=%v: %s refused the token: %d", basic, on.base, got)
			}
		}
	}

	sum := sha256.Sum256([]byte("verifier"))
	u, _ := url.Parse(c.redirect)
	for _, uri := range []string{
		c.redirect + "/", c.redirect + "?a=1", "http://" + u.Hostname() + ":1" + u.Path, "http://localhost:" + u.Port() + u.Path, "https://attacker.test/callback",
	} {
		for _, on := range []*platformProcess{p.a, p.b} {
			q := url.Values{
				"response_type": {"code"}, "client_id": {c.id}, "redirect_uri": {uri}, "state": {"x"},
				"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
			}
			res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(on.base + "/oauth/authorize?" + q.Encode()) //nolint:noctx // a loopback call
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusBadRequest || res.Header.Get("Location") != "" {
				t.Errorf("%s is not registered and was not refused: %d %q", uri, res.StatusCode, res.Header.Get("Location"))
			}
		}
	}

	for _, uri := range []string{"https://*.example.com/cb", "http://app.example.com/cb", "javascript:alert(1)", "https://a@b.example.com/", "/cb"} {
		status, out := restOn2559(t, p.a.base, acc2958Key, http.MethodPost, route2958, map[string]any{"name": "x", "redirect_uris": []string{uri}})
		if status != http.StatusBadRequest {
			t.Errorf("registering %s: %d %v", uri, status, out["detail"])
		}
	}
}

// TestIssue2958_ANewSecretAndARevocationTakeEffectAtOnce: after a new secret
// the old one is refused and people stay signed in; after a revocation
// everything the client was given is refused on every replica.
func TestIssue2958_ANewSecretAndARevocationTakeEffectAtOnce(t *testing.T) {
	p := start2958(t)
	c := p.register(t, p.a)
	f, code := p.signIn(t, c)
	status, tok := p.exchange(t, p.a, f, code, false)
	if status != http.StatusOK {
		t.Fatalf("signing in: %d", status)
	}

	status, out := restOn2559(t, p.b.base, acc2958Key, http.MethodPost, route2958+"/"+c.id+"/secret", nil)
	fresh, _ := out["client_secret"].(string)
	if status != http.StatusOK || fresh == "" || fresh == c.secret {
		t.Fatalf("a new secret: %d", status)
	}
	if status, _ := refresh2958(t, p.a, c, c.secret, tok.Refresh); status != http.StatusBadRequest {
		t.Errorf("the old secret still works: %d", status)
	}
	if got := acc2745Initialize(t, p.a.base, tok.Access); got != http.StatusOK {
		t.Errorf("a new secret signed the person out: %d", got)
	}
	status, tok = refresh2958(t, p.a, c, fresh, tok.Refresh)
	if status != http.StatusOK {
		t.Fatalf("the new secret does not work: %d", status)
	}

	// A code still unspent when the client is revoked is worth nothing either.
	c.secret = fresh
	f, code = p.signIn(t, c)
	if status, out := restOn2559(t, p.b.base, acc2958Key, http.MethodDelete, route2958+"/"+c.id, nil); status != http.StatusOK {
		t.Fatalf("revoking: %d %v", status, out)
	}
	for _, on := range []*platformProcess{p.a, p.b} {
		if got := acc2745Initialize(t, on.base, tok.Access); got != http.StatusUnauthorized {
			t.Errorf("%s accepts a revoked client's access token: %d", on.base, got)
		}
		if status, _ := refresh2958(t, on, c, fresh, tok.Refresh); status != http.StatusBadRequest {
			t.Errorf("%s accepts a revoked client's refresh token: %d", on.base, status)
		}
	}
	if status, _ := p.exchange(t, p.a, f, code, false); status != http.StatusBadRequest {
		t.Errorf("a revoked client's code was exchanged: %d", status)
	}
	if status, _ := restOn2559(t, p.a.base, acc2958Key, http.MethodPost, route2958+"/"+c.id+"/secret", nil); status != http.StatusNotFound {
		t.Errorf("a revoked client was given a secret: %d", status)
	}
}

// TestIssue2958_OnlyAdministratorsAndNoSecretIsKept: a person who is not an
// administrator can do none of it; an agent's tool call is never answered with
// a secret; the configuration's client is listed and read-only; a client still
// cannot register itself; and a secret is in no list, log, audit row or other
// table.
func TestIssue2958_OnlyAdministratorsAndNoSecretIsKept(t *testing.T) {
	p := start2958(t)
	c := p.register(t, p.a)
	in := map[string]any{"name": "x", "redirect_uris": []string{"https://x.example.com/cb"}}
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, route2958, nil}, {http.MethodPost, route2958, in}, {http.MethodPut, route2958 + "/" + c.id, in},
		{http.MethodPost, route2958 + "/" + c.id + "/secret", nil}, {http.MethodDelete, route2958 + "/" + c.id, nil},
	} {
		for key, want := range map[string]int{acc2958Analyst: http.StatusForbidden, "nobody": http.StatusUnauthorized} {
			if status, _ := restOn2559(t, p.a.base, key, r.method, r.path, r.body); status != want {
				t.Errorf("%s %s as %s: %d, want %d", r.method, r.path, key, status, want)
			}
		}
	}

	file := route2958 + "/from-the-file"
	for what, status := range map[string]int{
		"edited":             first2958(restOn2559(t, p.a.base, acc2958Key, http.MethodPut, file, in)),
		"given a new secret": first2958(restOn2559(t, p.a.base, acc2958Key, http.MethodPost, file+"/secret", nil)),
		"revoked":            first2958(restOn2559(t, p.a.base, acc2958Key, http.MethodDelete, file, nil)),
	} {
		if status != http.StatusConflict {
			t.Errorf("the configuration's client was %s: %d", what, status)
		}
	}

	status, reg := restOn2559(t, p.a.base, "", http.MethodPost, "/oauth/register", map[string]any{"client_name": "self", "redirect_uris": []string{"https://self.example.com/cb"}})
	if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(reg), "disabled") {
		t.Errorf("a client registered itself: %d %v", status, reg)
	}

	agent := connectAt(t, p.a.base, acc2958Key)
	for _, body := range []any{in, `{"name":"x","redirect_uris":["https://x.example.com/cb"]}`} {
		_, out, _ := agent.callRaw("api_invoke_endpoint", map[string]any{
			"connection": "platform-admin", "method": "POST", "path": route2958, "body": body, "purpose": "Connecting a program to the platform.",
		})
		if !strings.Contains(out, "403") || strings.Contains(out, "client_secret") {
			t.Errorf("an agent registered a client: %s", out)
		}
	}

	_, again := restOn2559(t, p.b.base, acc2958Key, http.MethodPost, route2958+"/"+c.id+"/secret", nil)
	fresh, _ := again["client_secret"].(string)
	_, refused := restOn2559(t, p.b.base, acc2958Key, http.MethodPut, route2958+"/"+c.id, map[string]any{"name": "", "redirect_uris": []string{}})
	_, list := restOn2559(t, p.b.base, acc2958Key, http.MethodGet, route2958, nil)
	if !strings.Contains(fmt.Sprint(list["_raw"]), `"source":"configuration"`) || !strings.Contains(fmt.Sprint(list["_raw"]), c.id) {
		t.Errorf("the list does not hold both clients: %v", list["_raw"])
	}

	// Audit rows are written apart from the request.
	const audited = "SELECT count(*) FROM audit_logs WHERE tool_name IN ('oauth_client_register','oauth_client_new_secret','oauth_client_update')"
	for deadline := time.Now().Add(30 * time.Second); acc2745Count(t, p.db, audited) < "3" && time.Now().Before(deadline); {
		time.Sleep(200 * time.Millisecond)
	}
	if n := acc2745Count(t, p.db, "SELECT count(DISTINCT tool_name) FROM audit_logs WHERE tool_name LIKE 'oauth_client_%'"); n < "3" {
		t.Errorf("%s kinds of change were audited, want at least 3", n)
	}
	dump, err := exec.Command("docker", "exec", "acme-dev-postgres", "pg_dump", "--data-only", "-U", "platform", p.db).CombinedOutput() // #nosec G204 -- the dev stack's own container
	if err != nil {
		t.Fatalf("dumping the database: %v: %.300s", err, dump)
	}
	if !strings.Contains(string(dump), c.id) {
		t.Fatalf("the dump does not hold the client, so it proves nothing")
	}
	sinks := map[string]string{
		"the list": fmt.Sprint(list["_raw"]), "a refusal": fmt.Sprint(refused["_raw"]), "the database": string(dump),
		"the first replica's log": p.a.out.String(), "the second replica's log": p.b.out.String(),
	}
	for _, secret := range []string{c.secret, fresh} {
		if secret == "" {
			t.Fatal("no secret to search for")
		}
		for _, form := range []string{
			secret, base64.StdEncoding.EncodeToString([]byte(secret)), base64.RawURLEncoding.EncodeToString([]byte(secret)), hex.EncodeToString([]byte(secret)), url.QueryEscape(secret),
		} {
			for sink, text := range sinks {
				if strings.Contains(text, form) {
					t.Errorf("a client's secret is in %s", sink)
				}
			}
		}
	}
	if strings.Contains(fmt.Sprint(list["_raw"]), "$2a$") {
		t.Error("the list holds a secret's hash")
	}
}

func first2958(status int, _ map[string]any) int { return status }
