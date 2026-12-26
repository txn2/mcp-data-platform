//go:build integration

package acceptance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2878: an application environment names its own OpenID
// Connect provider, and the people it signs in, who have no platform account,
// open the application's site environments and call its endpoints whose
// auth_mode is application. The provider is the dev Keycloak's partner realm
// (dev/keycloak-partner-realm.json): dana@partner.example (verified) and
// unverified@partner.example, the clients partner-dev and partner-prod for the
// two environments, and partner-front and partner-short, whose access tokens
// name the audience partner-api.
//
// Wire forms: manage_application set_identity_provider takes command,
// application, environment, issuer, client_id and reason as strings, scopes as
// a list of strings, and client_secret as a stored secret's bare name and as
// {{secret:<name>}} (both are sent); identity_providers, sessions,
// end_sessions (session_id a string, and omitted) and remove_identity_provider
// take strings. manage_script handler_set kind=endpoint takes auth_mode
// "application" and token_audiences as a list of strings. The site
// environment's access is sent as a string both through PUT
// /api/v1/portal/sites/{site}/environments/{env} (a JSON object) and through
// manage_site set_environment. The portal's identity routes take a JSON object
// whose client_secret is a stored secret's name. A request to a site is an HTTP
// GET or POST naming the hostname in Host, with and without the session cookie,
// Sec-Fetch-Site and an Authorization bearer token; the sign-in's callback
// takes code and state in its query and the sign-in cookie.

const (
	realm2878          = "partner"
	passPartner2878    = "partner-password"
	emailDana2878      = "dana@partner.example"
	emailUnverif2878   = "unverified@partner.example"
	audience2878       = "partner-api"
	cookieSession2878  = "mcp_app_session"
	cookieBinder2878   = "mcp_app_signin"
	pathStart2878      = "/_auth/app/start"
	pathCallback2878   = "/_auth/app/callback"
	clientSecretDev    = "partner-dev-secret"
	clientSecretProd   = "partner-prod-secret"
	clientSecretFront  = "partner-front-secret"
	clientSecretShort  = "partner-short-secret"
	marker2878         = "partner-release-2878"
	pollTokenFor2878   = 100 * time.Second
	pollTokenEvery2878 = 5 * time.Second
)

func issuer2878() string { return issue1759KeycloakBase() + "/realms/" + realm2878 }

// app2878 is an application whose dev and prod are site environments of one
// site, each signing people in through its own partner client, with an echo
// endpoint whose auth_mode is application.
type app2878 struct {
	name    string
	api     string
	site    *site2604
	admin   *client
	secrets map[string]string // client id -> stored secret name
}

// newApp2878 builds the application. providers names the environments that
// get a provider; access names those opened to the application's people.
func newApp2878(t *testing.T, prefix string, providers, access []string) *app2878 {
	t.Helper()
	admin := connect(t)
	s := newSite2604(t, keyAdmin2604, prefix)
	s.publish(t, s.key, marker2878)
	s.promote(t, "dev", "prod")
	a := &app2878{name: prefix + "app-" + unique1579(), site: s, admin: admin, secrets: map[string]string{}}
	admin.call("manage_application", map[string]any{"command": "create", "name": a.name, "description": "an application with its own identity provider"})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": a.name})
	})
	admin.call("manage_application", map[string]any{"command": "add_environment", "application": a.name, "environment": "dev"})
	a.api = a.name + "-who"
	saveEndpointScript(t, admin, a.api, `def handle(req):
    """Answers who called, as the platform handed them over."""
    return {"json": {"caller": req["caller"]}}
`, `{"params": {}, "caller": None}`)
	addScriptPart2517(t, admin, a.name, a.api)
	bindEndpoint(t, admin, a.api, "", map[string]any{
		"endpoint": a.api, "methods": []string{"GET", "POST"}, "path": "/", "auth_mode": "application",
		"token_audiences": []string{audience2878},
	})
	for _, env := range []string{"dev", "prod"} {
		admin.call("manage_application", map[string]any{"command": "add_part", "application": a.name, "kind": "site", "part_id": s.name + "/" + env, "release_mode": "coupled"})
	}
	// The release lands in dev and the promote moves it to prod: a part added
	// after prod's first pin runs there once a release holds it (#3244).
	admin.call("manage_application", map[string]any{"command": "release", "application": a.name, "note": "acceptance 2878"})
	admin.call("manage_application", map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	for _, env := range providers {
		a.setProvider(t, env)
	}
	for _, env := range access {
		a.openTo(t, env)
	}
	return a
}

