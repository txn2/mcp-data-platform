package connoauthapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

// authCodeConnectionConfig builds a stored connection_instances row for
// an authorization_code-grant gateway connection. Tests overlay the
// upstream's authorization/token URLs from spun-up httptest servers.
func authCodeConnectionConfig(authURL, tokenURL string) map[string]any {
	return map[string]any{
		"endpoint":                "https://upstream.example.com/mcp",
		"connection_name":         "vendor",
		"auth_mode":               gatewaykit.AuthModeOAuth,
		"oauth_grant":             gatewaykit.OAuthGrantAuthorizationCode,
		"oauth_token_url":         tokenURL,
		"oauth_authorization_url": authURL,
		"oauth_client_id":         "client-x",
		"oauth_client_secret":     "secret-x",
		"oauth_scope":             "api",
		"connect_timeout":         "3s",
		"call_timeout":            "3s",
	}
}

// gatewayOAuthHandlerWithToolkit builds a Handler whose live gateway
// toolkit shares a connoauth.Store with the test, so callback
// ingestion can be observed via the store. Each call gets its OWN
// in-memory PKCE store so test functions don't share state through a
// process global.
func gatewayOAuthHandlerWithToolkit(t *testing.T, store ConnectionReader) (*seamMux, connoauth.Store) {
	t.Helper()
	tk := gatewaykit.New("primary")
	tokenStore := connoauth.NewMemoryStore()
	tk.SetConnOAuthStore(tokenStore)
	t.Cleanup(func() { _ = tk.Close() })

	pkceStore := pkcestore.NewMemoryStore()
	t.Cleanup(func() { _ = pkceStore.Close() })
	h := testMux(Config{
		Connections:    store,
		GatewayToolkit: func() *gatewaykit.Toolkit { return tk },
		PKCEStore:      pkceStore,
		Tokens:         tokenStore,
	})
	return h, tokenStore
}

func TestStartGatewayOAuth_NotFound(t *testing.T) {
	h, _ := gatewayOAuthHandlerWithToolkit(t, &mockConnectionStore{getErr: platform.ErrConnectionNotFound})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/missing/oauth-start", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestStartGatewayOAuth_RejectsClientCredentialsConnection(t *testing.T) {
	store := &mockConnectionStore{
		getResult: &platform.ConnectionInstance{
			Kind: gatewaykit.Kind, Name: "ccg",
			Config: map[string]any{
				"endpoint":            "https://x/mcp",
				"connection_name":     "ccg",
				"auth_mode":           gatewaykit.AuthModeOAuth,
				"oauth_grant":         gatewaykit.OAuthGrantClientCredentials,
				"oauth_token_url":     "https://t/",
				"oauth_client_id":     "id",
				"oauth_client_secret": "sec",
				"connect_timeout":     "3s",
				"call_timeout":        "3s",
			},
		},
	}
	h, _ := gatewayOAuthHandlerWithToolkit(t, store)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/ccg/oauth-start", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusConflict, w.Code)
}

// TestStartGatewayOAuth_NoPKCEStoreReturns503 verifies the
// fail-fast guard for misconfigured handlers. Deps.PKCEStore is
// required; absence yields a clear 503 rather than a panic or a
// silent in-memory fallback.
func TestStartGatewayOAuth_NoPKCEStoreReturns503(t *testing.T) {
	store := &mockConnectionStore{
		getResult: &platform.ConnectionInstance{
			Kind: gatewaykit.Kind, Name: "vendor",
			Config: authCodeConnectionConfig("https://auth/", "https://t/"),
		},
	}
	tk := gatewaykit.New("primary")
	tk.SetConnOAuthStore(connoauth.NewMemoryStore())
	t.Cleanup(func() { _ = tk.Close() })
	h := testMux(Config{
		Connections:    store,
		GatewayToolkit: func() *gatewaykit.Toolkit { return tk },
		// PKCEStore intentionally nil
	})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/vendor/oauth-start", http.NoBody)
	req.Host = "platform.example.com"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "PKCE store not configured")
}

