package gateway

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestParseConfig_Defaults(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"endpoint": "https://upstream.example.com/mcp",
	})
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if cfg.Endpoint != "https://upstream.example.com/mcp" {
		t.Errorf("endpoint: got %q", cfg.Endpoint)
	}
	if cfg.AuthMode != AuthModeNone {
		t.Errorf("auth_mode default: got %q, want %q", cfg.AuthMode, AuthModeNone)
	}
	if cfg.TrustLevel != TrustLevelUntrusted {
		t.Errorf("trust_level default: got %q, want %q", cfg.TrustLevel, TrustLevelUntrusted)
	}
	if cfg.ConnectTimeout != DefaultConnectTimeout {
		t.Errorf("connect_timeout default: got %v, want %v", cfg.ConnectTimeout, DefaultConnectTimeout)
	}
	if cfg.CallTimeout != DefaultCallTimeout {
		t.Errorf("call_timeout default: got %v, want %v", cfg.CallTimeout, DefaultCallTimeout)
	}
}

func TestParseConfig_AllFields(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"endpoint":          "https://upstream.example.com/mcp",
		"auth_mode":         AuthModeBearer,
		"credential":        "secret-token",
		"connection_name":   "crm",
		"connect_timeout":   "5s",
		"call_timeout":      "2m",
		"trust_level":       TrustLevelTrusted,
		"trace_propagation": false,
	})
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if cfg.TracePropagation {
		t.Error("trace_propagation: false must be read (#1895)")
	}
	if cfg.AuthMode != AuthModeBearer || cfg.Credential != "secret-token" {
		t.Errorf("auth fields: got mode=%q cred=%q", cfg.AuthMode, cfg.Credential)
	}
	if cfg.ConnectionName != "crm" {
		t.Errorf("connection_name: got %q", cfg.ConnectionName)
	}
	if cfg.ConnectTimeout != 5*time.Second || cfg.CallTimeout != 2*time.Minute {
		t.Errorf("timeouts: got connect=%v call=%v", cfg.ConnectTimeout, cfg.CallTimeout)
	}
	if cfg.TrustLevel != TrustLevelTrusted {
		t.Errorf("trust_level: got %q", cfg.TrustLevel)
	}
}

// TestParseConfig_TracePropagationDefaultsOn: an mcp connection sends the
// trace headers unless it says not to.
func TestParseConfig_TracePropagationDefaultsOn(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{"endpoint": "https://upstream.example.com/mcp"})
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if !cfg.TracePropagation {
		t.Error("trace_propagation defaults on")
	}
}

func TestParseConfig_NumericTimeouts(t *testing.T) {
	cases := []struct {
		name string
		raw  any
		want time.Duration
	}{
		{"int", 15, 15 * time.Second},
		{"int64", int64(30), 30 * time.Second},
		{"float", 1.5, 1 * time.Second},
		{"duration", 7 * time.Second, 7 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ParseConfig(map[string]any{
				"endpoint":        "https://u.example.com",
				"connect_timeout": tc.raw,
			})
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}
			if cfg.ConnectTimeout != tc.want {
				t.Errorf("got %v, want %v", cfg.ConnectTimeout, tc.want)
			}
		})
	}
}

func TestParseConfig_UnparseableStringTimeoutFallsBackToDefault(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"endpoint":     "https://u.example.com",
		"call_timeout": "not-a-duration",
	})
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if cfg.CallTimeout != DefaultCallTimeout {
		t.Errorf("unparseable timeout should fall back to default, got %v", cfg.CallTimeout)
	}
}

func TestParseConfig_Errors(t *testing.T) {
	cases := []struct {
		name    string
		cfg     map[string]any
		wantMsg string
	}{
		{
			name:    "missing endpoint",
			cfg:     map[string]any{},
			wantMsg: "endpoint is required",
		},
		{
			name: "invalid auth_mode",
			cfg: map[string]any{
				"endpoint":  "https://u.example.com",
				"auth_mode": "kerberos",
			},
			wantMsg: "invalid auth_mode",
		},
		{
			name: "bearer without credential",
			cfg: map[string]any{
				"endpoint":  "https://u.example.com",
				"auth_mode": AuthModeBearer,
			},
			wantMsg: "credential is required",
		},
		{
			name: "api_key without credential",
			cfg: map[string]any{
				"endpoint":  "https://u.example.com",
				"auth_mode": AuthModeAPIKey,
			},
			wantMsg: "credential is required",
		},
		{
			name: "invalid trust_level",
			cfg: map[string]any{
				"endpoint":    "https://u.example.com",
				"trust_level": "maybe",
			},
			wantMsg: "invalid trust_level",
		},
		{
			name: "zero connect_timeout",
			cfg: map[string]any{
				"endpoint":        "https://u.example.com",
				"connect_timeout": "0s",
			},
			wantMsg: "connect_timeout must be positive",
		},
		{
			name: "zero call_timeout",
			cfg: map[string]any{
				"endpoint":     "https://u.example.com",
				"call_timeout": "0s",
			},
			wantMsg: "call_timeout must be positive",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(tc.cfg)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantMsg)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantMsg)
			}
		})
	}
}

