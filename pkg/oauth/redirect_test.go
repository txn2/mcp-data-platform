package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckRedirectURI(t *testing.T) {
	for _, uri := range []string{
		"https://app.example.com/oauth/callback", "https://app.example.com:8443/cb?tenant=a", "http://localhost/callback",
		"http://127.0.0.1:3000/cb", "http://[::1]:9/cb", "com.example.app:/callback", "cursor://anysphere.cursor-mcp/cb",
	} {
		assert.NoError(t, CheckRedirectURI(uri), uri)
	}
	for uri, want := range map[string]string{
		"":                                 "full address",
		"/callback":                        "full address",
		"https:///cb":                      "full address",
		"https://a.example\\@b.example/cb": "full address",
		"https://user@app.example.com/cb":  "full address",
		"https://app.example.com/cb#x":     "full address",
		"https://app.example.com/c b":      "full address",
		" https://app.example.com/cb":      "full address",
		"https://*.example.com/cb":         "cannot hold *",
		"https://app.example.com/*":        "cannot hold *",
		"http://app.example.com/cb":        "https://",
		"http://localhost.example.com/cb":  "https://",
		"javascript:alert(1)":              "cannot be a redirect URI",
		"JavaScript:alert(1)":              "cannot be a redirect URI",
		"data:text/html,x":                 "cannot be a redirect URI",
		"file:///etc/passwd":               "cannot be a redirect URI",
	} {
		assert.ErrorContains(t, CheckRedirectURI(uri), want, uri)
	}
}

func TestValidRedirectURI_Exact(t *testing.T) {
	c := &Client{RedirectURIs: []string{"http://127.0.0.1:3000/cb"}}
	assert.True(t, c.ValidRedirectURI("http://127.0.0.1:4000/other"), "a configured loopback client may use any port")
	c.ExactRedirectURIs = true
	assert.True(t, c.ValidRedirectURI("http://127.0.0.1:3000/cb"))
	for _, uri := range []string{"http://127.0.0.1:4000/cb", "http://127.0.0.1:3000/cb/", "http://127.0.0.1:3000/cb?x=1", "HTTP://127.0.0.1:3000/cb", ""} {
		assert.False(t, c.ValidRedirectURI(uri), uri)
	}
}

// brokenStorage cannot be read.
type brokenStorage struct{ Storage }

func (brokenStorage) GetClient(context.Context, string) (*Client, error) {
	return nil, errors.New("down")
}

func TestClientRevoked(t *testing.T) {
	ctx := context.Background()
	storage := NewMemoryStorage()
	require.NoError(t, storage.CreateClient(ctx, &Client{ClientID: "gemini"}))
	srv, err := NewServer(ServerConfig{Issuer: "https://mcp.example.com"}, storage)
	require.NoError(t, err)

	revoked, err := srv.ClientRevoked(ctx, "gemini")
	require.NoError(t, err)
	assert.False(t, revoked)

	require.NoError(t, storage.DeleteClient(ctx, "gemini"))
	revoked, err = srv.ClientRevoked(ctx, "gemini")
	require.NoError(t, err)
	assert.True(t, revoked)

	srv.storage = brokenStorage{}
	_, err = srv.ClientRevoked(ctx, "gemini")
	assert.Error(t, err, "a store that cannot be read is no answer")
}

// The registration endpoint is named only while a client may register itself.
func TestMetadata_NamesRegistrationOnlyWithDCR(t *testing.T) {
	for _, on := range []bool{true, false} {
		srv, err := NewServer(ServerConfig{Issuer: "https://mcp.example.com", DCR: DCRConfig{Enabled: on}}, NewMemoryStorage())
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/.well-known/oauth-authorization-server", http.NoBody))
		assert.Equal(t, on, strings.Contains(rec.Body.String(), "registration_endpoint"), rec.Body.String())
	}
}