// secret2878 stores value as a secret only an application's sign-in may use.
func secret2878(t *testing.T, admin *client, value string) string {
	t.Helper()
	name := "acc2878_" + strings.ToLower(unique1579())
	status := admin.restJSON(http.MethodPut, "/api/v1/admin/secrets/"+name, map[string]any{
		"description": "Acceptance #2878", "value": value, "allow_connections": []string{"application_identity"},
	})
	if status != http.StatusCreated {
		t.Fatalf("storing the client secret answered %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/secrets/"+name, http.NoBody) })
	return name
}

func clientOf2878(env string) (id, secret string) {
	if env == "prod" {
		return "partner-prod", clientSecretProd
	}
	return "partner-dev", clientSecretDev
}

// setProvider names env's provider as an agent: saved in dev, and outside dev
// APPROVAL_REQUIRED, decided by a person in the portal and sent again.
func (a *app2878) setProvider(t *testing.T, env string) map[string]any {
	t.Helper()
	id, value := clientOf2878(env)
	name := secret2878(t, a.admin, value)
	a.secrets[id] = name
	ref := name
	if env != "dev" {
		ref = "{{secret:" + name + "}}"
	}
	args := map[string]any{
		"command": "set_identity_provider", "application": a.name, "environment": env, "issuer": issuer2878(),
		"client_id": id, "client_secret": ref, "scopes": []string{"openid", "email", "profile"}, "reason": "acceptance 2878",
	}
	ok, text := a.admin.callRaw2539("manage_application", args)
	if env == "dev" {
		if !ok {
			t.Fatalf("naming dev's provider was refused: %s", text)
		}
		return decodeText2878(t, text)
	}
	if ok || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("an agent naming %s's provider did not wait on a person: %s", env, text)
	}
	req := requestIn2643(t, text)
	status, got := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/approvals/"+url.PathEscape(req), nil)
	want2559(t, "reading the request", status, http.StatusOK, got)
	if raw, _ := got["_raw"].(string); !strings.Contains(raw, "application_identity") || !strings.Contains(raw, a.name) || strings.Contains(raw, value) {
		t.Errorf("the request does not name the purpose and application, or holds the client secret: %s", raw)
	}
	decideInPortal2643(t, req)
	return decodeText2878(t, a.admin.callText2878("manage_application", args))
}

// openTo opens env to the application's people: dev through the portal's
// environment route, any other through manage_site, decided in the portal
// when it waits on a person.
func (a *app2878) openTo(t *testing.T, env string) {
	t.Helper()
	if env == "dev" {
		got := a.site.setEnv(t, a.site.key, env, map[string]any{"access": "application"})
		if got["status"] != "done" {
			t.Fatalf("opening dev to the application's people: %v", got["_raw"])
		}
		return
	}
	args := map[string]any{"command": "set_environment", "site": a.site.name, "environment": env, "access": "application", "reason": "acceptance 2878"}
	ok, text := a.admin.callRaw2539("manage_site", args)
	if strings.Contains(text, "apr_") {
		decideInPortal2643(t, requestIn2643(t, text))
		ok, text = a.admin.callRaw2539("manage_site", args)
	}
	if !ok || !strings.Contains(text, "application") {
		t.Fatalf("opening %s to the application's people: %s", env, text)
	}
}

func (c *client) callText2878(tool string, args map[string]any) string {
	c.t.Helper()
	ok, text := c.callRaw2539(tool, args)
	if !ok {
		c.t.Fatalf("%s %v was refused: %s", tool, args["command"], text)
	}
	return text
}

func decodeText2878(t *testing.T, text string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("not a JSON object: %v: %s", err, text)
	}
	return out
}

// signIn2878 is one sign-in walked as a browser walks it.
type signIn2878 struct {
	session  string
	callback string
	binder   string
	code     string
	done     pageResponse
}