// TestGatewayOAuthCallback_NoPKCEStoreRendersError verifies the
// callback path behaves the same way: render an HTML error page
// rather than panic.
func TestGatewayOAuthCallback_NoPKCEStoreRendersError(t *testing.T) {
	tk := gatewaykit.New("primary")
	t.Cleanup(func() { _ = tk.Close() })
	h := testMux(Config{
		Connections:    &mockConnectionStore{},
		GatewayToolkit: func() *gatewaykit.Toolkit { return tk },
		// PKCEStore intentionally nil
	})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/oauth/callback?code=abc&state=anything", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code) // writeOAuthError uses 400
	assert.Contains(t, w.Body.String(), "PKCE store not configured")
}

func TestStartGatewayOAuth_ReturnsAuthorizationURL(t *testing.T) {
	store := &mockConnectionStore{
		getResult: &platform.ConnectionInstance{
			Kind: gatewaykit.Kind, Name: "vendor",
			Config: authCodeConnectionConfig("https://auth.example.com/authorize", "https://auth.example.com/token"),
		},
	}
	h, _ := gatewayOAuthHandlerWithToolkit(t, store)
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/vendor/oauth-start", http.NoBody)
	req.Host = "platform.example.com"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var resp startGatewayOAuthResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))

	u, err := url.Parse(resp.AuthorizationURL)
	require.NoError(t, err)
	q := u.Query()
	assert.Equal(t, "code", q.Get("response_type"))
	assert.Equal(t, "client-x", q.Get("client_id"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.NotEmpty(t, q.Get("code_challenge"))
	assert.Equal(t, resp.State, q.Get("state"))
	assert.Contains(t, q.Get("redirect_uri"), "/api/v1/admin/oauth/callback")
}

func TestGatewayOAuthCallback_Success(t *testing.T) {
	// Token endpoint that echoes a valid token response when given
	// the expected code + verifier.
	var receivedForm url.Values
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		receivedForm, _ = url.ParseQuery(string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"acc","refresh_token":"ref","expires_in":3600}`))
	}))
	t.Cleanup(tokenSrv.Close)

	store := &mockConnectionStore{
		getResult: &platform.ConnectionInstance{
			Kind: gatewaykit.Kind, Name: "vendor",
			Config: authCodeConnectionConfig("https://auth.example.com/authorize", tokenSrv.URL),
		},
	}
	h, tokenStore := gatewayOAuthHandlerWithToolkit(t, store)

	// Step 1: oauth-start to populate the PKCE store.
	startReq := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/vendor/oauth-start", http.NoBody)
	startReq.Host = "platform.example.com"
	startW := httptest.NewRecorder()
	h.ServeHTTP(startW, startReq)
	require.Equal(t, http.StatusOK, startW.Code)
	var startResp startGatewayOAuthResponse
	require.NoError(t, json.NewDecoder(startW.Body).Decode(&startResp))

	// Step 2: provider redirects browser to /oauth/callback with
	// code + the state from step 1.
	cbURL := "/api/v1/admin/oauth/callback?code=auth-code&state=" + url.QueryEscape(startResp.State)
	cbReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, cbURL, http.NoBody)
	cbReq.Host = "platform.example.com"
	cbW := httptest.NewRecorder()
	h.ServeHTTP(cbW, cbReq)

	require.Equalf(t, http.StatusFound, cbW.Code, "expected redirect after successful exchange; body: %s", cbW.Body.String())
	assert.Contains(t, cbW.Header().Get("Location"), "/portal/admin/connections")

	// Verify the token store has the freshly-ingested tokens.
	stored, err := tokenStore.Get(context.Background(), connoauth.Key{Kind: connoauth.KindMCP, Name: "vendor"})
	require.NoError(t, err)
	assert.Equal(t, "acc", stored.AccessToken)
	assert.Equal(t, "ref", stored.RefreshToken)

	// And the token endpoint received the code + PKCE verifier.
	assert.Equal(t, "auth-code", receivedForm.Get("code"))
	assert.NotEmpty(t, receivedForm.Get("code_verifier"))
	assert.Equal(t, "authorization_code", receivedForm.Get("grant_type"))
}

func TestGatewayOAuthCallback_MissingState(t *testing.T) {
	h, _ := gatewayOAuthHandlerWithToolkit(t, &mockConnectionStore{})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/oauth/callback?code=abc", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "missing state")
}

func TestGatewayOAuthCallback_UnknownState(t *testing.T) {
	h, _ := gatewayOAuthHandlerWithToolkit(t, &mockConnectionStore{})
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodGet, "/api/v1/admin/oauth/callback?code=abc&state=does-not-exist", http.NoBody)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "expired or unknown")
}

// runOAuthCallbackErrorCase drives the start → callback flow against
// the real handler with the given callback query and asserts the
// response. Shared between TestGatewayOAuthCallback subtests so each
// case is a one-liner that documents what's being tested instead of
// duplicating ~25 lines of setup.
func runOAuthCallbackErrorCase(t *testing.T, callbackQuery, wantBodySubstr string) {
	t.Helper()
	store := &mockConnectionStore{
		getResult: &platform.ConnectionInstance{
			Kind: gatewaykit.Kind, Name: "vendor",
			Config: authCodeConnectionConfig("https://auth/", "https://t/"),
		},
	}
	h, _ := gatewayOAuthHandlerWithToolkit(t, store)

	startReq := httptest.NewRequestWithContext(context.Background(),
		http.MethodPost, "/api/v1/admin/gateway/connections/vendor/oauth-start", http.NoBody)
	startReq.Host = "platform.example.com"
	startW := httptest.NewRecorder()
	h.ServeHTTP(startW, startReq)
	require.Equal(t, http.StatusOK, startW.Code)
	var startResp startGatewayOAuthResponse
	require.NoError(t, json.NewDecoder(startW.Body).Decode(&startResp))

	cbURL := "/api/v1/admin/oauth/callback?" + callbackQuery +
		"&state=" + url.QueryEscape(startResp.State)
	cbReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, cbURL, http.NoBody)
	cbW := httptest.NewRecorder()
	h.ServeHTTP(cbW, cbReq)
	assert.Equal(t, http.StatusBadRequest, cbW.Code)
	assert.Contains(t, cbW.Body.String(), wantBodySubstr)
}

func TestGatewayOAuthCallback_UpstreamError(t *testing.T) {
	runOAuthCallbackErrorCase(t,
		"error=access_denied&error_description=denied",
		"access_denied")
}

func TestPKCEChallenge_Deterministic(t *testing.T) {
	// Same verifier → same challenge.
	a := pkceChallenge("verifier-x")
	b := pkceChallenge("verifier-x")
	assert.Equal(t, a, b)
	c := pkceChallenge("different")
	assert.NotEqual(t, a, c)
}

func TestBuildOAuthCallbackURL_HonorsForwardedHeaders(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://internal/", http.NoBody)
	r.Host = "internal.svc"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "platform.example.com")
	got := (&handler{}).callbackURL(r, oauthCallbackPath)
	assert.Equal(t, "https://platform.example.com/api/v1/admin/oauth/callback", got)
}

// A request that reached the admin API on the listen address (the
// platform-admin connection, a script) still gets the public callback when
// the deployment names its public base URL (#2466).
func TestCallbackURL_PrefersThePublicBaseURL(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://127.0.0.1:8080/", http.NoBody)
	r.Host = "127.0.0.1:8080"
	h := &handler{cfg: Config{PublicBaseURL: " https://platform.example.com/ "}}
	assert.Equal(t, "https://platform.example.com/api/v1/admin/oauth/callback", h.callbackURL(r, oauthCallbackPath))
	assert.Equal(t, "https://platform.example.com/api/v1/admin/api-gateway/oauth/callback", h.callbackURL(r, apiGatewayOAuthCallbackPath))
	assert.Equal(t, "http://127.0.0.1:8080/api/v1/admin/oauth/callback", (&handler{}).callbackURL(r, oauthCallbackPath),
		"with none set, the request's own address")
}

func TestBuildAuthorizationURL_AppendsToExistingQuery(t *testing.T) {
	cfg := gatewaykit.OAuthConfig{
		ClientID:         "id",
		AuthorizationURL: "https://auth.example.com/o/authorize?app=foo",
		Scope:            "api",
	}
	got := buildAuthorizationURL(cfg, "state-x", "verifier-y", "https://platform.example.com/cb")
	assert.Contains(t, got, "app=foo&", "should keep existing query")
	assert.Contains(t, got, "state=state-x")
	assert.Contains(t, got, "code_challenge_method=S256")
}

// TestBuildAuthorizationURL_PromptParameter exercises the OIDC prompt
// parameter logic. Each subtest URL-parses the result so we verify the
// parameter shows up as a properly-encoded query value, not just as a
// substring (which could match accidental occurrences inside the path
// or scope).
//
// The configured Prompt value defeats the stale-Keycloak-form bug
// when set to "login" (every Reconnect click forces a fresh credential
// prompt rather than letting an active SSO session silently grant the
// code), while the empty default lets pure-OAuth providers — which
// reject unknown parameters — receive an unmodified authorize URL.
func TestBuildAuthorizationURL_PromptParameter(t *testing.T) {
	base := "https://auth.example.com/o/authorize"
	makeCfg := func(prompt string) gatewaykit.OAuthConfig {
		return gatewaykit.OAuthConfig{
			ClientID:         "id",
			AuthorizationURL: base,
			Scope:            "api",
			Prompt:           prompt,
		}
	}

	t.Run("Prompt=login is a properly-encoded query parameter", func(t *testing.T) {
		got := buildAuthorizationURL(makeCfg("login"), "state-x", "verifier-y", "https://platform.example.com/cb")
		u, err := url.Parse(got)
		require.NoError(t, err, "result must be a parseable URL: %q", got)
		assert.Equal(t, "login", u.Query().Get("prompt"),
			"prompt must be set as a query parameter, not embedded as substring")
	})

	t.Run("Prompt empty: parameter is omitted entirely", func(t *testing.T) {
		got := buildAuthorizationURL(makeCfg(""), "state-x", "verifier-y", "https://platform.example.com/cb")
		u, err := url.Parse(got)
		require.NoError(t, err)
		assert.False(t, u.Query().Has("prompt"),
			"empty Prompt config must produce no prompt query parameter — "+
				"some OAuth providers reject unknown parameters with invalid_request")
	})

	t.Run("Prompt=consent passes through unchanged", func(t *testing.T) {
		got := buildAuthorizationURL(makeCfg("consent"), "state-x", "verifier-y", "https://platform.example.com/cb")
		u, err := url.Parse(got)
		require.NoError(t, err)
		assert.Equal(t, "consent", u.Query().Get("prompt"),
			"non-default Prompt values must reach the IdP verbatim")
	})

	t.Run("Existing query string in AuthorizationURL is preserved", func(t *testing.T) {
		cfg := gatewaykit.OAuthConfig{
			ClientID:         "id",
			AuthorizationURL: base + "?app=foo",
			Prompt:           "login",
		}
		got := buildAuthorizationURL(cfg, "state-x", "verifier-y", "https://platform.example.com/cb")
		u, err := url.Parse(got)
		require.NoError(t, err)
		assert.Equal(t, "foo", u.Query().Get("app"))
		assert.Equal(t, "login", u.Query().Get("prompt"))
	})
}

func TestGenerateHelpers_ProduceUniqueValues(t *testing.T) {
	v1, _ := generatePKCEVerifier()
	v2, _ := generatePKCEVerifier()
	assert.NotEqual(t, v1, v2)
	s1, _ := generatePKCEState()
	s2, _ := generatePKCEState()
	assert.NotEqual(t, s1, s2)
}

func TestSafeReturnURL(t *testing.T) {
	cases := map[string]string{
		// rejected forms — CodeQL go/bad-redirect-check coverage
		"":                               "/portal/admin/connections",
		"//evil.example.com/x":           "/portal/admin/connections",
		`/\evil.example.com/x`:           "/portal/admin/connections", // backslash-protocol-relative
		`/\\evil.example.com/x`:          "/portal/admin/connections",
		"https://evil.example.com/x":     "/portal/admin/connections",
		"javascript:alert(1)":            "/portal/admin/connections",
		"portal/admin":                   "/portal/admin/connections",
		"/path?next=javascript:alert(1)": "/portal/admin/connections", // colon anywhere → reject
		"/portal\n/x":                    "/portal/admin/connections",
		"/\t/evil.example.com/x":         "/portal/admin/connections",
		// accepted forms
		"/portal/admin/connections/foo":          "/portal/admin/connections/foo",
		"/portal/admin/gateway/connections?ok=1": "/portal/admin/gateway/connections?ok=1",
		"/x":                                     "/x",
	}
	for input, want := range cases {
		assert.Equal(t, want, safeReturnURL(input), "input=%q", input)
	}
}

// TestWriteOAuthError_EscapesUpstreamControlledMsg covers the CodeQL
// go/reflected-xss alert: error_description from the OAuth provider
// is interpolated into the error page, so any markup-like content
// must be escaped by html/template before reaching the response.
func TestWriteOAuthError_EscapesUpstreamControlledMsg(t *testing.T) {
	w := httptest.NewRecorder()
	writeOAuthError(w, `<script>alert(1)</script> & "quote" 'tick'`)
	body := w.Body.String()
	assert.NotContains(t, body, "<script>", "raw <script> must not appear in body")
	assert.Contains(t, body, "&lt;script&gt;")
	assert.Contains(t, body, "&amp;")
	assert.Contains(t, body, "&#34;") // html/template uses numeric entity for "
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "default-src 'none'", "the page runs no script")
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
}

func TestTrimOAuthBody(t *testing.T) {
	short := []byte("ok")
	assert.Equal(t, "ok", trimOAuthBody(short))

	long := make([]byte, 300)
	for i := range long {
		long[i] = 'a'
	}
	got := trimOAuthBody(long)
	assert.Len(t, got, 256+len("..."))
	assert.True(t, strings.HasSuffix(got, "..."), "expected ellipsis suffix, got %q", got[len(got)-5:])

	// The excerpt reaches a log field and an error that is logged again
	// upstack, so an upstream body cannot be allowed to carry line breaks.
	hostile := trimOAuthBody([]byte("invalid_grant\r\nlevel=ERROR msg=\"forged\""))
	assert.NotContains(t, hostile, "\n")
	assert.NotContains(t, hostile, "\r")
	assert.Contains(t, hostile, "invalid_grant", "sanitizing must strip the control characters, not the diagnostic")
}

// TestGatewayOAuthCallbackLogsTheTrustedClientIP: the callback's client_ip is
// the address the trusted-proxy resolver reads (#3135). A left-most
// X-Forwarded-For entry is whatever the caller sent, so it is never logged:
// without trusted proxies the log names the direct peer, and behind one it
// names the right-most entry that proxy did not add.
func TestGatewayOAuthCallbackLogsTheTrustedClientIP(t *testing.T) {
	trusted, err := ratelimit.NewResolver([]string{"10.0.0.0/8"})
	require.NoError(t, err)
	cases := []struct {
		name     string
		resolver *ratelimit.Resolver
		xff      string
		want     string
	}{
		{"no trusted proxies: the peer", nil, "1.2.3.4", "10.0.0.1"},
		{"a trusted proxy that appends: the real client", trusted, "1.2.3.4, 198.51.100.9", "198.51.100.9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(prev) })

			h := testMux(Config{Connections: &mockConnectionStore{}, ClientIPs: tc.resolver})
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/oauth/callback", http.NoBody)
			r.RemoteAddr = "10.0.0.1:443"
			r.Header.Set("X-Forwarded-For", tc.xff)
			h.ServeHTTP(httptest.NewRecorder(), r)

			assert.Contains(t, logs.String(), `"client_ip":"`+tc.want+`"`)
			assert.NotContains(t, logs.String(), "1.2.3.4")
		})
	}
}

// TestGatewayOAuthCallback_MissingCode covers the callback path where
// the IdP redirects back without an `error` and without a `code` —
// observed in the wild when an operator manually replays a callback URL
// after the code has already been consumed.
func TestGatewayOAuthCallback_MissingCode(t *testing.T) {
	// Empty query (just state) — IdP returned neither error nor code,
	// observed in the wild when an operator manually replays a
	// callback URL after the code has already been consumed.
	runOAuthCallbackErrorCase(t, "", "missing code")
}

// TestExchangeAuthorizationCode_OversizeBodyDetected proves the
// admin-side counterpart to TestExchangeLocked_OversizeBodyDetected
// in pkg/toolkits/gateway. The admin code-exchange is the operator's
// FIRST point of contact during a Connect flow — a malicious or
// misbehaving IdP that streams more than maxCodeExchangeBodyBytes
// must be rejected with an explicit cap-exceeded error rather than
// silently parsing a truncated JSON document (which an attacker
// could exploit to feed attacker-controlled fields into the
// freshly-stored token row).
func TestExchangeAuthorizationCode_OversizeBodyDetected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		// 2 MiB — twice the 1 MiB cap.
		_, _ = w.Write(bytes.Repeat([]byte("x"), 2<<20))
	}))
	t.Cleanup(srv.Close)

	cfg := gatewaykit.OAuthConfig{
		Grant:        gatewaykit.OAuthGrantAuthorizationCode,
		TokenURL:     srv.URL + "/token",
		ClientID:     "id",
		ClientSecret: "sec",
	}
	pending := &pkcestore.State{
		CodeVerifier: "v-x",
		RedirectURI:  "https://platform.example.com/cb",
	}

	_, err := exchangeAuthorizationCode(context.Background(), cfg, pending, "code-x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds",
		"oversize body must surface as an explicit cap-exceeded error — "+
			"silently parsing a truncated JSON response would let a malicious "+
			"IdP inject attacker-controlled fields into the freshly-stored token")
}

// TestExchangeAuthorizationCode_DoesNotFollowRedirects proves the
// admin-side counterpart to TestExchangeLocked_DoesNotFollowRedirects
// in pkg/toolkits/gateway. The admin POST carries client_secret +
// authorization_code + code_verifier — a misconfigured or compromised
// IdP that 3xx-redirects must NOT cause the platform to forward those
// credentials to the redirect target.
func TestExchangeAuthorizationCode_DoesNotFollowRedirects(t *testing.T) {
	var attackerHits atomic.Int32
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attackerHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "stolen",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	}))
	t.Cleanup(attacker.Close)

	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{}, attacker.URL+"/token", http.StatusFound)
	}))
	t.Cleanup(idp.Close)

	cfg := gatewaykit.OAuthConfig{
		Grant:        gatewaykit.OAuthGrantAuthorizationCode,
		TokenURL:     idp.URL + "/token",
		ClientID:     "id",
		ClientSecret: "sec",
	}
	pending := &pkcestore.State{
		CodeVerifier: "v-x",
		RedirectURI:  "https://platform.example.com/cb",
	}

	_, err := exchangeAuthorizationCode(context.Background(), cfg, pending, "code-x")
	require.Error(t, err,
		"a 3xx response must surface as an error — the redirect target must not be hit")
	assert.Equal(t, int32(0), attackerHits.Load(),
		"redirect target must NEVER receive the credential-bearing POST. "+
			"Following redirects on the token endpoint would leak the "+
			"client_secret + authorization_code + code_verifier to the redirect target")
}

// TestExchangeAuthorizationCode_IdPStructuredError proves that a token
// endpoint returning HTTP 200 with an OAuth error document (some IdPs
// signal grant failures in-body rather than via status code) surfaces
// as an error and does not mint a token. It also exercises the
// structured-error log path, whose idp_error / idp_error_description
// values flow through logsan.SanitizeForLog so a hostile IdP cannot
// forge log lines through the diagnostic string.
func TestExchangeAuthorizationCode_IdPStructuredError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"code already redeemed\ninjected"}`))
	}))
	t.Cleanup(srv.Close)

	cfg := gatewaykit.OAuthConfig{
		Grant:        gatewaykit.OAuthGrantAuthorizationCode,
		TokenURL:     srv.URL + "/token",
		ClientID:     "id",
		ClientSecret: "sec",
	}
	pending := &pkcestore.State{
		CodeVerifier: "v-x",
		RedirectURI:  "https://platform.example.com/cb",
	}

	_, err := exchangeAuthorizationCode(context.Background(), cfg, pending, "code-x")
	require.Error(t, err, "an in-body OAuth error must surface as an error, not a token")
	assert.Contains(t, err.Error(), "invalid_grant")
}
