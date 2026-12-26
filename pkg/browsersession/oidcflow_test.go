package browsersession

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// mockOIDCProvider creates a test OIDC server that returns discovery and token endpoints.
// If idTokenClaims does not contain iss, aud, or exp, they are injected automatically
// using the server URL and test-client defaults.
func mockOIDCProvider(t *testing.T, idTokenClaims map[string]any) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	var serverURL string

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": serverURL + "/auth",
			"token_endpoint":         serverURL + "/token",
			"end_session_endpoint":   serverURL + "/logout",
			"userinfo_endpoint":      serverURL + "/userinfo",
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// Inject standard OIDC claims if not explicitly set by the test.
		claims := make(map[string]any)
		maps.Copy(claims, idTokenClaims)
		if _, ok := claims["iss"]; !ok {
			claims["iss"] = serverURL
		}
		if _, ok := claims["aud"]; !ok {
			claims["aud"] = "test-client"
		}
		if _, ok := claims["exp"]; !ok {
			claims["exp"] = float64(time.Now().Add(time.Hour).Unix())
		}

		// Build a fake id_token (unsigned for testing)
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
		payload, _ := json.Marshal(claims)
		payloadB64 := base64.RawURLEncoding.EncodeToString(payload)
		idToken := header + "." + payloadB64 + ".fakesig"

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-token-value",
			"id_token":     idToken,
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	})

	srv := httptest.NewServer(mux)
	serverURL = srv.URL
	return srv
}

func testFlowConfig(serverURL string) FlowConfig {
	return FlowConfig{
		Issuer:            serverURL,
		ClientID:          "test-client",
		ClientSecret:      "test-secret",
		RedirectURI:       serverURL + "/portal/auth/callback",
		Scopes:            []string{"openid", "profile", "email"},
		RoleClaim:         "realm_access.roles",
		RolePrefix:        "dp_",
		Cookie:            CookieConfig{Key: testKey(), TTL: time.Hour},
		PostLoginRedirect: "/portal/",
	}
}

func TestNewFlowDiscovery(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	if flow.endpoints.AuthorizationEndpoint == "" {
		t.Error("expected AuthorizationEndpoint to be discovered")
	}
	if flow.endpoints.TokenEndpoint == "" {
		t.Error("expected TokenEndpoint to be discovered")
	}
	if flow.endpoints.EndSessionEndpoint == "" {
		t.Error("expected EndSessionEndpoint to be discovered")
	}
}

func TestNewFlowValidation(t *testing.T) {
	key := testKey()
	tests := []struct {
		name string
		cfg  FlowConfig
	}{
		{"missing issuer", FlowConfig{ClientID: "c", RedirectURI: "u", Cookie: CookieConfig{Key: key}}},
		{"missing client_id", FlowConfig{Issuer: "i", RedirectURI: "u", Cookie: CookieConfig{Key: key}}},
		{"missing redirect_uri", FlowConfig{Issuer: "i", ClientID: "c", Cookie: CookieConfig{Key: key}}},
		{"missing signing key", FlowConfig{Issuer: "i", ClientID: "c", RedirectURI: "u"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewFlow(context.Background(), tt.cfg)
			if err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestLoginHandler(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	w := httptest.NewRecorder()

	flow.LoginHandler(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusFound)
	}

	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, srv.URL+"/auth") {
		t.Errorf("redirect location = %q, should start with auth endpoint", loc)
	}

	// Verify redirect URL has required params
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("parsing redirect URL: %v", err)
	}
	q := u.Query()
	if q.Get("response_type") != "code" {
		t.Error("missing response_type=code")
	}
	if q.Get("client_id") != "test-client" {
		t.Error("missing client_id")
	}
	if q.Get("code_challenge_method") != "S256" {
		t.Error("missing code_challenge_method=S256")
	}
	if q.Get("code_challenge") == "" {
		t.Error("missing code_challenge")
	}
	if q.Get("state") == "" {
		t.Error("missing state")
	}

	// Verify state cookie was set
	var stateCookieFound bool
	for _, c := range resp.Cookies() {
		if c.Name == stateCookieName {
			stateCookieFound = true
			if !c.HttpOnly {
				t.Error("state cookie should be HttpOnly")
			}
		}
	}
	if !stateCookieFound {
		t.Error("state cookie not set")
	}
}

func TestCallbackHandler(t *testing.T) {
	claims := map[string]any{
		"sub":   "user-42",
		"email": "user@example.com",
		"realm_access": map[string]any{
			"roles": []any{"dp_admin", "dp_analyst", "other"},
		},
	}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	// First, simulate the login to get state cookie
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)

	loginResp := loginW.Result()
	loc, _ := url.Parse(loginResp.Header.Get("Location"))
	state := loc.Query().Get("state")

	// Get state cookie
	var stateCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("no state cookie from login")
	}

	// Simulate callback with code and state
	callbackURL := "/portal/auth/callback?code=auth-code&state=" + state
	callbackReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, callbackURL, http.NoBody)
	callbackReq.AddCookie(stateCookie)
	callbackW := httptest.NewRecorder()

	flow.CallbackHandler(callbackW, callbackReq)

	callbackResp := callbackW.Result()
	if callbackResp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", callbackResp.StatusCode, http.StatusFound)
	}

	if callbackResp.Header.Get("Location") != "/portal/" {
		t.Errorf("redirect = %q, want /portal/", callbackResp.Header.Get("Location"))
	}

	// Verify session cookie was set
	var sessionCookie *http.Cookie
	for _, c := range callbackResp.Cookies() {
		if c.Name == DefaultCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("session cookie not set")
	}

	// Verify session cookie content
	sessionClaims, err := VerifySession(sessionCookie.Value, cfg.Cookie.Key)
	if err != nil {
		t.Fatalf("VerifySession: %v", err)
	}
	if sessionClaims.UserID != "user-42" {
		t.Errorf("UserID = %q, want %q", sessionClaims.UserID, "user-42")
	}
	if sessionClaims.Email != "user@example.com" {
		t.Errorf("Email = %q, want %q", sessionClaims.Email, "user@example.com")
	}
	// Roles should be filtered by dp_ prefix but keep the full role name
	if len(sessionClaims.Roles) != 2 || sessionClaims.Roles[0] != "dp_admin" || sessionClaims.Roles[1] != "dp_analyst" {
		t.Errorf("Roles = %v, want [dp_admin dp_analyst]", sessionClaims.Roles)
	}
}

