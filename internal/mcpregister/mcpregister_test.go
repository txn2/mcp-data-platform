package mcpregister

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

const (
	testSecret   = `cs-+/"\&<=?x`
	testRegToken = "rat-0123456789"
	testCallback = "https://data.example.com" + CallbackPath
)

// allowLocal lets a registration reach the servers this file starts, and puts
// the settings back.
func allowLocal(t *testing.T, deny ...string) {
	t.Helper()
	require.NoError(t, egressguard.Configure(egressguard.Config{DenyCIDRs: deny, OAuthRegistrationAllowPrivateCIDRs: []string{"127.0.0.0/8", "::1/128"}}))
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
}

// upstream is an MCP server and its authorization server on one address. Each
// document passes through edit before it is served.
type upstream struct {
	*httptest.Server
	edit func(doc string, m map[string]any)
	// challenge is the WWW-Authenticate header, "" for the usual one.
	challenge string
	// registerStatus is the registration's status, 0 for 201.
	registerStatus int

	mu      sync.Mutex
	asked   []map[string]any
	deleted []string
}

func newUpstream(t *testing.T, edit func(doc string, m map[string]any)) *upstream {
	t.Helper()
	u := &upstream{edit: edit}
	mux := http.NewServeMux()
	u.Server = httptest.NewTLSServer(mux)
	t.Cleanup(u.Close)
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, _ *http.Request) {
		header := u.challenge
		if header == "" {
			header = `Bearer resource_metadata="` + u.URL + `/.well-known/oauth-protected-resource/mcp", scope="read write"`
		}
		w.Header().Set("WWW-Authenticate", header)
		w.WriteHeader(http.StatusUnauthorized)
	})
	resource := func(w http.ResponseWriter, _ *http.Request) {
		u.serve(w, http.StatusOK, "resource", map[string]any{
			"resource": u.URL + "/mcp", "authorization_servers": []string{u.URL + "/tenant"}, "scopes_supported": []string{"all", "bad\"scope"},
		})
	}
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", resource)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", func(w http.ResponseWriter, _ *http.Request) {
		u.serve(w, http.StatusOK, "origin", map[string]any{"resource": u.URL, "authorization_servers": []string{u.URL + "/tenant"}})
	})
	// Only the last of the three addresses holds the document, so the order is
	// walked to its end.
	mux.HandleFunc("GET /tenant/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		u.serve(w, http.StatusOK, "server", map[string]any{
			"issuer": u.URL + "/tenant", "authorization_endpoint": u.URL + "/authorize", "token_endpoint": u.URL + "/token",
			"registration_endpoint": u.URL + "/register", "code_challenge_methods_supported": []string{"plain", "S256"},
			"authorization_response_iss_parameter_supported": true,
		})
	})
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		var asked map[string]any
		_ = json.NewDecoder(r.Body).Decode(&asked)
		u.mu.Lock()
		u.asked = append(u.asked, asked)
		status := u.registerStatus
		u.mu.Unlock()
		if status == 0 {
			status = http.StatusCreated
		}
		u.serve(w, status, "client", map[string]any{
			"client_id": "client-1", "client_secret": testSecret, "client_secret_expires_at": 1893456000,
			"registration_access_token": testRegToken, "registration_client_uri": u.URL + "/register/client-1",
		})
	})
	mux.HandleFunc("DELETE /register/client-1", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.deleted = append(u.deleted, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNoContent)
	})
	return u
}