// begin starts a sign-in on host, returning the provider's address and the
// sign-in cookie.
func begin2878(t *testing.T, host string) (*url.URL, string) {
	t.Helper()
	start := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, host, http.MethodGet, pathStart2878+"?return_to=%2F", nil, "")
		return r, r.status == http.StatusFound
	})
	auth, err := url.Parse(start.header.Get("Location"))
	if err != nil || !strings.HasPrefix(auth.String(), issuer2878()+"/protocol/openid-connect/auth") {
		t.Fatalf("the sign-in on %s did not go to the application's provider: %q", host, start.header.Get("Location"))
	}
	binder := cookieOf2517(start.header, cookieBinder2878)
	if binder == "" {
		t.Fatalf("the sign-in on %s set no sign-in cookie: %v", host, start.header)
	}
	return auth, binder
}

// atProvider signs email in at the provider's page in a fresh browser and
// returns the callback address the provider sent it back to.
func atProvider2878(t *testing.T, auth *url.URL, email string) *url.URL {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(auth.String()) // #nosec G704 -- the dev stack's identity provider
	if err != nil {
		t.Fatalf("opening the provider's sign-in: %v", err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	m := regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`).FindSubmatch(page)
	if m == nil {
		t.Fatalf("the provider's sign-in page has no form: %d %.400s", res.StatusCode, page)
	}
	res, err = hc.PostForm(html.UnescapeString(string(m[1])), url.Values{"username": {email}, "password": {passPartner2878}}) // #nosec G704 -- the dev stack's identity provider
	if err != nil {
		t.Fatalf("signing in at the provider: %v", err)
	}
	_ = res.Body.Close()
	cb, err := url.Parse(res.Header.Get("Location"))
	if err != nil || res.StatusCode != http.StatusFound || cb.Path != pathCallback2878 {
		t.Fatalf("the provider answered %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	return cb
}

func signIn2878Walk(t *testing.T, host, email string) signIn2878 {
	t.Helper()
	auth, binder := begin2878(t, host)
	cb := atProvider2878(t, auth, email)
	if cb.Hostname() != host {
		t.Fatalf("the provider sent the person back to %s, not %s", cb.Host, host)
	}
	done := onHost(t, host, http.MethodGet, cb.RequestURI(), map[string]string{"Cookie": cookieBinder2878 + "=" + binder}, "")
	return signIn2878{session: cookieOf2517(done.header, cookieSession2878), callback: cb.RequestURI(), binder: binder, code: cb.Query().Get("code"), done: done}
}

// signedIn signs email in on host and fails unless a session was set.
func signedIn2878(t *testing.T, host, email string) signIn2878 {
	t.Helper()
	s := signIn2878Walk(t, host, email)
	if s.done.status != http.StatusFound || s.session == "" || s.done.header.Get("Location") != "/" {
		t.Fatalf("finishing the sign-in on %s: %d %v %s", host, s.done.status, s.done.header, s.done.body)
	}
	return s
}

func session2878(cookie string) map[string]string {
	return map[string]string{"Cookie": cookieSession2878 + "=" + cookie, "Sec-Fetch-Site": "same-origin"}
}

// endpoint is a request to the application's echo endpoint on host.
func (a *app2878) endpoint(t *testing.T, host, method string, headers map[string]string) pageResponse {
	t.Helper()
	return onHost(t, host, method, "/endpoints/"+a.api+"/", headers, "")
}

// callerIn reads the caller the endpoint answered with.
func callerIn2878(t *testing.T, r pageResponse) map[string]any {
	t.Helper()
	var out struct {
		Caller map[string]any `json:"caller"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || out.Caller == nil {
		t.Fatalf("the endpoint answered no caller: %d %s", r.status, r.body)
	}
	return out.Caller
}

// accessToken is an access token the password grant issues in realm.
func accessToken2878(t *testing.T, realm, clientID, secret, user, password string) string {
	t.Helper()
	res, err := http.PostForm(issue1759KeycloakBase()+"/realms/"+realm+"/protocol/openid-connect/token", url.Values{ // #nosec G704 -- the dev stack's identity provider
		"grant_type": {"password"}, "client_id": {clientID}, "client_secret": {secret},
		"username": {user}, "password": {password}, "scope": {"openid email profile"},
	})
	if err != nil {
		t.Fatalf("asking %s for a token: %v", realm, err)
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.AccessToken == "" {
		t.Fatalf("%s issued no access token to %s: %d %v", realm, clientID, res.StatusCode, err)
	}
	return out.AccessToken
}

func bearer2878(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// neverStored fails when value, as written, appears in an audit row of the
// last hour, an identity provider or session row, or the platform's logs.
func neverStored2878(t *testing.T, what, value string) {
	t.Helper()
	db := platformDB2402(t)
	for _, q := range []string{
		`SELECT count(*) FROM audit_logs a WHERE a.timestamp > now() - interval '1 hour' AND a::text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM application_identity_providers p WHERE p::text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM application_sessions s WHERE s::text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM application_sign_ins s WHERE s::text LIKE '%' || $1 || '%'`,
	} {
		var n int
		if err := db.QueryRowContext(t.Context(), q, value).Scan(&n); err != nil {
			t.Fatalf("searching for %s: %v", what, err)
		}
		if n != 0 {
			t.Errorf("%s is stored: %s", what, q)
		}
	}
	searchLogs2518(t, value)
}

// A person with an account at the provider and no platform account signs in
// on a site environment that is a part of the application and calls its
// endpoints. req["caller"] carries issuer, subject and email. Nothing is
// written to the known-users directory and no site grant exists.
func TestIssue2878_APersonWithNoPlatformAccountSignsInAndCallsTheEndpoints(t *testing.T) {
	a := newApp2878(t, "acc2878-in-", []string{"dev"}, []string{"dev"})
	host := a.site.host("dev")

	nobody := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, host, http.MethodGet, "/orders?x=1", nil, "")
		return r, r.status == http.StatusFound && strings.HasPrefix(r.header.Get("Location"), pathStart2878)
	})
	if !strings.Contains(nobody.header.Get("Location"), url.QueryEscape("/orders?x=1")) {
		t.Errorf("someone with no session is not sent back where they were going: %q", nobody.header.Get("Location"))
	}

	in := signedIn2878(t, host, emailDana2878)
	page := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, host, http.MethodGet, "/", session2878(in.session), "")
		return r, r.status == http.StatusOK
	})
	if !strings.Contains(page.body, marker2878) {
		t.Errorf("the environment did not serve its release to the application's person: %s", page.body)
	}
	viewer := onHost(t, host, http.MethodGet, "/_viewer", session2878(in.session), "")
	if viewer.status != http.StatusOK || !strings.Contains(viewer.body, `"auth_type":"application"`) || !strings.Contains(viewer.body, emailDana2878) {
		t.Errorf("/_viewer: %d %s", viewer.status, viewer.body)
	}

	r := a.endpoint(t, host, http.MethodGet, session2878(in.session))
	if r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	caller := callerIn2878(t, r)
	if caller["issuer"] != issuer2878() || caller["email"] != emailDana2878 || caller["auth_type"] != "application" || caller["subject"] == "" || caller["email_verified"] != true {
		t.Errorf("req[\"caller\"] is not the provider's person: %v", caller)
	}
	if strings.Contains(r.body, in.session) || strings.Contains(r.body, in.code) || strings.Contains(strings.ToLower(r.body), "token") {
		t.Errorf("req[\"caller\"] holds a credential: %s", r.body)
	}
	cross := session2878(in.session)
	cross["Sec-Fetch-Site"] = "same-site"
	if r := a.endpoint(t, host, http.MethodPost, cross); r.status != http.StatusForbidden {
		t.Errorf("a sibling site's page changed something as the person: %d %s", r.status, r.body)
	}

	db := platformDB2402(t)
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM users WHERE email = $1`, emailDana2878).Scan(&n); err != nil || n != 0 {
		t.Errorf("the known-users directory holds the application's person: %d %v", n, err)
	}
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM site_grants WHERE lower(email) = $1`, emailDana2878).Scan(&n); err != nil || n != 0 {
		t.Errorf("a site grant exists for the application's person: %d %v", n, err)
	}
	sum := sha256.Sum256([]byte(in.session))
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM application_sessions WHERE id_hash = $1 AND ended_at IS NULL`, hex.EncodeToString(sum[:])).Scan(&n); err != nil || n != 1 {
		t.Errorf("the session is not stored by its digest: %d %v", n, err)
	}
	pollUntil2518(t, func() (pageResponse, bool) {
		var rows int
		err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE source = 'endpoint' AND parameters->>'endpoint' = $1
			AND parameters->>'caller_issuer' = $2 AND parameters->>'caller_subject' = $3`, a.api, issuer2878(), caller["subject"]).Scan(&rows)
		return pageResponse{body: "audit rows naming the caller"}, err == nil && rows > 0
	})

	neverStored2878(t, "the session cookie", in.session)
	neverStored2878(t, "the authorization code", in.code)
	neverStored2878(t, "the dev client secret", clientSecretDev)
	listed := a.admin.callText2878("manage_application", map[string]any{"command": "identity_providers", "application": a.name})
	if strings.Contains(listed, clientSecretDev) || !strings.Contains(listed, a.secrets["partner-dev"]) {
		t.Errorf("identity_providers does not name the stored secret, or holds its value: %s", listed)
	}
	status, got := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/applications/"+a.name+"/identity", nil)
	if raw, _ := got["_raw"].(string); status != http.StatusOK || strings.Contains(raw, clientSecretDev) || !strings.Contains(raw, `"dev":1`) {
		t.Errorf("the portal's identity route: %d %s", status, raw)
	}
}