// TestParseConfig_NamesEveryProblemByKey holds #3248: an oauth connection with
// nothing else is refused naming endpoint and each missing oauth_* key at
// once, and an invalid value is named by its key, never repeated.
func TestParseConfig_NamesEveryProblemByKey(t *testing.T) {
	_, err := ParseConfig(map[string]any{"auth_mode": AuthModeOAuth})
	if err == nil {
		t.Fatal("expected a refusal")
	}
	for _, want := range []string{"endpoint is required", "oauth_token_url is required", "oauth_client_id is required", "oauth_client_secret is required"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err.Error(), want)
		}
	}
	_, err = ParseConfig(map[string]any{"endpoint": "https://u.example.com", "auth_mode": "sk-live-SECRET", "trust_level": "tok-SECRET"})
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error %v repeats a value", err)
	}
	_, err = ParseConfig(map[string]any{"endpoint": "https://u.example.com", "auth_mode": AuthModeOAuth, "oauth_grant": "authorization_code", "oauth_token_url": "https://idp.example.com/t", "oauth_client_id": "c", "oauth_client_secret": "s"})
	if err == nil || !strings.Contains(err.Error(), "oauth_authorization_url is required") {
		t.Errorf("error %v does not name oauth_authorization_url", err)
	}
}

func TestGetStringDefault_EmptyFallsBack(t *testing.T) {
	// Empty string in config should not overwrite the default.
	got := getStringDefault(map[string]any{"k": ""}, "k", "fallback")
	if got != "fallback" {
		t.Errorf("got %q, want %q", got, "fallback")
	}
}

// TestParseConfig_ScopeVerbatim proves the platform sends the
// operator-supplied oauth_scope to the IdP without modification —
// this is the contract after v1.58.1 rolled back the scope
// auto-augmentation that broke connections to IdPs whose clients
// didn't have offline_access in their assignable scope set.
func TestParseConfig_ScopeVerbatim(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]any
		want string
	}{
		{
			name: "authorization_code with no scope stays empty",
			cfg: map[string]any{
				"endpoint":  "https://u.example.com",
				"auth_mode": AuthModeOAuth,
				"oauth": map[string]any{
					"grant":             OAuthGrantAuthorizationCode,
					"token_url":         "https://idp/token",
					"authorization_url": "https://idp/authorize",
					"client_id":         "cid",
					"client_secret":     "csec",
				},
			},
			want: "",
		},
		{
			name: "authorization_code with explicit scope passes verbatim",
			cfg: map[string]any{
				"endpoint":                "https://u.example.com",
				"auth_mode":               AuthModeOAuth,
				"oauth_grant":             OAuthGrantAuthorizationCode,
				"oauth_token_url":         "https://idp/token",
				"oauth_authorization_url": "https://idp/authorize",
				"oauth_client_id":         "cid",
				"oauth_client_secret":     "csec",
				"oauth_scope":             "openid profile",
			},
			want: "openid profile",
		},
		{
			name: "authorization_code with offline_access typed by operator passes verbatim",
			cfg: map[string]any{
				"endpoint":  "https://u.example.com",
				"auth_mode": AuthModeOAuth,
				"oauth": map[string]any{
					"grant":             OAuthGrantAuthorizationCode,
					"token_url":         "https://idp/token",
					"authorization_url": "https://idp/authorize",
					"client_id":         "cid",
					"client_secret":     "csec",
					"scope":             "openid profile email offline_access",
				},
			},
			want: "openid profile email offline_access",
		},
		{
			name: "client_credentials leaves scope untouched",
			cfg: map[string]any{
				"endpoint":  "https://u.example.com",
				"auth_mode": AuthModeOAuth,
				"oauth": map[string]any{
					"grant":         OAuthGrantClientCredentials,
					"token_url":     "https://idp/token",
					"client_id":     "cid",
					"client_secret": "csec",
					"scope":         "read",
				},
			},
			want: "read",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ParseConfig(tc.cfg)
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}
			if cfg.OAuth.Scope != tc.want {
				t.Errorf("OAuth.Scope = %q, want %q (verbatim contract)", cfg.OAuth.Scope, tc.want)
			}
		})
	}
}