func (u *upstream) serve(w http.ResponseWriter, status int, doc string, m map[string]any) {
	if u.edit != nil {
		u.edit(doc, m)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(m)
}

func (u *upstream) ca() string {
	return "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(u.Certificate().Raw) + "\n-----END CERTIFICATE-----\n"
}

func (u *upstream) request() Request {
	return Request{
		Endpoint: u.URL + "/mcp", CABundlePEM: u.ca(), ClientName: "ACME Data",
		BaseURL: "https://data.example.com", RedirectURI: testCallback, By: "admin@example.com",
	}
}

func set(doc, key string, value any) func(string, map[string]any) {
	return func(d string, m map[string]any) {
		if d == doc {
			m[key] = value
		}
	}
}

func refusalOf(t *testing.T, err error) *RefusalError {
	t.Helper()
	refusal, ok := errors.AsType[*RefusalError](err)
	require.True(t, ok, "%v is not a refusal", err)
	return refusal
}

func TestRegister(t *testing.T) {
	allowLocal(t)
	u := newUpstream(t, nil)
	c, err := Register(context.Background(), u.request())
	require.NoError(t, err)

	assert.Equal(t, "client-1", c.Config.ClientID)
	assert.Equal(t, testSecret, c.Config.ClientSecret)
	assert.Equal(t, oauth2.AuthStyleInHeader, c.Config.EndpointAuthStyle, "the method it asked for, the server having named none")
	assert.Equal(t, u.URL+"/authorize", c.Config.AuthorizationURL)
	assert.Equal(t, u.URL+"/token", c.Config.TokenURL)
	assert.Equal(t, testRegToken, c.AccessToken)
	reg := c.Config.Registration
	assert.WithinDuration(t, time.Now(), reg.At, time.Minute)
	reg.At = time.Time{}
	assert.Equal(t, &connoauth.Registration{
		Method: connoauth.MethodRegistered, Endpoint: u.URL + "/mcp", Issuer: u.URL + "/tenant", IssRequired: true,
		Resource: u.URL + "/mcp", Scope: "read write", ClientURI: u.URL + "/register/client-1", By: "admin@example.com",
		SecretExpiresAt: time.Unix(1893456000, 0).UTC(),
	}, reg)
	assert.Equal(t, []map[string]any{{
		"client_name": "ACME Data", "redirect_uris": []any{testCallback}, "grant_types": []any{"authorization_code", "refresh_token"},
		"response_types": []any{"code"}, "token_endpoint_auth_method": "client_secret_basic", "application_type": "web",
	}}, u.asked)
}

func TestRegisterWithoutAChallenge(t *testing.T) {
	allowLocal(t)
	for name, challenge := range map[string]string{
		"another scheme": `Basic realm="x"`, "unreadable": `Bearer a="`, "no metadata named": `Bearer error="invalid_token"`,
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpstream(t, nil)
			u.challenge = challenge
			c, err := Register(context.Background(), u.request())
			require.NoError(t, err)
			assert.Equal(t, "all", c.Config.Registration.Scope, "every plain scope the server lists")
		})
	}
}

// A challenge that names the origin's own document is believed about the
// origin, as that document would have been had the challenge named none.
func TestRegisterAcceptsTheOriginsOwnDocument(t *testing.T) {
	allowLocal(t)
	u := newUpstream(t, nil)
	u.challenge = `Bearer resource_metadata="` + u.URL + `/.well-known/oauth-protected-resource"`
	c, err := Register(context.Background(), u.request())
	require.NoError(t, err)
	assert.Equal(t, u.URL, c.Config.Registration.Resource)
}

func TestRegisterMethods(t *testing.T) {
	allowLocal(t)
	for name, tc := range map[string]struct {
		edit   func(string, map[string]any)
		asks   string
		style  oauth2.AuthStyle
		secret string
	}{
		"post": {set("server", "token_endpoint_auth_methods_supported", []string{"private_key_jwt", "client_secret_post"}), authPost, oauth2.AuthStyleInParams, testSecret},
		"none": {set("server", "token_endpoint_auth_methods_supported", []string{"none"}), authNone, oauth2.AuthStyleInParams, ""},
		"the server decides on none": {
			set("client", "token_endpoint_auth_method", "none"), authBasic, oauth2.AuthStyleInParams, "",
		},
		"no secret given": {set("client", "client_secret", ""), authBasic, oauth2.AuthStyleInHeader, ""},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpstream(t, tc.edit)
			c, err := Register(context.Background(), u.request())
			require.NoError(t, err)
			assert.Equal(t, tc.asks, u.asked[0]["token_endpoint_auth_method"])
			assert.Equal(t, tc.style, c.Config.EndpointAuthStyle)
			assert.Equal(t, tc.secret, c.Config.ClientSecret)
			assert.Equal(t, tc.secret == "", c.Config.PublicClient())
		})
	}
}