// The same person cannot open the portal, any other site, or an endpoint of
// another application.
func TestIssue2878_ThePersonCannotOpenThePortalAnotherSiteOrAnotherApplication(t *testing.T) {
	a := newApp2878(t, "acc2878-iso-", []string{"dev"}, []string{"dev"})
	in := signedIn2878(t, a.site.host("dev"), emailDana2878)

	for _, path := range []string{"/api/v1/portal/assets", "/api/v1/portal/me"} {
		if r := onHost(t, hostOf(t), http.MethodGet, path, session2878(in.session), ""); r.status != http.StatusUnauthorized {
			t.Errorf("the portal answered %s to the application's session: %d %s", path, r.status, r.body)
		}
	}

	// Another application, signing people in through the same provider and
	// client: a session of the first is not a session of the second.
	b := newApp2878(t, "acc2878-iso2-", []string{"dev"}, []string{"dev"})
	other := b.site.host("dev")
	if r := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, other, http.MethodGet, "/", session2878(in.session), "")
		return r, r.status != http.StatusNotFound
	}); r.status != http.StatusFound || !strings.HasPrefix(r.header.Get("Location"), pathStart2878) {
		t.Errorf("another application's site opened to the first's session: %d %v", r.status, r.header)
	}
	if r := b.endpoint(t, other, http.MethodGet, session2878(in.session)); r.status != http.StatusUnauthorized {
		t.Errorf("another application's endpoint ran as the first's person: %d %s", r.status, r.body)
	}

	// A site of no application asks for the platform's sign-in.
	plain := newSite2604(t, keyAdmin2604, "acc2878-plain-")
	plain.publish(t, plain.key, "plain")
	if r := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, plain.host("dev"), http.MethodGet, "/", session2878(in.session), "")
		return r, r.status != http.StatusNotFound
	}); r.status != http.StatusFound || !strings.Contains(r.header.Get("Location"), "/sites/handoff") {
		t.Errorf("a site of no application did not ask for the platform's sign-in: %d %v", r.status, r.header)
	}
}