func TestCallbackHandlerObservesLogin(t *testing.T) {
	claims := map[string]any{
		"sub":          "user-42",
		"email":        "user@example.com",
		"given_name":   "Marcus",
		"family_name":  "Johnson",
		"realm_access": map[string]any{"roles": []any{"dp_analyst"}},
	}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	var gotEmail, gotFirst, gotLast, gotSubject string
	var gotRoles []string
	cfg.OnLogin = func(email, first, last, subject string, roles []string, _ *bool) {
		gotEmail, gotFirst, gotLast, gotSubject, gotRoles = email, first, last, subject, roles
	}

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}
	// A hook added after the flow is built sees the address too (#2092).
	var signedIn string
	flow.AfterSignIn(func(_ context.Context, email string) { signedIn = email })

	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)
	loginResp := loginW.Result()
	loc, _ := url.Parse(loginResp.Header.Get("Location"))
	state := loc.Query().Get("state")

	var stateCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("no state cookie from login")
	}

	callbackReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/portal/auth/callback?code=auth-code&state="+state, http.NoBody)
	callbackReq.AddCookie(stateCookie)
	callbackW := httptest.NewRecorder()
	flow.CallbackHandler(callbackW, callbackReq)

	if callbackW.Result().StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", callbackW.Result().StatusCode, http.StatusFound)
	}
	if signedIn != "user@example.com" {
		t.Errorf("AfterSignIn got %q, want user@example.com", signedIn)
	}
	if gotEmail != "user@example.com" || gotFirst != "Marcus" || gotLast != "Johnson" {
		t.Errorf("OnLogin got (%q, %q, %q), want (user@example.com, Marcus, Johnson)", gotEmail, gotFirst, gotLast)
	}
	// The subject and roles reach the observer too: somebody who only ever
	// signs in through the portal never passes the token authenticator, so
	// this is the only place the platform learns what they authenticate as and
	// what they may reach -- which is what a key issued against their account
	// resolves through (#1759).
	if gotSubject != "user-42" {
		t.Errorf("OnLogin subject = %q, want user-42", gotSubject)
	}
	// The prefix is kept, as the MCP auth path keeps it, so the role set
	// recorded for a person is the one their token sessions carry.
	if len(gotRoles) != 1 || gotRoles[0] != "dp_analyst" {
		t.Errorf("OnLogin roles = %v, want [dp_analyst]", gotRoles)
	}
}

func TestExtractName(t *testing.T) {
	tests := []struct {
		name        string
		claims      map[string]any
		first, last string
	}{
		{"given/family", map[string]any{"given_name": "Marcus", "family_name": "Johnson"}, "Marcus", "Johnson"},
		{"full name two parts", map[string]any{"name": "Dana Lee"}, "Dana", "Lee"},
		{"full name one part", map[string]any{"name": "Cher"}, "Cher", ""},
		{"full name three parts", map[string]any{"name": "Mary Jane Watson"}, "Mary", "Jane Watson"},
		{"empty", map[string]any{}, "", ""},
		{"given only", map[string]any{"given_name": "Marcus"}, "Marcus", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first, last := extractName(tt.claims)
			if first != tt.first || last != tt.last {
				t.Errorf("got (%q, %q), want (%q, %q)", first, last, tt.first, tt.last)
			}
		})
	}
}

