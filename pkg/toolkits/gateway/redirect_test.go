package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/outbound"
)

// A client that sends a credential follows a redirect at the same address, and
// none to another (#3470).
func TestACredentialIsNotSentToAnotherAddress(t *testing.T) {
	elsewhere := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	defer other.Close()
	var sent []string
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		case "/moved":
			http.Redirect(w, r, "/mcp", http.StatusTemporaryRedirect)
		default:
			sent = append(sent, r.Header.Get("Authorization"))
		}
	}))
	defer home.Close()
	get := func(cfg Config, path string) error {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, home.URL+path, http.NoBody)
		require.NoError(t, err)
		resp, err := buildHTTPClient(cfg, nil, nil).Do(req)
		if err != nil {
			return fmt.Errorf("asking for %s: %w", path, err)
		}
		_ = resp.Body.Close()
		return nil
	}
	bearer := Config{AuthMode: AuthModeBearer, Credential: "k", ConnectionName: "chat"}
	require.ErrorIs(t, get(bearer, "/away"), outbound.ErrOtherOrigin)
	assert.Zero(t, elsewhere)
	require.NoError(t, get(bearer, "/moved"))
	assert.Equal(t, []string{"Bearer k"}, sent)
	require.NoError(t, get(Config{AuthMode: AuthModeNone, ConnectionName: "chat"}, "/away"))
	assert.Equal(t, 1, elsewhere, "without a credential every redirect is followed")
}