// A tampered or replayed callback, a wrong audience, an expired token and an
// unverified email (when required) are each refused, and the refusal says
// why.
func TestIssue2878_RefusalsSayWhy(t *testing.T) {
	a := newApp2878(t, "acc2878-ref-", []string{"dev"}, []string{"dev"})
	host := a.site.host("dev")

	auth, binder := begin2878(t, host)
	cb := atProvider2878(t, auth, emailDana2878)
	q := cb.Query()
	q.Set("state", q.Get("state")+"x")
	tampered := onHost(t, host, http.MethodGet, cb.Path+"?"+q.Encode(), map[string]string{"Cookie": cookieBinder2878 + "=" + binder}, "")
	if tampered.status != http.StatusBadRequest || !strings.Contains(tampered.body, "has expired or was already used") || cookieOf2517(tampered.header, cookieSession2878) != "" {
		t.Errorf("a tampered state: %d %s", tampered.status, tampered.body)
	}
	elsewhere := onHost(t, host, http.MethodGet, cb.RequestURI(), nil, "")
	if elsewhere.status != http.StatusBadRequest || !strings.Contains(elsewhere.body, "started in another browser") {
		t.Errorf("a callback carried to another browser: %d %s", elsewhere.status, elsewhere.body)
	}

	in := signedIn2878(t, host, emailDana2878)
	replay := onHost(t, host, http.MethodGet, in.callback, map[string]string{"Cookie": cookieBinder2878 + "=" + in.binder}, "")
	if replay.status != http.StatusBadRequest || !strings.Contains(replay.body, "already used") || cookieOf2517(replay.header, cookieSession2878) != "" {
		t.Errorf("a replayed callback: %d %s", replay.status, replay.body)
	}

	unverified := signIn2878Walk(t, host, emailUnverif2878)
	if unverified.done.status != http.StatusForbidden || unverified.session != "" || !strings.Contains(unverified.done.body, "is not verified at") {
		t.Errorf("an unverified email: %d %s", unverified.done.status, unverified.done.body)
	}

	devToken := accessToken2878(t, realm2878, "partner-dev", clientSecretDev, emailDana2878, passPartner2878)
	if r := a.endpoint(t, host, http.MethodGet, bearer2878(devToken)); r.status != http.StatusUnauthorized || !strings.Contains(r.body, "another audience") {
		t.Errorf("a token for another audience: %d %s", r.status, r.body)
	}
	short := accessToken2878(t, realm2878, "partner-short", clientSecretShort, emailDana2878, passPartner2878)
	deadline := time.Now().Add(pollTokenFor2878)
	for {
		r := a.endpoint(t, host, http.MethodGet, bearer2878(short))
		if r.status == http.StatusUnauthorized && strings.Contains(r.body, "has expired") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a token past its expiry and the minute of clock leeway was not refused as expired: %d %s", r.status, r.body)
		}
		time.Sleep(pollTokenEvery2878)
	}
	neverStored2878(t, "a refused access token", devToken)
	neverStored2878(t, "an expired access token", short)
}