func TestMetadataDocumentComesBeforeARegistration(t *testing.T) {
	allowLocal(t)
	takes := set("server", "client_id_metadata_document_supported", true)
	u := newUpstream(t, takes)
	c, err := Register(context.Background(), u.request())
	require.NoError(t, err)
	assert.Equal(t, "https://data.example.com/oauth/client-metadata.json", c.Config.ClientID)
	assert.Equal(t, connoauth.MethodMetadataDocument, c.Config.Registration.Method)
	assert.True(t, c.Config.PublicClient())
	assert.Empty(t, u.asked, "nothing is registered")

	// A deployment with no https address has no document to name.
	req := u.request()
	req.BaseURL, req.RedirectURI = "http://localhost:8080", "http://localhost:8080"+CallbackPath
	c, err = Register(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, connoauth.MethodRegistered, c.Config.Registration.Method)
	assert.Equal(t, "native", u.asked[0]["application_type"])

	// A server that takes no public client is registered with instead.
	u = newUpstream(t, func(doc string, m map[string]any) {
		takes(doc, m)
		set("server", "token_endpoint_auth_methods_supported", []string{authBasic})(doc, m)
	})
	c, err = Register(context.Background(), u.request())
	require.NoError(t, err)
	assert.Equal(t, connoauth.MethodRegistered, c.Config.Registration.Method)
}

func TestRegisterRefusals(t *testing.T) {
	allowLocal(t, "203.0.113.0/24")
	for name, tc := range map[string]struct {
		edit func(string, map[string]any)
		code string
		says string
	}{
		"no registration":         {set("server", "registration_endpoint", ""), CodeNotOffered, "set Client registration to Manual"},
		"no sign-in service":      {set("resource", "authorization_servers", []string{}), CodeNotOffered, "does not support client registration"},
		"no way of signing in":    {set("server", "token_endpoint_auth_methods_supported", []string{"private_key_jwt"}), CodeNotOffered, "does not support client registration"},
		"another resource":        {set("resource", "resource", "https://mcp.example.net/mcp"), CodeNotTrusted, "another server, mcp.example.net"},
		"no resource":             {set("resource", "resource", ""), CodeNotTrusted, "an invalid URL"},
		"another issuer":          {set("server", "issuer", "https://login.example.net"), CodeNotTrusted, "refer to a different one"},
		"no issuer":               {set("server", "issuer", ""), CodeNotTrusted, "refer to a different one"},
		"no S256":                 {set("server", "code_challenge_methods_supported", []string{"plain"}), CodeNotTrusted, "PKCE"},
		"an http issuer":          {set("resource", "authorization_servers", []string{"http://login.example.net"}), CodeNotTrusted, "does not use https"},
		"an issuer with a query":  {set("resource", "authorization_servers", []string{"https://127.0.0.1/?a=b"}), CodeNotTrusted, "is not valid"},
		"a userinfo address":      {set("server", "token_endpoint", "https://a:b@127.0.0.1/token"), CodeNotTrusted, "is not a valid URL"},
		"no token address":        {set("server", "token_endpoint", ""), CodeNotTrusted, "token URL is not a valid URL"},
		"a script address":        {set("server", "authorization_endpoint", "javascript:alert(1)"), CodeNotTrusted, "authorization URL is not a valid URL"},
		"a placeholder address":   {set("server", "token_endpoint", "https://127.0.0.1/{{secret:x}}"), CodeNotTrusted, "token URL is not a valid URL"},
		"a private address":       {set("server", "authorization_endpoint", "https://10.1.2.3/a"), CodeNotTrusted, egressguard.RegistrationField},
		"cloud metadata":          {set("server", "registration_endpoint", "https://169.254.169.254/"), CodeNotTrusted, "inside a network"},
		"a denied range":          {set("server", "registration_endpoint", "https://203.0.113.7/"), CodeNotTrusted, "inside a network"},
		"a secret's placeholder":  {set("client", "client_secret", "{{secret:prod}}"), CodeNotTrusted, "its client secret is not valid"},
		"an id's placeholder":     {set("client", "client_id", "x{{secret:prod}}"), CodeNotTrusted, "its client ID is not valid"},
		"an environment variable": {set("client", "client_id", "${HOME}"), CodeNotTrusted, "its client ID is not valid"},
		"a redacted id":           {set("client", "client_id", "[REDACTED]"), CodeNotTrusted, "its client ID is not valid"},
		"a line break in an id":   {set("client", "client_id", "a\nb"), CodeNotTrusted, "its client ID is not valid"},
		"no id":                   {set("client", "client_id", ""), CodeNotTrusted, "its client ID is not valid"},
		"another way of signing":  {set("client", "token_endpoint_auth_method", "tls_client_auth"), CodeNotTrusted, "an authentication method that is not supported"},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpstream(t, tc.edit)
			c, err := Register(context.Background(), u.request())
			require.Error(t, err)
			assert.Nil(t, c)
			refusal := refusalOf(t, err)
			assert.Equal(t, tc.code, refusal.Code)
			assert.Contains(t, refusal.Message, tc.says)
			for _, never := range []string{testSecret, testRegToken, "203.0.113.0/24", "{{", "javascript"} {
				assert.NotContains(t, refusal.Message, never)
			}
			assert.Len(t, u.deleted, len(u.asked), "a client that cannot be used is deleted again")
		})
	}
}