func TestCallbackHandlerErrorParam(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/portal/auth/callback?error=access_denied&error_description=user+canceled", http.NoBody)
	w := httptest.NewRecorder()

	flow.CallbackHandler(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "error=access_denied") {
		t.Errorf("redirect should contain error param, got %q", loc)
	}
}

func TestCallbackHandlerMissingCode(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/callback?state=abc", http.NoBody)
	w := httptest.NewRecorder()

	flow.CallbackHandler(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "error=invalid_request") {
		t.Errorf("redirect should contain error=invalid_request, got %q", loc)
	}
}

func TestCallbackHandlerMissingStateCookie(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/callback?code=abc&state=xyz", http.NoBody)
	w := httptest.NewRecorder()

	flow.CallbackHandler(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "error=invalid_state") {
		t.Errorf("redirect should contain error=invalid_state, got %q", loc)
	}
}

func TestCallbackHandlerStateMismatch(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	// Login to get a valid state cookie
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)

	var stateCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}

	// Callback with a different state value
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/callback?code=abc&state=wrong", http.NoBody)
	req.AddCookie(stateCookie)
	w := httptest.NewRecorder()

	flow.CallbackHandler(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "error=invalid_state") {
		t.Errorf("redirect should contain error=invalid_state, got %q", loc)
	}
}

func TestCallbackHandlerBadIDToken(t *testing.T) {
	// Create a mock OIDC provider that returns a malformed id_token.
	mux := http.NewServeMux()
	var serverURL string

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": serverURL + "/auth",
			"token_endpoint":         serverURL + "/token",
			"end_session_endpoint":   serverURL + "/logout",
			"userinfo_endpoint":      serverURL + "/userinfo",
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Return an id_token that is NOT a valid 3-part JWT.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-token",
			"id_token":     "not-a-jwt",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	serverURL = srv.URL

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	// Login to get a valid state cookie + extract state param.
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)

	var stateCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("no state cookie from login")
	}

	// Extract state from redirect URL.
	loc := loginW.Header().Get("Location")
	u, _ := url.Parse(loc)
	state := u.Query().Get("state")

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/portal/auth/callback?code=test-code&state="+state, http.NoBody)
	req.AddCookie(stateCookie)
	w := httptest.NewRecorder()

	flow.CallbackHandler(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	if !strings.Contains(w.Header().Get("Location"), "error=auth_failed") {
		t.Errorf("redirect should contain error=auth_failed, got %q", w.Header().Get("Location"))
	}
}

func TestLogoutHandler(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/logout", http.NoBody)
	w := httptest.NewRecorder()

	flow.LogoutHandler(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusFound)
	}

	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, srv.URL+"/logout") {
		t.Errorf("redirect = %q, should start with end_session_endpoint", loc)
	}

	// Verify session cookie was cleared
	var cleared bool
	for _, c := range resp.Cookies() {
		if c.Name == DefaultCookieName && c.MaxAge == -1 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("session cookie not cleared")
	}
}

func TestLogoutHandlerPostLogoutRedirectFromRequestOrigin(t *testing.T) {
	// LogoutHandler derives post_logout_redirect_uri from the
	// request's scheme + host (X-Forwarded-* takes precedence over
	// r.Host) so a session that arrived at a non-default origin
	// returns to that same origin after Keycloak completes logout.
	// Each candidate origin must be registered on the OIDC client's
	// post.logout.redirect.uris allow-list.
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()
	cfg.PostLogoutRedirect = "https://app.example.com/portal/"

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/logout", http.NoBody)
	req.Header.Set("X-Forwarded-Host", "vite.local:5173")
	req.Header.Set("X-Forwarded-Proto", "http")
	w := httptest.NewRecorder()

	flow.LogoutHandler(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusFound)
	}

	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, srv.URL+"/logout") {
		t.Errorf("redirect = %q, should start with end_session_endpoint", loc)
	}
	parsed, parseErr := url.Parse(loc)
	if parseErr != nil {
		t.Fatalf("invalid redirect URL: %v", parseErr)
	}
	redirectURI := parsed.Query().Get("post_logout_redirect_uri")
	wantRedirect := "http://vite.local:5173" + DefaultPortalPath
	if redirectURI != wantRedirect {
		t.Errorf("post_logout_redirect_uri = %q, want %q", redirectURI, wantRedirect)
	}
}

