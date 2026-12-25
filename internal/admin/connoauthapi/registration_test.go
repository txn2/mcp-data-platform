package connoauthapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
)

const testIssuer = "https://login.example"

func registeredFixture(t *testing.T, events authevents.Store) (fx *oauthFixture, exchanged *int) {
	t.Helper()
	exchanged = new(int)
	fx = setupOAuthFixtureWithEvents(t, fakeIDPServer(t, func(http.ResponseWriter, *http.Request) { *exchanged++ }), events)
	fx.kind.parseCfg.ClientSecret = ""
	fx.kind.parseCfg.Registration = &connoauth.Registration{
		Method: connoauth.MethodRegistered, Issuer: testIssuer, IssRequired: true, Resource: "https://m.example/mcp",
	}
	return fx, exchanged
}

func answer(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))
	return w
}

func startRegistered(t *testing.T, fx *oauthFixture) startConnectionOAuthResponse {
	t.Helper()
	w := answer(fx.handler, http.MethodPost, "/api/v1/admin/connections/mcp/alpha/oauth-start")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got startConnectionOAuthResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	return got
}

func TestRegisteredSignIn(t *testing.T) {
	fx, _ := registeredFixture(t, nil)
	u, err := url.Parse(startRegistered(t, fx).AuthorizationURL)
	require.NoError(t, err)
	assert.Equal(t, "https://m.example/mcp", u.Query().Get("resource"), "a public client signs in, naming the server")

	fx.kind.parseCfg.Registration = &connoauth.Registration{}
	w := answer(fx.handler, http.MethodPost, "/api/v1/admin/connections/mcp/alpha/oauth-start")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "no client for this connection's address yet")
}

func TestCallbackFromAnotherIssuer(t *testing.T) {
	fx, exchanged := registeredFixture(t, nil)
	for name, q := range map[string]url.Values{
		"another":          {"code": {"c"}, "iss": {"https://evil.example"}},
		"none":             {"code": {"c"}},
		"an error's words": {"error": {"x"}, "error_description": {"planted"}, "iss": {"https://evil.example"}},
	} {
		q.Set("state", startRegistered(t, fx).State)
		w := answer(fx.handler, http.MethodGet, "/api/v1/admin/oauth/callback?"+q.Encode())
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Contains(t, w.Body.String(), "The answer came from another service", name)
		assert.NotContains(t, w.Body.String(), "planted", name)
	}

	// The connection moved to another service between the two.
	q := url.Values{"code": {"c"}, "iss": {testIssuer}, "state": {startRegistered(t, fx).State}}
	fx.kind.parseCfg.Registration = &connoauth.Registration{Method: connoauth.MethodRegistered, Issuer: "https://other.example"}
	w := answer(fx.handler, http.MethodGet, "/api/v1/admin/oauth/callback?"+q.Encode())
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "The settings were changed in the meantime")
	assert.Zero(t, *exchanged, "no code reached a token endpoint")
}

func TestAnswersFrom(t *testing.T) {
	none, some := url.Values{}, url.Values{"iss": {testIssuer}}
	assert.True(t, answersFrom(&pkcestore.State{}, url.Values{"iss": {"anything"}}), "a typed client's issuer is not known")
	assert.True(t, answersFrom(&pkcestore.State{Issuer: testIssuer}, none), "the server never said it sends one")
	assert.True(t, answersFrom(&pkcestore.State{Issuer: testIssuer, IssRequired: true}, some))
	assert.False(t, answersFrom(&pkcestore.State{Issuer: testIssuer}, url.Values{"iss": {testIssuer + "/"}}), "compared as text")
	assert.False(t, answersFrom(&pkcestore.State{Issuer: testIssuer, IssRequired: true}, none))
	assert.False(t, answersFrom(&pkcestore.State{Issuer: testIssuer}, url.Values{"iss": {""}}))
}

// failingEvents is an event store that cannot be read.
type failingEvents struct{ authevents.Store }

func (failingEvents) List(context.Context, authevents.Filter) ([]authevents.Event, error) {
	return nil, errors.New("down")
}

func TestStatusOfAForgottenClient(t *testing.T) {
	events := authevents.NewMemoryStore()
	w := authevents.NewWriter(events, nil)
	fx, _ := registeredFixture(t, events)
	needs := func() bool {
		rec := answer(fx.handler, http.MethodGet, "/api/v1/admin/connections/mcp/alpha/oauth-status")
		require.Equal(t, http.StatusOK, rec.Code)
		var st connoauth.OAuthStatus
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&st))
		require.NotNil(t, st.Registration)
		return st.Registration.NeedsRegistration
	}
	ctx := context.Background()
	assert.False(t, needs(), "no history")
	w.RefreshFailedRevoked(ctx, "mcp", "alpha", "x", testIssuer, authevents.RefreshDetail{IDPErrorCode: "invalid_grant"})
	assert.False(t, needs(), "signing in again is enough")
	w.RefreshFailedRevoked(ctx, "mcp", "alpha", "x", testIssuer, authevents.RefreshDetail{IDPErrorCode: "invalid_client"})
	w.ConnectStarted(ctx, "mcp", "alpha", "x", testIssuer, "")
	assert.True(t, needs())
	w.ClientRegistered(ctx, "mcp", "alpha", "x", testIssuer, connoauth.MethodRegistered)
	assert.False(t, needs(), "it has a new client")

	assert.False(t, (&handler{cfg: Config{AuthEventStore: failingEvents{}}}).clientForgotten(ctx, "mcp", "alpha"))
	assert.False(t, (&handler{}).clientForgotten(ctx, "mcp", "alpha"))
}

// The per-kind routes serve a deployment with nowhere to keep a token.
func TestLegacySignInRefusesARegisteredConnection(t *testing.T) {
	fx, _ := registeredFixture(t, nil)
	fx.connStore.getResult.Config = map[string]any{
		"endpoint": "https://m.example/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_registration": "automatic",
	}
	h := testMux(Config{Connections: fx.connStore, PKCEStore: pkcestore.NewMemoryStore()})
	w := answer(h, http.MethodPost, "/api/v1/admin/gateway/connections/alpha/oauth-start")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "connection token store")
}

func TestCallbackURL(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://inside:8080/x", http.NoBody)
	assert.Equal(t, "https://data.example.com/api/v1/admin/oauth/callback", CallbackURL(r, "https://data.example.com/"))
	assert.Equal(t, "http://inside:8080/api/v1/admin/oauth/callback", CallbackURL(r, ""))
}
