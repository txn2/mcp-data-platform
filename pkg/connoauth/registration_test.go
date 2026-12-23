package connoauth

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// tokenServer is an https token endpoint that records its requests.
func tokenServer(t *testing.T, status int, body string) (address, ca string, seen *[]*http.Request) {
	t.Helper()
	seen = &[]*http.Request{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		*seen = append(*seen, r)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	ca = "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(srv.Certificate().Raw) + "\n-----END CERTIFICATE-----\n"
	return srv.URL, ca, seen
}

func allowLoopback(t *testing.T) {
	t.Helper()
	require.NoError(t, egressguard.Configure(egressguard.Config{OAuthRegistrationAllowPrivateCIDRs: []string{"127.0.0.0/8"}}))
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
}

func registeredTestConfig(tokenURL, ca, secret string) Config {
	return Config{
		Grant: GrantAuthorizationCode, TokenURL: tokenURL, ClientID: "client-1", ClientSecret: secret, CABundlePEM: ca,
		Registration: &Registration{Method: MethodRegistered, Resource: "https://mcp.example.com/mcp"},
	}
}

func TestRegisteredClientTokenRequests(t *testing.T) {
	allowLoopback(t)
	const granted = `{"access_token":"at","refresh_token":"rt","expires_in":60}`
	for name, secret := range map[string]string{"public": "", "confidential": "s3cret"} {
		t.Run(name, func(t *testing.T) {
			address, ca, seen := tokenServer(t, http.StatusOK, granted)
			cfg := registeredTestConfig(address, ca, secret)
			_, err := Exchange(context.Background(), ExchangeInput{Config: cfg, Code: "c", CodeVerifier: "v", RedirectURI: "https://x/cb"})
			require.NoError(t, err)
			_, err = Refresh(context.Background(), RefreshInput{Config: cfg, RefreshToken: "rt"})
			require.NoError(t, err)
			require.Len(t, *seen, 2)
			for _, r := range *seen {
				id, sent, basic := r.BasicAuth()
				assert.Equal(t, secret != "", basic, "a public client sends no credentials")
				if basic {
					assert.Equal(t, []string{"client-1", secret}, []string{id, sent})
				}
				assert.Equal(t, "client-1", r.PostForm.Get("client_id"))
				assert.False(t, r.PostForm.Has("client_secret"))
				assert.Equal(t, "https://mcp.example.com/mcp", r.PostForm.Get("resource"))
			}
		})
	}
}

// The token endpoint came from a server's metadata, so its request is refused
// where a registration would be.
func TestRegisteredClientTokenRequestIsGuarded(t *testing.T) {
	address, ca, seen := tokenServer(t, http.StatusOK, `{}`)
	_, err := Refresh(context.Background(), RefreshInput{Config: registeredTestConfig(address, ca, "s"), RefreshToken: "rt"})
	require.Error(t, err)
	assert.Empty(t, *seen)
	_, err = GuardedTransport("not a certificate")
	require.Error(t, err)
}

// A server that repeats what it was sent has only its error code repeated.
func TestRegisteredClientRefusalIsReducedToItsCode(t *testing.T) {
	allowLoopback(t)
	for name, tc := range map[string]struct {
		status     int
		body, want string
	}{
		"a code":            {http.StatusUnauthorized, `{"error":"invalid_client","error_description":"no rat-secret"}`, "invalid_client"},
		"a secret as code":  {http.StatusBadRequest, `{"error":"rat-secret!"}`, ""},
		"no JSON":           {http.StatusBadGateway, `rat-secret`, ""},
		"an error in a 200": {http.StatusOK, `{"error":"invalid_grant","error_description":"rat-secret"}`, ""},
		"a secret in a 200": {http.StatusOK, `{"error":"rat-secret!"}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			address, ca, _ := tokenServer(t, tc.status, tc.body)
			cfg := registeredTestConfig(address, ca, "s3cret")
			_, exchange := Exchange(context.Background(), ExchangeInput{Config: cfg, Code: "c", CodeVerifier: "v", RedirectURI: "https://x/cb"})
			_, refresh := Refresh(context.Background(), RefreshInput{Config: cfg, RefreshToken: "rt"})
			for _, err := range []error{exchange, refresh} {
				require.Error(t, err)
				assert.NotContains(t, err.Error(), "rat-secret")
				assert.Contains(t, err.Error(), tc.want)
			}
		})
	}
}

func TestRegistrationRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	reg := &Registration{
		Method: MethodRegistered, Endpoint: "https://m.example/mcp", Issuer: "https://login.example", IssRequired: true,
		Resource: "https://m.example/mcp", Scope: "read write", ClientURI: "https://login.example/c/1", At: at, By: "a@example.com",
	}
	config := map[string]any{
		ConfigKeyAuthMode: AuthModeOAuth, ConfigKeyGrant: GrantAuthorizationCode, ConfigKeyRegistration: RegistrationAutomatic,
		ConfigKeyClientSecret: "left over", ConfigKeyRegistrationAccess: "left over",
	}
	assert.True(t, Automatic(config))
	RegisteredConfig(config, Config{ClientID: "c1", TokenURL: "https://login.example/t", AuthorizationURL: "https://login.example/a", Registration: reg}, "")
	assert.NotContains(t, config, ConfigKeyClientSecret)
	assert.NotContains(t, config, ConfigKeyRegistrationAccess)
	cfg, err := ParseConfig(KindMCP, "crm", config)
	require.NoError(t, err)
	assert.Equal(t, reg, cfg.Registration)
	assert.Equal(t, []string{"read", "write"}, cfg.Scopes, "what the server asks for")
	config[ConfigKeyScope] = "mine"
	cfg, err = ParseConfig(KindMCP, "crm", config)
	require.NoError(t, err)
	assert.Equal(t, []string{"mine"}, cfg.Scopes, "the administrator's own comes first")

	confidential := map[string]any{}
	RegisteredConfig(confidential, Config{ClientID: "c1", ClientSecret: "s1", EndpointAuthStyle: oauth2.AuthStyleInParams, Registration: reg}, "rat")
	assert.Equal(t, []any{"s1", "rat", AuthStyleParams},
		[]any{confidential[ConfigKeyClientSecret], confidential[ConfigKeyRegistrationAccess], confidential[ConfigKeyEndpointAuthStyle]})

	carried := map[string]any{ConfigKeyRegistrationDetails: "forged"}
	DropRegistered(carried)
	CarryRegistered(carried, config)
	assert.Equal(t, "c1", carried[ConfigKeyClientID])
	assert.Equal(t, config[ConfigKeyRegistrationDetails], carried[ConfigKeyRegistrationDetails])

	// Another kind has no registration.
	cfg, err = ParseConfig(KindAPI, "crm", config)
	require.NoError(t, err)
	assert.Nil(t, cfg.Registration)
}

func TestRegistrationRefusals(t *testing.T) {
	base := func(key string, value any) map[string]any {
		return map[string]any{
			ConfigKeyAuthMode: AuthModeOAuth, ConfigKeyGrant: GrantAuthorizationCode, ConfigKeyRegistration: RegistrationAutomatic, key: value,
		}
	}
	for name, config := range map[string]map[string]any{
		"a boolean":        base(ConfigKeyRegistration, true),
		"another word":     base(ConfigKeyRegistration, "manual"),
		"another grant":    base(ConfigKeyGrant, GrantClientCredentials),
		"details no shape": base(ConfigKeyRegistrationDetails, []any{"x"}),
		"details no time":  base(ConfigKeyRegistrationDetails, map[string]any{"registered_at": "yesterday"}),
	} {
		_, err := ParseConfig(KindMCP, "crm", config)
		require.ErrorIs(t, err, ErrInvalidConfig, name)
	}
	reg, err := RegistrationOf(map[string]any{ConfigKeyRegistration: ""})
	require.NoError(t, err)
	assert.Nil(t, reg)
	assert.False(t, reg.Registered())
	assert.False(t, Config{}.PublicClient())
}

func TestRegistrationStatus(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	assert.Nil(t, Config{}.RegistrationStatus(now))
	assert.True(t, Config{Registration: &Registration{}}.RegistrationStatus(now).NeedsRegistration, "nothing registered")
	c := Config{ClientID: "c1", Registration: &Registration{Method: MethodRegistered, SecretExpiresAt: now.Add(time.Hour)}}
	assert.False(t, c.RegistrationStatus(now).NeedsRegistration)
	assert.True(t, c.RegistrationStatus(now.Add(2*time.Hour)).NeedsRegistration, "its secret expired")
}

func TestAnEnteredClientIsUnchanged(t *testing.T) {
	c := Config{ClientID: "c", ClientSecret: "s"}
	form := url.Values{}
	c.authenticateForm(form)
	assert.Equal(t, url.Values{"client_id": {"c"}}, form, "no resource parameter")
	body := []byte(`{"error":"x","error_description":"why"}`)
	assert.Equal(t, body, c.refusal(body))
	assert.Equal(t, body, c.answered(body))
}