func TestLogoutHandlerDefaultsPostLogoutToPostLogin(t *testing.T) {
	// When PostLogoutRedirect is empty, it should default to PostLoginRedirect
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()
	// Do NOT set PostLogoutRedirect — should fall back to PostLoginRedirect ("/portal/")

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	if flow.cfg.PostLogoutRedirect != cfg.PostLoginRedirect {
		t.Errorf("PostLogoutRedirect = %q, want %q (fallback to PostLoginRedirect)",
			flow.cfg.PostLogoutRedirect, cfg.PostLoginRedirect)
	}
}

func TestLogoutHandlerNoEndSessionIgnoresRequestOrigin(t *testing.T) {
	// When there's no end_session_endpoint, LogoutHandler returns to the
	// trusted configured PostLogoutRedirect and deliberately ignores the
	// request-derived origin. Nothing downstream validates the redirect in
	// this branch (unlike the end_session path, where the OIDC provider checks
	// post_logout_redirect_uri), so honoring a spoofable X-Forwarded-Host here
	// would be an open redirect (G710).
	mux := http.NewServeMux()
	var serverURL string
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": serverURL + "/auth",
			"token_endpoint":         serverURL + "/token",
		})
	})
	srv := httptest.NewServer(mux)
	serverURL = srv.URL
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()
	cfg.PostLogoutRedirect = "https://app.example.com/portal/"

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	// A spoofed X-Forwarded-Host must NOT influence the redirect target.
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/logout", http.NoBody)
	req.Header.Set("X-Forwarded-Host", "evil.example.com")
	req.Header.Set("X-Forwarded-Proto", "http")
	w := httptest.NewRecorder()

	flow.LogoutHandler(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusFound)
	}

	loc := resp.Header.Get("Location")
	wantLoc := "https://app.example.com/portal/" // the configured value, not the header host
	if loc != wantLoc {
		t.Errorf("redirect = %q, want %q", loc, wantLoc)
	}
}

func TestLogoutHandlerNoEndSession(t *testing.T) {
	// Provider without end_session_endpoint
	mux := http.NewServeMux()
	var serverURL string
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": serverURL + "/auth",
			"token_endpoint":         serverURL + "/token",
		})
	})
	srv := httptest.NewServer(mux)
	serverURL = srv.URL
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/logout", http.NoBody)
	w := httptest.NewRecorder()

	flow.LogoutHandler(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusFound)
	}

	// No end_session_endpoint: LogoutHandler returns to the trusted configured
	// PostLogoutRedirect, which defaults to PostLoginRedirect ("/portal/") when
	// unset. The request origin is deliberately not used here (open-redirect
	// hardening, G710).
	wantLoc := cfg.PostLoginRedirect
	if resp.Header.Get("Location") != wantLoc {
		t.Errorf("redirect = %q, want %q", resp.Header.Get("Location"), wantLoc)
	}
}

func TestNewFlowDefaultScopes(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()

	cfg := FlowConfig{
		Issuer:      srv.URL,
		ClientID:    "c",
		RedirectURI: srv.URL + "/cb",
		Cookie:      CookieConfig{Key: testKey()},
		HTTPClient:  srv.Client(),
	}

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	if len(flow.cfg.Scopes) != 3 {
		t.Errorf("default scopes = %v, want 3 scopes", flow.cfg.Scopes)
	}
}

func TestExtractRolesNoRoleClaim(t *testing.T) {
	f := &Flow{cfg: FlowConfig{}}
	roles := f.extractRoles(map[string]any{"sub": "u"})
	if roles != nil {
		t.Errorf("roles = %v, want nil", roles)
	}
}

func TestExtractRolesNoPrefix(t *testing.T) {
	f := &Flow{cfg: FlowConfig{RoleClaim: "roles"}}
	roles := f.extractRoles(map[string]any{
		"roles": []any{"admin", "user"},
	})
	if len(roles) != 2 || roles[0] != "admin" || roles[1] != "user" {
		t.Errorf("roles = %v, want [admin user]", roles)
	}
}

func TestExtractRolesNestedPath(t *testing.T) {
	f := &Flow{cfg: FlowConfig{RoleClaim: "resource.roles", RolePrefix: "app_"}}
	roles := f.extractRoles(map[string]any{
		"resource": map[string]any{
			"roles": []any{"app_admin", "other", "app_user"},
		},
	})
	if len(roles) != 2 || roles[0] != "app_admin" || roles[1] != "app_user" {
		t.Errorf("roles = %v, want [app_admin app_user]", roles)
	}
}

func TestExtractRolesBadPath(t *testing.T) {
	f := &Flow{cfg: FlowConfig{RoleClaim: "nonexistent.path"}}
	roles := f.extractRoles(map[string]any{"sub": "u"})
	if roles != nil {
		t.Errorf("roles = %v, want nil", roles)
	}
}