func TestARefusedRegistrationRepeatsOnlyItsCode(t *testing.T) {
	allowLocal(t)
	for code, want := range map[string]string{"invalid_redirect_uri": "(400 invalid_redirect_uri)", testSecret: "(400)"} {
		u := newUpstream(t, func(doc string, m map[string]any) {
			if doc == "client" {
				m["error"], m["error_description"] = code, "no "+testSecret
			}
		})
		u.registerStatus = http.StatusBadRequest
		_, err := Register(context.Background(), u.request())
		refusal := refusalOf(t, err)
		assert.Equal(t, CodeFailed, refusal.Code)
		assert.Contains(t, refusal.Message, want)
		assert.NotContains(t, refusal.Message, testSecret)
	}
}

// The registration access token is kept only for an address on the origin the
// platform registered at.
func TestTheRegistrationTokenIsBoundToItsServer(t *testing.T) {
	allowLocal(t)
	for _, uri := range []string{"https://evil.example/register/client-1", "http://127.0.0.1/register/client-1", ""} {
		u := newUpstream(t, set("client", "registration_client_uri", uri))
		c, err := Register(context.Background(), u.request())
		require.NoError(t, err)
		assert.Empty(t, c.AccessToken, uri)
		assert.Empty(t, c.Config.Registration.ClientURI, uri)
	}
}

func TestDelete(t *testing.T) {
	allowLocal(t)
	u := newUpstream(t, nil)
	c, err := Register(context.Background(), u.request())
	require.NoError(t, err)
	config := map[string]any{connoauth.ConfigKeyRegistration: connoauth.RegistrationAutomatic}
	connoauth.RegisteredConfig(config, c.Config, c.AccessToken)
	Delete(context.Background(), config, u.ca())
	assert.Equal(t, []string{"Bearer " + testRegToken}, u.deleted)

	// Nothing is sent without a token, without a record, or once the server is
	// no longer reachable.
	delete(config, connoauth.ConfigKeyRegistrationAccess)
	Delete(context.Background(), config, u.ca())
	Delete(context.Background(), map[string]any{}, "")
	connoauth.RegisteredConfig(config, c.Config, c.AccessToken)
	Delete(context.Background(), config, "not a certificate")
	require.NoError(t, egressguard.Configure(egressguard.Config{}))
	Delete(context.Background(), config, u.ca())
	assert.Len(t, u.deleted, 1)
}

func TestRegisterReachesNothingTheGuardRefuses(t *testing.T) {
	u := newUpstream(t, nil)
	_, err := Register(context.Background(), u.request())
	refusal := refusalOf(t, err)
	assert.Equal(t, CodeNotTrusted, refusal.Code, "the server is on a loopback address and nothing allows it")
	assert.Contains(t, refusal.Message, egressguard.RegistrationField)

	allowLocal(t)
	req := u.request()
	req.Endpoint = strings.Replace(req.Endpoint, "https://", "http://", 1)
	_, err = Register(context.Background(), req)
	assert.Contains(t, refusalOf(t, err).Message, "does not use https")
	req = u.request()
	req.CABundlePEM = ""
	_, err = Register(context.Background(), req)
	assert.Equal(t, CodeFailed, refusalOf(t, err).Code, "a certificate nobody trusts")
	req.CABundlePEM = "nonsense"
	_, err = Register(context.Background(), req)
	assert.Equal(t, CodeFailed, refusalOf(t, err).Code)
}

