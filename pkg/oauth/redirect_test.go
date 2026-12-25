package oauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/outbound"
)

// The code and the client's secret go to the token endpoint and to no other
// address it redirects to; a document that anybody may read may have moved.
func TestTheServerSendsItsCredentialToOneAddress(t *testing.T) {
	var elsewhere []string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { elsewhere = append(elsewhere, r.Method) }))
	defer other.Close()
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer home.Close()
	srv, err := NewServer(ServerConfig{Issuer: "https://platform.example.com"}, NewMemoryStorage())
	require.NoError(t, err)

	resp, err := srv.httpClient.PostForm(home.URL, url.Values{"code": {"c"}}) //nolint:noctx // test
	if err == nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, outbound.ErrOtherOrigin)
	assert.Empty(t, elsewhere)
	resp, err = srv.httpClient.Get(home.URL) //nolint:noctx // test
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, []string{http.MethodGet}, elsewhere)
}