func TestExtractRolesNonStringValues(t *testing.T) {
	f := &Flow{cfg: FlowConfig{RoleClaim: "roles"}}
	roles := f.extractRoles(map[string]any{
		"roles": []any{"admin", 42, "user", true},
	})
	if len(roles) != 2 || roles[0] != "admin" || roles[1] != "user" {
		t.Errorf("roles = %v, want [admin user]", roles)
	}
}

func TestExtractRolesNotAnArray(t *testing.T) {
	f := &Flow{cfg: FlowConfig{RoleClaim: "roles"}}
	roles := f.extractRoles(map[string]any{
		"roles": "not-an-array",
	})
	if roles != nil {
		t.Errorf("roles = %v, want nil", roles)
	}
}

func TestExtractRolesEmpty(t *testing.T) {
	f := &Flow{cfg: FlowConfig{}}
	roles := f.extractRoles(map[string]any{})
	if roles != nil {
		t.Errorf("roles = %v, want nil", roles)
	}
}

// TestHTTPClientDefault: a flow with no client configured builds one on the
// outbound chain, once, with a timeout; never the process-wide client (#1895).
func TestHTTPClientDefault(t *testing.T) {
	f := &Flow{cfg: FlowConfig{}}
	client := f.httpClient()
	if client == nil || client == http.DefaultClient {
		t.Fatalf("expected a client of the flow's own, got %v", client)
	}
	if client.Timeout != oidcHTTPTimeout {
		t.Errorf("Timeout = %v, want %v", client.Timeout, oidcHTTPTimeout)
	}
	if f.httpClient() != client {
		t.Error("the client is built once")
	}
}

func TestHTTPClientCustom(t *testing.T) {
	custom := &http.Client{Timeout: time.Second}
	f := &Flow{cfg: FlowConfig{HTTPClient: custom}}
	client := f.httpClient()
	if client != custom {
		t.Error("expected custom client")
	}
}

func TestPKCEChallenge(t *testing.T) {
	// Verify S256 challenge is deterministic for same verifier
	verifier := "test-verifier-value"
	c1 := pkceChallenge(verifier)
	c2 := pkceChallenge(verifier)
	if c1 != c2 {
		t.Error("pkceChallenge should be deterministic")
	}
	if c1 == "" {
		t.Error("expected non-empty challenge")
	}
}

func TestRandomString(t *testing.T) {
	s1, err := randomString()
	if err != nil {
		t.Fatalf("randomString: %v", err)
	}
	s2, err := randomString()
	if err != nil {
		t.Fatalf("randomString: %v", err)
	}
	if s1 == s2 {
		t.Error("two random strings should differ")
	}
	if s1 == "" {
		t.Error("expected non-empty string")
	}
}

func TestStateSignVerifyRoundTrip(t *testing.T) {
	cfg := &CookieConfig{Key: testKey()}
	data := "state=abc&verifier=xyz"

	signed, err := signStateData(data, cfg)
	if err != nil {
		t.Fatalf("signStateData: %v", err)
	}

	got, err := verifyStateData(signed, cfg.Key)
	if err != nil {
		t.Fatalf("verifyStateData: %v", err)
	}
	if got != data {
		t.Errorf("data = %q, want %q", got, data)
	}
}

func TestStateVerifyTampered(t *testing.T) {
	cfg := &CookieConfig{Key: testKey()}
	signed, _ := signStateData("data", cfg)

	_, err := verifyStateData(signed+"x", cfg.Key)
	if err == nil {
		t.Fatal("expected error for tampered state")
	}
}

func TestNewFlowDiscoveryFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := FlowConfig{
		Issuer:      srv.URL,
		ClientID:    "c",
		RedirectURI: srv.URL + "/cb",
		Cookie:      CookieConfig{Key: testKey()},
		HTTPClient:  srv.Client(),
	}

	_, err := NewFlow(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected error for failed discovery")
	}
}

func TestNewFlowDiscoveryMissingEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{})
	}))
	defer srv.Close()

	cfg := FlowConfig{
		Issuer:      srv.URL,
		ClientID:    "c",
		RedirectURI: srv.URL + "/cb",
		Cookie:      CookieConfig{Key: testKey()},
		HTTPClient:  srv.Client(),
	}

	_, err := NewFlow(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected error for missing endpoints")
	}
}

func TestCallbackHandlerTokenExchangeFailure(t *testing.T) {
	// Provider that returns error on token exchange
	mux := http.NewServeMux()
	var serverURL string
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": serverURL + "/auth",
			"token_endpoint":         serverURL + "/token",
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})

	srv := httptest.NewServer(mux)
	serverURL = srv.URL
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	// Login to get state
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)

	loc, _ := url.Parse(loginW.Result().Header.Get("Location"))
	state := loc.Query().Get("state")

	var stateCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}

	// Callback
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/callback?code=abc&state="+state, http.NoBody)
	req.AddCookie(stateCookie)
	w := httptest.NewRecorder()

	flow.CallbackHandler(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	if !strings.Contains(w.Header().Get("Location"), "error=auth_failed") {
		t.Errorf("redirect should contain error=auth_failed, got %q", w.Header().Get("Location"))
	}
}

