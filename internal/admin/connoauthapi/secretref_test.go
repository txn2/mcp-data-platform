package connoauthapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

// installClientSecrets installs a source holding a client id and secret
// for the fixture's connection "alpha" alone (#3016).
func installClientSecrets(t *testing.T) {
	t.Helper()
	prev := secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		if connection != "alpha" {
			return "", fmt.Errorf("secret %q is not allowed to connection %q", name, connection)
		}
		switch name {
		case "alpha-id":
			return "stored-client-id", nil
		case "alpha-secret":
			return "stored-client-secret", nil
		}
		return "", fmt.Errorf("secret %q does not exist", name)
	})
	t.Cleanup(func() { secretref.SetConnectionSource(prev) })
}

func startSignIn(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/v1/admin/connections/mcp/alpha/oauth-start", http.NoBody)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// TestSignIn_FillsStoredClient: the authorize URL carries the stored client
// id, the exchange sends the stored id and secret, and the token is kept.
func TestSignIn_FillsStoredClient(t *testing.T) {
	installClientSecrets(t)
	tokenSrv := fakeIDPServer(t, func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		if id != "stored-client-id" || secret != "stored-client-secret" {
			t.Errorf("exchange sent %q:%q", id, secret)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"at","refresh_token":"rt","expires_in":3600}`))
	})
	fx := setupOAuthFixture(t, tokenSrv)
	fx.kind.parseCfg.ClientID = "{{secret:alpha-id}}"
	fx.kind.parseCfg.ClientSecret = "{{secret:alpha-secret}}"

	w := startSignIn(t, fx.handler)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var resp startConnectionOAuthResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	u, err := url.Parse(resp.AuthorizationURL)
	require.NoError(t, err)
	assert.Equal(t, "stored-client-id", u.Query().Get("client_id"))

	cb := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/api/v1/admin/oauth/callback?code=c&state="+url.QueryEscape(resp.State), http.NoBody)
	cb.Host = "localhost:8080"
	cbW := httptest.NewRecorder()
	fx.handler.ServeHTTP(cbW, cb)
	require.Equal(t, http.StatusFound, cbW.Code, "body=%s", cbW.Body.String())
	row, err := fx.store.Get(context.Background(), connoauth.Key{Kind: connoauth.KindMCP, Name: "alpha"})
	require.NoError(t, err)
	assert.Equal(t, "at", row.AccessToken)
}

// TestSignIn_RefusesAClientNotSet: a connection saved before its client is
// registered is refused at sign-in, naming what is missing and the option.
func TestSignIn_RefusesAClientNotSet(t *testing.T) {
	srv := fakeIDPServer(t, func(http.ResponseWriter, *http.Request) {})
	fx := setupOAuthFixture(t, srv)
	fx.kind.parseCfg.ClientID = ""
	fx.kind.parseCfg.ClientSecret = " "

	w := startSignIn(t, fx.handler)
	require.Equal(t, http.StatusConflict, w.Code)
	var problem struct {
		Detail string `json:"detail"`
	}
	require.NoError(t, json.NewDecoder(w.Body).Decode(&problem))
	body := problem.Detail
	assert.Contains(t, body, "oauth_client_id and oauth_client_secret")
	assert.Contains(t, body, "{{secret:<name>}}")
}

// TestSignIn_RefusesASecretItCannotFill: a client id naming a secret the
// connection may not use is refused by name, before any redirect.
func TestSignIn_RefusesASecretItCannotFill(t *testing.T) {
	installClientSecrets(t)
	srv := fakeIDPServer(t, func(http.ResponseWriter, *http.Request) {})
	fx := setupOAuthFixture(t, srv)
	fx.kind.parseCfg.ClientID = "{{secret:missing}}"

	w := startSignIn(t, fx.handler)
	require.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "missing")
	assert.NotContains(t, w.Body.String(), "authorization_url")
}

// TestStatus_ReadsAClientNotSet: the status of a connection with no client
// yet answers, since only a sign-in needs one.
func TestStatus_ReadsAClientNotSet(t *testing.T) {
	srv := fakeIDPServer(t, func(http.ResponseWriter, *http.Request) {})
	fx := setupOAuthFixture(t, srv)
	fx.kind.parseCfg.ClientID, fx.kind.parseCfg.ClientSecret = "", ""
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/api/v1/admin/connections/mcp/alpha/oauth-status", http.NoBody)
	w := httptest.NewRecorder()
	fx.handler.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
}

// TestLegacyClientFillable: the per-kind routes refuse a client naming a
// stored secret, which they would otherwise send as written.
func TestLegacyClientFillable(t *testing.T) {
	w := httptest.NewRecorder()
	assert.True(t, legacyClientFillable(w, "id", "secret"))
	for _, c := range [][2]string{{"{{secret:a}}", "s"}, {"id", "{{secret:b}}"}} {
		w := httptest.NewRecorder()
		assert.False(t, legacyClientFillable(w, c[0], c[1]))
		assert.Equal(t, http.StatusConflict, w.Code)
		assert.Contains(t, w.Body.String(), "connection token store")
	}
}
