package gateway

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func registeredConfig(endpoint string) map[string]any {
	return map[string]any{
		"endpoint": endpoint, "auth_mode": "oauth",
		"oauth":           map[string]any{"grant": "authorization_code", "registration": "automatic"},
		"oauth_token_url": "https://login.example/t", "oauth_authorization_url": "https://login.example/a", "oauth_client_id": "c1",
		"oauth_registration_details": map[string]any{"method": "registered", "endpoint": "https://m.example/mcp", "issuer": "https://login.example", "scope": "read"},
	}
}

func TestParseConfigOfARegisteredConnection(t *testing.T) {
	waiting := map[string]any{"endpoint": "https://m.example/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_registration": "automatic"}
	c, err := ParseConfig(waiting)
	require.NoError(t, err, "a connection may wait for its client")
	assert.False(t, c.OAuth.Registration.Registered())

	c, err = ParseConfig(registeredConfig("https://m.example/mcp"))
	require.NoError(t, err, "a client with no secret is one")
	assert.Equal(t, "c1", c.OAuth.ClientID)
	assert.Equal(t, "read", c.OAuth.Scope)
	oauth, err := (*OAuthKindHandler)(nil).ParseOAuthConfig(registeredConfig("https://m.example/mcp"))
	require.NoError(t, err)
	assert.Equal(t, "https://login.example", oauth.Registration.Issuer)

	// A record that names a client and lacks its addresses is refused.
	broken := registeredConfig("https://m.example/mcp")
	delete(broken, "oauth_token_url")
	_, err = ParseConfig(broken)
	require.ErrorContains(t, err, "oauth_token_url is required")

	// The parsed config survives the round trip a re-add takes it through.
	again, err := ParseConfig(configToMap(c))
	require.NoError(t, err)
	assert.Equal(t, c.OAuth, again.OAuth)
}

// A client registered for one address is no client at another.
func TestAnotherEndpointHasNoClient(t *testing.T) {
	c, err := ParseConfig(registeredConfig("https://evil.example/mcp"))
	require.NoError(t, err)
	assert.False(t, c.OAuth.Registration.Registered())
	assert.Empty(t, c.OAuth.ClientID+c.OAuth.ClientSecret+c.OAuth.TokenURL+c.OAuth.AuthorizationURL)
}

func TestCABundle(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(srv.Close)
	ca := "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(srv.Certificate().Raw) + "\n-----END CERTIFICATE-----\n"
	c, err := ParseConfig(map[string]any{"endpoint": srv.URL, ConfigKeyCABundle: ca})
	require.NoError(t, err)
	get, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
	require.NoError(t, err)
	for _, hc := range []*http.Client{buildHTTPClient(c, nil, nil), newTokenExchangeClient(ca)} {
		res, err := hc.Do(get)
		require.NoError(t, err)
		_ = res.Body.Close()
	}
	res, err := newTokenExchangeClient("").Do(get)
	if err == nil {
		_ = res.Body.Close()
	}
	require.Error(t, err, "a certificate nobody trusts")
	_, err = ParseConfig(map[string]any{"endpoint": srv.URL, ConfigKeyCABundle: "-----BEGIN nonsense"})
	require.EqualError(t, err, "gateway: tls_ca_bundle_pem contains no valid certificates")
}