func TestParseIDTokenValidatesIssuer(t *testing.T) {
	f := &Flow{cfg: FlowConfig{Issuer: "https://correct.example.com", ClientID: "c"}}

	claims := map[string]any{
		"sub": "user-1",
		"iss": "https://wrong.example.com",
		"aud": "c",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	payload, _ := json.Marshal(claims)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	idToken := header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"

	_, err := f.parseIDToken(idToken)
	if err == nil {
		t.Fatal("expected error for issuer mismatch")
	}
	if !strings.Contains(err.Error(), "issuer") {
		t.Errorf("error should mention issuer, got: %v", err)
	}
}

func TestParseIDTokenValidatesAudience(t *testing.T) {
	f := &Flow{cfg: FlowConfig{Issuer: "https://issuer.example.com", ClientID: "my-client"}}

	claims := map[string]any{
		"sub": "user-1",
		"iss": "https://issuer.example.com",
		"aud": "wrong-client",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	payload, _ := json.Marshal(claims)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	idToken := header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"

	_, err := f.parseIDToken(idToken)
	if err == nil {
		t.Fatal("expected error for audience mismatch")
	}
	if !strings.Contains(err.Error(), "audience") {
		t.Errorf("error should mention audience, got: %v", err)
	}
}

func TestParseIDTokenValidatesAudienceArray(t *testing.T) {
	f := &Flow{cfg: FlowConfig{Issuer: "https://issuer.example.com", ClientID: "my-client"}}

	// aud as array containing the client_id — should succeed
	claims := map[string]any{
		"sub": "user-1",
		"iss": "https://issuer.example.com",
		"aud": []any{"other-client", "my-client"},
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	payload, _ := json.Marshal(claims)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	idToken := header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"

	sc, err := f.parseIDToken(idToken)
	if err != nil {
		t.Fatalf("expected success for audience array containing client_id, got: %v", err)
	}
	if sc.UserID != "user-1" {
		t.Errorf("UserID = %q, want %q", sc.UserID, "user-1")
	}

	// aud as array NOT containing the client_id — should fail
	claims["aud"] = []any{"other-client", "another-client"}
	payload, _ = json.Marshal(claims)
	idToken = header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"

	_, err = f.parseIDToken(idToken)
	if err == nil {
		t.Fatal("expected error for audience array not containing client_id")
	}
}

func TestParseIDTokenValidatesExpiration(t *testing.T) {
	f := &Flow{cfg: FlowConfig{Issuer: "https://issuer.example.com", ClientID: "c"}}

	claims := map[string]any{
		"sub": "user-1",
		"iss": "https://issuer.example.com",
		"aud": "c",
		"exp": float64(time.Now().Add(-time.Hour).Unix()), // expired 1 hour ago
	}
	payload, _ := json.Marshal(claims)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	idToken := header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"

	_, err := f.parseIDToken(idToken)
	if err == nil {
		t.Fatal("expected error for expired token")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("error should mention expired, got: %v", err)
	}
}

func TestParseIDTokenMissingClaims(t *testing.T) {
	tests := []struct {
		name   string
		claims map[string]any
		errMsg string
	}{
		{
			name:   "missing iss",
			claims: map[string]any{"sub": "u", "aud": "c", "exp": float64(time.Now().Add(time.Hour).Unix())},
			errMsg: "iss",
		},
		{
			name:   "missing aud",
			claims: map[string]any{"sub": "u", "iss": "https://issuer.example.com", "exp": float64(time.Now().Add(time.Hour).Unix())},
			errMsg: "aud",
		},
		{
			name:   "missing exp",
			claims: map[string]any{"sub": "u", "iss": "https://issuer.example.com", "aud": "c"},
			errMsg: "exp",
		},
	}

	f := &Flow{cfg: FlowConfig{Issuer: "https://issuer.example.com", ClientID: "c"}}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload, _ := json.Marshal(tt.claims)
			idToken := header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"

			_, err := f.parseIDToken(idToken)
			if err == nil {
				t.Fatalf("expected error for %s", tt.name)
			}
			if !strings.Contains(err.Error(), tt.errMsg) {
				t.Errorf("error should mention %q, got: %v", tt.errMsg, err)
			}
		})
	}
}