// TestParseConfig_EndpointAuthStyleParams proves the endpoint auth
// style round-trips through the shared connoauth parser and is
// projected back to the operator-facing "params" string. Also covers
// the nested oauth:{} form flattening for that field.
func TestParseConfig_EndpointAuthStyleParams(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"endpoint":  "https://u.example.com",
		"auth_mode": AuthModeOAuth,
		"oauth": map[string]any{
			"grant":               OAuthGrantClientCredentials,
			"token_url":           "https://idp/token",
			"client_id":           "cid",
			"client_secret":       "csec",
			"endpoint_auth_style": OAuthAuthStyleParams,
		},
	})
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if cfg.OAuth.EndpointAuthStyle != OAuthAuthStyleParams {
		t.Errorf("EndpointAuthStyle = %q, want %q", cfg.OAuth.EndpointAuthStyle, OAuthAuthStyleParams)
	}
}

// TestParseConfig_RejectsInvalidEndpointAuthStyle proves a typo in the
// endpoint auth style surfaces as a parse error rather than silently
// defaulting (the shared parser is strict on this field).
func TestParseConfig_RejectsInvalidEndpointAuthStyle(t *testing.T) {
	_, err := ParseConfig(map[string]any{
		"endpoint":                  "https://u.example.com",
		"auth_mode":                 AuthModeOAuth,
		"oauth_grant":               OAuthGrantClientCredentials,
		"oauth_token_url":           "https://idp/token",
		"oauth_client_id":           "cid",
		"oauth_client_secret":       "csec",
		"oauth_endpoint_auth_style": "bogus",
	})
	if err == nil {
		t.Fatal("expected error for invalid endpoint_auth_style")
	}
}

// TestParseConfig_RefusesTheJWTBearerGrant keeps the MCP gateway kind from
// accepting a grant it cannot honor. The shared OAuth parse reads jwt_bearer
// for every kind, and only the HTTP-based kinds built on internal/upstreamauth
// sign the assertion; an MCP connection saved with it must be refused at save
// rather than fail on its first call.
func TestParseConfig_RefusesTheJWTBearerGrant(t *testing.T) {
	_, err := ParseConfig(map[string]any{
		"endpoint":            "https://u.example.com",
		"auth_mode":           AuthModeOAuth,
		"oauth_grant":         "jwt_bearer",
		"oauth_token_url":     "https://idp/token",
		"oauth_client_id":     "cid",
		"oauth_client_secret": "csec",
	})
	if err == nil {
		t.Fatal("an mcp connection was accepted with the jwt_bearer grant")
	}
	const want = `gateway: oauth.grant "jwt_bearer" not supported`
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to contain %q", err, want)
	}
}

// TestParseConfig_RefusesThePKCEKey: an mcp connection refuses oauth_pkce
// whatever its value or auth mode, at the top level or in the oauth block.
func TestParseConfig_RefusesThePKCEKey(t *testing.T) {
	t.Parallel()
	for name, extra := range map[string]map[string]any{
		"false":           {"oauth_pkce": false},
		"true":            {"oauth_pkce": true},
		"text":            {"oauth_pkce": "false"},
		"null":            {"oauth_pkce": nil},
		"nested":          {"oauth": map[string]any{"pkce": false}},
		"nested long key": {"oauth": map[string]any{"oauth_pkce": false}},
	} {
		for _, mode := range []string{AuthModeNone, AuthModeOAuth} {
			cfg := map[string]any{"endpoint": "https://mcp.example.com", "auth_mode": mode}
			maps.Copy(cfg, extra)
			_, err := ParseConfig(cfg)
			if err == nil || !strings.Contains(err.Error(), "oauth_pkce is not available on an mcp connection") {
				t.Errorf("%s with auth_mode %s: %v", name, mode, err)
			}
		}
	}
}