// Ending a session server-side takes effect on the next request on every
// replica.
func TestIssue2878_EndingASessionTakesEffectOnEveryReplica(t *testing.T) {
	a := newApp2878(t, "acc2878-end-", []string{"dev"}, []string{"dev"})
	host := a.site.host("dev")
	in := signedIn2878(t, host, emailDana2878)
	all := replicas(t)
	for _, r := range all {
		got := pollUntil2518(t, func() (pageResponse, bool) {
			got := onHostAt2878(t, r.base, host, http.MethodGet, "/endpoints/"+a.api+"/", session2878(in.session))
			return got, got.status == http.StatusOK
		})
		if !strings.Contains(got.body, emailDana2878) {
			t.Errorf("replica %s: %s", r.name, got.body)
		}
	}

	listed := decodeText2878(t, a.admin.callText2878("manage_application", map[string]any{"command": "sessions", "application": a.name, "environment": "dev"}))
	sessions, _ := listed["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("sessions lists %d sessions: %v", len(sessions), listed)
	}
	one := asMap(sessions[0])
	id, _ := one["id"].(string)
	raw, _ := json.Marshal(listed)
	if id == "" || one["email"] != emailDana2878 || strings.Contains(string(raw), in.session) {
		t.Fatalf("the session is not listed by its own id, or the list holds the cookie: %s", raw)
	}
	status, got := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/applications/"+a.name+"/environments/dev/sessions", nil)
	if raw, _ := got["_raw"].(string); status != http.StatusOK || !strings.Contains(raw, id) {
		t.Errorf("the portal's sessions route: %d %s", status, raw)
	}
	ended := decodeText2878(t, a.admin.callText2878("manage_application", map[string]any{"command": "end_sessions", "application": a.name, "environment": "dev", "session_id": id}))
	if ended["ended"] != float64(1) {
		t.Errorf("end_sessions: %v", ended)
	}
	for _, r := range all {
		if got := onHostAt2878(t, r.base, host, http.MethodGet, "/endpoints/"+a.api+"/", session2878(in.session)); got.status != http.StatusUnauthorized {
			t.Errorf("replica %s ran the endpoint on an ended session: %d %s", r.name, got.status, got.body)
		}
		if got := onHostAt2878(t, r.base, host, http.MethodGet, "/", session2878(in.session)); got.status != http.StatusFound {
			t.Errorf("replica %s served the site on an ended session: %d", r.name, got.status)
		}
	}

	// end_sessions with no session_id ends every session of the environment.
	again := signedIn2878(t, host, emailDana2878)
	a.admin.callText2878("manage_application", map[string]any{"command": "end_sessions", "application": a.name, "environment": "dev"})
	if r := a.endpoint(t, host, http.MethodGet, session2878(again.session)); r.status != http.StatusUnauthorized {
		t.Errorf("ending every session left one: %d %s", r.status, r.body)
	}
}