func TestLogoutHandlerWithIDTokenHint(t *testing.T) {
	claims := map[string]any{
		"sub":   "user-42",
		"email": "user@example.com",
		"realm_access": map[string]any{
			"roles": []any{"dp_admin"},
		},
	}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	// Complete a full login to get a session cookie with id_token stored.
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)

	loc, _ := url.Parse(loginW.Result().Header.Get("Location"))
	state := loc.Query().Get("state")

	var stateCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}

	callbackURL := "/portal/auth/callback?code=auth-code&state=" + state
	callbackReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, callbackURL, http.NoBody)
	callbackReq.AddCookie(stateCookie)
	callbackW := httptest.NewRecorder()
	flow.CallbackHandler(callbackW, callbackReq)

	// Get the session cookie from the callback response.
	var sessionCookie *http.Cookie
	for _, c := range callbackW.Result().Cookies() {
		if c.Name == DefaultCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("no session cookie from callback")
	}

	// Now logout WITH the session cookie — should include id_token_hint.
	logoutReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/logout", http.NoBody)
	logoutReq.AddCookie(sessionCookie)
	logoutW := httptest.NewRecorder()

	flow.LogoutHandler(logoutW, logoutReq)

	logoutResp := logoutW.Result()
	if logoutResp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", logoutResp.StatusCode, http.StatusFound)
	}

	logoutLoc := logoutResp.Header.Get("Location")
	if !strings.Contains(logoutLoc, "id_token_hint=") {
		t.Error("logout redirect should contain id_token_hint")
	}
}

func TestRedirectWithError(t *testing.T) {
	f := &Flow{cfg: FlowConfig{PostLoginRedirect: "/portal/"}}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/callback", http.NoBody)
	w := httptest.NewRecorder()

	f.redirectWithError(w, req, "test_error")

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}
	loc := w.Header().Get("Location")
	if loc != "/portal/?error=test_error" {
		t.Errorf("redirect = %q, want /portal/?error=test_error", loc)
	}
}

// runLoginCallback walks the login → callback round-trip with the given
// login query and returns the callback's Location header. Centralizes
// the cookie-shuttling boilerplate so return_to tests stay focused on
// the behavior under test.
func runLoginCallback(t *testing.T, flow *Flow, loginQuery string) string {
	t.Helper()

	loginPath := "/portal/auth/login"
	if loginQuery != "" {
		loginPath += "?" + loginQuery
	}
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, loginPath, http.NoBody)
	loginW := httptest.NewRecorder()
	flow.LoginHandler(loginW, loginReq)

	loginResp := loginW.Result()
	authURL, err := url.Parse(loginResp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse login redirect: %v", err)
	}
	state := authURL.Query().Get("state")

	var stateCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("no state cookie from login")
	}

	callbackReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/portal/auth/callback?code=auth-code&state="+state, http.NoBody)
	callbackReq.AddCookie(stateCookie)
	callbackW := httptest.NewRecorder()
	flow.CallbackHandler(callbackW, callbackReq)

	return callbackW.Result().Header.Get("Location")
}

func TestCallbackHandlerHonorsReturnTo(t *testing.T) {
	// Operator clicked Connect on a connection settings page after
	// their cookie expired; the SPA bounced them through OIDC with
	// return_to set. They must land back where they were — not at the
	// portal root — or the action is lost.
	claims := map[string]any{"sub": "user-42", "email": "user@example.com"}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	got := runLoginCallback(t, flow, "return_to=%2Fportal%2Fsettings%2Fconnections%2Fvendor")
	if got != "/portal/settings/connections/vendor" {
		t.Errorf("redirect = %q, want /portal/settings/connections/vendor", got)
	}
}

func TestCallbackHandlerReturnToWithQuery(t *testing.T) {
	// return_to includes its own query string (deep link to an OAuth
	// status tab). Round-tripping must preserve it.
	claims := map[string]any{"sub": "user-42", "email": "user@example.com"}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	got := runLoginCallback(t, flow, "return_to="+url.QueryEscape("/portal/settings/connections/vendor?tab=oauth"))
	if got != "/portal/settings/connections/vendor?tab=oauth" {
		t.Errorf("redirect = %q, want /portal/settings/connections/vendor?tab=oauth", got)
	}
}

func TestCallbackHandlerNoReturnToFallsBackToPostLoginRedirect(t *testing.T) {
	// No return_to on the login request → behavior is unchanged from
	// before this feature: callback redirects to PostLoginRedirect.
	claims := map[string]any{"sub": "user-42", "email": "user@example.com"}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	got := runLoginCallback(t, flow, "")
	if got != "/portal/" {
		t.Errorf("redirect = %q, want /portal/", got)
	}
}