func TestRedirects(t *testing.T) {
	allowLocal(t)
	for name, tc := range map[string]struct {
		to   func(u *upstream) string
		want string
	}{
		"to the document":  {func(u *upstream) string { return u.URL + "/.well-known/oauth-protected-resource/mcp" }, ""},
		"into the network": {func(*upstream) string { return "https://10.1.2.3/" }, "inside a network"},
		"away from https":  {func(*upstream) string { return "http://127.0.0.1/" }, "redirects to another URL, which is not allowed"},
		"in a circle":      {func(u *upstream) string { return u.URL + "/hop" }, "redirects to another URL, which is not allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpstream(t, nil)
			inner := u.Config.Handler
			u.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/hop" {
					http.Redirect(w, r, tc.to(u), http.StatusFound)
					return
				}
				inner.ServeHTTP(w, r)
			})
			u.challenge = `Bearer resource_metadata="` + u.URL + `/hop"`
			_, err := Register(context.Background(), u.request())
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			assert.Contains(t, refusalOf(t, err).Message, tc.want)
		})
	}
}

func TestDocumentsThatCannotBeRead(t *testing.T) {
	allowLocal(t)
	for name, tc := range map[string]struct {
		path   string
		status int
		body   string
		code   string
	}{
		"a failing resource":          {"/.well-known/oauth-protected-resource/mcp", http.StatusBadGateway, "", CodeFailed},
		"a resource that is no JSON":  {"/.well-known/oauth-protected-resource/mcp", http.StatusOK, "<html>", CodeFailed},
		"no resource":                 {"/.well-known/oauth-protected-resource", http.StatusNotFound, "", CodeNotOffered},
		"no server":                   {"/tenant/.well-known/openid-configuration", http.StatusNotFound, "", CodeFailed},
		"a failing server":            {"/tenant/.well-known/openid-configuration", http.StatusInternalServerError, "", CodeFailed},
		"a registration that no JSON": {"/register", http.StatusCreated, "<html>", CodeNotTrusted},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpstream(t, nil)
			inner := u.Config.Handler
			u.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, tc.path) {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
					return
				}
				inner.ServeHTTP(w, r)
			})
			_, err := Register(context.Background(), u.request())
			refusal := refusalOf(t, err)
			assert.Equal(t, tc.code, refusal.Code, refusal.Message)
			assert.NotContains(t, refusal.Message, "<html>")
			assert.Equal(t, refusal.Message, refusal.Error())
		})
	}
}

func TestDocument(t *testing.T) {
	for base, want := range map[string]string{
		"https://data.example.com": "https://data.example.com/oauth/client-metadata.json",
		"https://example.com/data": "https://example.com/data/oauth/client-metadata.json", "http://localhost:8080": "", "": "",
		"https://a:b@data.example.com": "", "https://data.example.com/?a=b": "",
	} {
		assert.Equal(t, want, DocumentURL(base), base)
	}
	assert.Equal(t, "https://data.example.com/oauth/client-metadata.json", DocumentURL(" https://data.example.com/ "))
	rec := httptest.NewRecorder()
	Handler("ACME Data", "https://data.example.com/").ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, DocumentPath, http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"client_id":"https://data.example.com/oauth/client-metadata.json","client_name":"ACME Data",
		"client_uri":"https://data.example.com","redirect_uris":["https://data.example.com/api/v1/admin/oauth/callback"],
		"grant_types":["authorization_code","refresh_token"],"response_types":["code"],"token_endpoint_auth_method":"none"}`, rec.Body.String())

	rec = httptest.NewRecorder()
	Handler("ACME Data", "http://localhost:8080").ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, DocumentPath, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestScopes(t *testing.T) {
	assert.Equal(t, "a b", scopes(" a  b ", []string{"c"}))
	assert.Equal(t, "c d", scopes("", []string{"c", "{{secret:x}}", "d", "two words", ""}))
	assert.Empty(t, scopes("", slices.Repeat([]string{"scope"}, 1000)))
}

func TestSameResource(t *testing.T) {
	assert.True(t, sameResource("https://a.example/mcp", "https://a.example/mcp"))
	assert.True(t, sameResource("https://a.example/", "https://a.example"))
	assert.False(t, sameResource("https://a.example/mcp/", "https://a.example/mcp"))
	assert.False(t, sameResource("https://a.example", "https://b.example"))
	assert.False(t, sameResource("", ""))
}