// onHostAt is onHost against one replica's own address.
func onHostAt2878(t *testing.T, base, host, method, target string, headers map[string]string) pageResponse {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, base+target, http.NoBody) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("building %s %s: %v", method, target, err)
	}
	req.Host = host
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := noRedirect.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("%s %s on %s at %s: %v", method, target, host, base, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	return pageResponse{status: res.StatusCode, header: res.Header, body: string(body)}
}

// dev and prod of one application sign in against different clients, and a
// person changing who signs people in on prod waits on a person.
func TestIssue2878_DevAndProdSignInAgainstDifferentClients(t *testing.T) {
	a := newApp2878(t, "acc2878-envs-", []string{"dev", "prod"}, []string{"dev", "prod"})
	devAuth, _ := begin2878(t, a.site.host("dev"))
	prodAuth, _ := begin2878(t, a.site.host("prod"))
	if devAuth.Query().Get("client_id") != "partner-dev" || prodAuth.Query().Get("client_id") != "partner-prod" {
		t.Errorf("dev and prod did not sign in against their own clients: %s / %s", devAuth.Query().Get("client_id"), prodAuth.Query().Get("client_id"))
	}
	if devAuth.Query().Get("code_challenge_method") != "S256" || devAuth.Query().Get("nonce") == "" {
		t.Errorf("the sign-in does not carry PKCE and a nonce: %s", devAuth.RawQuery)
	}
	dev := signedIn2878(t, a.site.host("dev"), emailDana2878)
	if r := onHost(t, a.site.host("prod"), http.MethodGet, "/", session2878(dev.session), ""); r.status != http.StatusFound {
		t.Errorf("prod opened to dev's session: %d", r.status)
	}
	if r := a.endpoint(t, a.site.host("prod"), http.MethodGet, session2878(dev.session)); r.status != http.StatusUnauthorized {
		t.Errorf("prod's endpoint ran on dev's session: %d %s", r.status, r.body)
	}
	prod := signedIn2878(t, a.site.host("prod"), emailDana2878)
	if r := a.endpoint(t, a.site.host("prod"), http.MethodGet, session2878(prod.session)); r.status != http.StatusOK || !strings.Contains(r.body, emailDana2878) {
		t.Errorf("prod's endpoint for prod's person: %d %s", r.status, r.body)
	}
	neverStored2878(t, "the prod client secret", clientSecretProd)
}

// A bearer token from the same issuer reaches an application endpoint as the
// person; one from another issuer is refused.
func TestIssue2878_ABearerTokenFromTheProviderReachesTheEndpoint(t *testing.T) {
	a := newApp2878(t, "acc2878-tok-", []string{"dev"}, []string{"dev"})
	host := a.site.host("dev")
	token := accessToken2878(t, realm2878, "partner-front", clientSecretFront, emailDana2878, passPartner2878)
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := a.endpoint(t, host, http.MethodPost, bearer2878(token))
		return r, r.status != http.StatusNotFound
	})
	if r.status != http.StatusOK {
		t.Fatalf("a token for partner-api: %d %s", r.status, r.body)
	}
	if c := callerIn2878(t, r); c["email"] != emailDana2878 || c["issuer"] != issuer2878() || c["auth_type"] != "application" {
		t.Errorf("the token's person: %v", c)
	}
	if strings.Contains(r.body, token) {
		t.Error("the handler was handed the token")
	}
	platformToken := accessToken2878(t, "mcp-platform", "mcp-data-platform-portal", "portal-dev-secret", emailAdminKC2604, passAdminKC2604)
	if r := a.endpoint(t, host, http.MethodGet, bearer2878(platformToken)); r.status != http.StatusUnauthorized || !strings.Contains(r.body, "another provider") {
		t.Errorf("a token from the platform's own provider: %d %s", r.status, r.body)
	}
	if r := a.endpoint(t, host, http.MethodGet, map[string]string{"Authorization": "Bearer " + devAPIKey()}); r.status != http.StatusUnauthorized {
		t.Errorf("a platform API key reached an application endpoint: %d %s", r.status, r.body)
	}
	neverStored2878(t, "a bearer token", token)
	neverStored2878(t, "another provider's token", platformToken)
}