func TestCallbackHandlerRejectsHostileReturnTo(t *testing.T) {
	// Each hostile return_to must be dropped at login time, so the
	// callback falls back to PostLoginRedirect. This guarantees the
	// login endpoint cannot be weaponized as an open redirect even if
	// a phishing email puts the value in front of an operator.
	cases := []struct {
		name      string
		returnTo  string
		wantBlock bool // true ⇒ must redirect to "/portal/"
	}{
		{"absolute_http", "http://evil.com/path", true},
		{"absolute_https", "https://evil.com/path", true},
		{"scheme_relative", "//evil.com/path", true},
		{"backslash_variant", "/\\evil.com/path", true},
		{"javascript_scheme", "javascript:alert(1)", true},
		{"data_scheme", "data:text/html,<script>", true},
		{"empty", "", true},
		{"plain_relative_no_leading_slash", "portal/foo", true},
		{"site_relative_root", "/portal/settings", false},
		{"site_relative_with_query", "/portal/settings?tab=oauth", false},
	}

	claims := map[string]any{"sub": "user-42", "email": "user@example.com"}
	srv := mockOIDCProvider(t, claims)
	defer srv.Close()

	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()

	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			query := ""
			if tc.returnTo != "" {
				query = "return_to=" + url.QueryEscape(tc.returnTo)
			}
			got := runLoginCallback(t, flow, query)
			if tc.wantBlock {
				if got != "/portal/" {
					t.Errorf("hostile return_to %q leaked through: redirect = %q", tc.returnTo, got)
				}
			} else {
				if got != tc.returnTo {
					t.Errorf("benign return_to %q dropped: redirect = %q", tc.returnTo, got)
				}
			}
		})
	}
}

func TestSanitizeReturnTo(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/", "/"},
		{"/portal/foo", "/portal/foo"},
		{"/portal/foo?bar=baz#frag", "/portal/foo?bar=baz#frag"},
		{"//evil.com", ""},
		{"/\\evil.com", ""},
		{"http://evil.com", ""},
		{"https://evil.com/path", ""},
		{"javascript:alert(1)", ""},
		{"portal/foo", ""},
		{"./portal", ""},
	}
	for _, tc := range cases {
		got := sanitizeReturnTo(tc.in)
		if got != tc.want {
			t.Errorf("sanitizeReturnTo(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEmailVerifiedClaim(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  *bool
	}{
		{"absent", nil, nil},
		{"true", true, new(true)},
		{"false", false, new(false)},
		{"the string true, any case", "TRUE", new(true)},
		{"the string false", "false", new(false)},
		{"a string that is neither is not true", "maybe", new(false)},
		{"another type is no statement", 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := map[string]any{}
			if tc.value != nil {
				claims[ClaimEmailVerified] = tc.value
			}
			got := emailVerified(claims)
			switch {
			case (got == nil) != (tc.want == nil):
				t.Fatalf("emailVerified = %v, want %v", got, tc.want)
			case got != nil && *got != *tc.want:
				t.Errorf("emailVerified = %v, want %v", *got, *tc.want)
			}
		})
	}
}

// TestLoginHandler_AnotherAccount is a person who wants to go on as someone
// else (#3535): the provider is asked for a choice, and only for that.
func TestLoginHandler_AnotherAccount(t *testing.T) {
	srv := mockOIDCProvider(t, nil)
	defer srv.Close()
	cfg := testFlowConfig(srv.URL)
	cfg.HTTPClient = srv.Client()
	flow, err := NewFlow(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewFlow: %v", err)
	}
	for query, want := range map[string][2]string{"": {"", ""}, "?prompt=select_account": {"select_account", "0"}, "?prompt=none": {"", ""}} {
		w := httptest.NewRecorder()
		flow.LoginHandler(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login"+query, http.NoBody))
		to, err := url.Parse(w.Header().Get("Location"))
		if err != nil || to.Query().Get("prompt") != want[0] || to.Query().Get("max_age") != want[1] {
			t.Errorf("%q leads to %q (%v)", query, w.Header().Get("Location"), err)
		}
	}
}

// TestLoginHandler_AFailureIsAnsweredByTheHook: a sign-in that cannot begin is
// the text it was, or what OnFailure draws.
func TestLoginHandler_AFailureIsAnsweredByTheHook(t *testing.T) {
	flow := &Flow{}
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/auth/login", http.NoBody)
	w := httptest.NewRecorder()
	flow.fail(w, r, "failed to generate state", errors.New("x"))
	if w.Code != http.StatusInternalServerError || w.Body.String() != "failed to generate state\n" {
		t.Errorf("%d %q", w.Code, w.Body.String())
	}
	flow.OnFailure(func(w http.ResponseWriter, _ *http.Request, _ string, _ error) { w.WriteHeader(http.StatusTeapot) })
	w = httptest.NewRecorder()
	flow.fail(w, r, "failed to generate state", errors.New("x"))
	if w.Code != http.StatusTeapot {
		t.Errorf("the hook was not asked: %d", w.Code)
	}
}