// What naming a provider refuses, and removing it: a private address no
// operator listed, a secret not allowed for an application's sign-in, an
// environment of no application; and with the provider removed the address
// says sign-in is not set up.
func TestIssue2878_NamingAProviderRefusesWhatItCannotUse(t *testing.T) {
	a := newApp2878(t, "acc2878-set-", []string{"dev"}, []string{"dev"})
	base := map[string]any{"command": "set_identity_provider", "application": a.name, "environment": "dev", "client_id": "partner-dev"}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	ok, text := a.admin.callRaw2539("manage_application", with(map[string]any{"issuer": "http://10.255.255.1/realms/x", "client_secret": a.secrets["partner-dev"]}))
	if ok || !strings.Contains(text, "Allowed private address ranges") {
		t.Errorf("an issuer on a private address no operator listed: %s", text)
	}
	unscoped := secret2051Like2878(t, a.admin)
	ok, text = a.admin.callRaw2539("manage_application", with(map[string]any{"issuer": issuer2878(), "client_secret": "{{secret:" + unscoped + "}}"}))
	if ok || !strings.Contains(text, "allow_connections must list") {
		t.Errorf("a secret not allowed for an application's sign-in: %s", text)
	}
	ok, text = a.admin.callRaw2539("manage_application", with(map[string]any{"environment": "qa", "issuer": issuer2878(), "client_secret": a.secrets["partner-dev"]}))
	if ok {
		t.Errorf("a provider for an environment the application does not have: %s", text)
	}

	plain := newSite2604(t, keyAdmin2604, "acc2878-noapp-")
	status, got := plain.rest(t, plain.key, http.MethodPut, "/environments/dev", map[string]any{"access": "application"})
	if raw, _ := got["_raw"].(string); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "is not a part of an application") {
		t.Errorf("opening a site of no application to an application's people: %d %s", status, raw)
	}

	status, got = rest2559(t, keyAdmin2604, http.MethodDelete, "/api/v1/portal/applications/"+a.name+"/environments/dev/identity", nil)
	want2559(t, "removing dev's provider in the portal", status, http.StatusOK, got)
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, a.site.host("dev"), http.MethodGet, pathStart2878, nil, "")
		return r, r.status == http.StatusNotFound
	})
	if !strings.Contains(r.body, "SIGNIN-01") {
		t.Errorf("an environment with no provider: %s", r.body)
	}
	a.setProvider(t, "dev")
	a.admin.callText2878("manage_application", map[string]any{"command": "remove_identity_provider", "application": a.name, "environment": "dev"})
	listed := a.admin.callText2878("manage_application", map[string]any{"command": "identity_providers", "application": a.name})
	if strings.Contains(listed, "partner-dev") {
		t.Errorf("remove_identity_provider left the provider: %s", listed)
	}
}

// secret2051Like stores a secret an api connection may use and an
// application's sign-in may not.
func secret2051Like2878(t *testing.T, admin *client) string {
	t.Helper()
	name := "acc2878_api_" + strings.ToLower(unique1579())
	if status := admin.restJSON(http.MethodPut, "/api/v1/admin/secrets/"+name, map[string]any{
		"description": "Acceptance #2878", "value": clientSecretDev, "allow_connections": []string{"*"},
	}); status != http.StatusCreated {
		t.Fatalf("storing the secret answered %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/secrets/"+name, http.NoBody) })
	return name
}

// platform-public-applications and platform-pages-and-sites gain a section on
// application identity providers, and manage_application describes it.
func TestIssue2878_TheDocsNameApplicationIdentityProviders(t *testing.T) {
	c := connect(t)
	for slug, section := range map[string]string{
		"platform-public-applications": "people your own identity provider signs in",
		"platform-pages-and-sites":     "an application's own identity provider",
	} {
		page := c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:" + slug, "purpose": "Checking the guide covers an application's own identity provider."})
		text := strings.ToLower(asString2878(page))
		if !strings.Contains(text, section) || !strings.Contains(text, "set_identity_provider") || !strings.Contains(text, "auth_mode") {
			t.Errorf("%s has no section on application identity providers", slug)
		}
	}
	for _, tool := range c.tools() {
		if tool.Name == "manage_application" && !strings.Contains(tool.Description, "IDENTITY PROVIDER") {
			t.Errorf("manage_application does not describe identity providers")
		}
	}
}

func asString2878(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
