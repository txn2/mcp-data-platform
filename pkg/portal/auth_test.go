package portal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	mw "github.com/txn2/mcp-data-platform/pkg/middleware"
)

type mockAuthenticator struct {
	info *mw.UserInfo
	err  error
}

func (m *mockAuthenticator) Authenticate(_ context.Context) (*mw.UserInfo, error) {
	return m.info, m.err
}

func TestGetUserNil(t *testing.T) {
	user := GetUser(context.Background())
	assert.Nil(t, user)
}

func TestGetUserFromContext(t *testing.T) {
	u := &User{UserID: "test", Roles: []string{"analyst"}}
	ctx := ContextWithUser(context.Background(), u)
	got := GetUser(ctx)
	require.NotNil(t, got)
	assert.Equal(t, "test", got.UserID)
}

func TestPortalAuthenticatorNoToken(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{})
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	user, err := pa.Authenticate(r)
	assert.NoError(t, err)
	assert.Nil(t, user)
}

func TestPortalAuthenticatorAPIKey(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{
		info: &mw.UserInfo{UserID: "user1", Roles: []string{"analyst"}},
	})
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("X-API-Key", "test-key")
	user, err := pa.Authenticate(r)
	assert.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "user1", user.UserID)
}

func TestPortalAuthenticatorBearer(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{
		info: &mw.UserInfo{UserID: "user2", Roles: []string{"admin"}},
	})
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("Authorization", "Bearer mytoken")
	user, err := pa.Authenticate(r)
	assert.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "user2", user.UserID)
}

func TestPortalAuthenticatorAuthError(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{
		err: fmt.Errorf("auth failed"),
	})
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("X-API-Key", "test")
	user, err := pa.Authenticate(r)
	assert.NoError(t, err) // errors are treated as unauthenticated
	assert.Nil(t, user)
}

func TestPortalAuthenticatorNilInfo(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{
		info: nil,
	})
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("X-API-Key", "test")
	user, err := pa.Authenticate(r)
	assert.NoError(t, err)
	assert.Nil(t, user)
}

func TestRequirePortalAuthSuccess(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{
		info: &mw.UserInfo{UserID: "user1", Roles: []string{"analyst"}},
	})

	var capturedUser *User
	inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		capturedUser = GetUser(r.Context())
	})

	authMW := RequirePortalAuth(pa)(inner)
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("X-API-Key", "test")
	w := httptest.NewRecorder()
	authMW.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedUser)
	assert.Equal(t, "user1", capturedUser.UserID)
}

func TestRequirePortalAuthNoCredentials(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{})

	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	authMW := RequirePortalAuth(pa)(inner)
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	w := httptest.NewRecorder()
	authMW.ServeHTTP(w, r)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestExtractPortalTokenAPIKey(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("X-API-Key", "mykey")
	assert.Equal(t, "mykey", extractPortalToken(r))
}

func TestExtractPortalTokenBearer(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("Authorization", "Bearer mytoken")
	assert.Equal(t, "mytoken", extractPortalToken(r))
}

func TestExtractPortalTokenEmpty(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	assert.Equal(t, "", extractPortalToken(r))
}

// testSessionKey returns a key suitable for HMAC signing in tests.
func testSessionKey() []byte {
	return []byte("test-key-that-is-at-least-32-bytes-long!!")
}

func TestPortalAuthenticatorCookieAuth(t *testing.T) {
	cfg := browsersession.CookieConfig{Key: testSessionKey(), TTL: time.Hour}
	token, err := browsersession.SignSession(
		browsersession.SessionClaims{UserID: "cookie-user", Roles: []string{"analyst"}},
		&cfg,
	)
	require.NoError(t, err)

	ba := browsersession.NewAuthenticator(cfg)
	pa := NewAuthenticator(&mockAuthenticator{}, WithBrowserAuth(ba))

	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.AddCookie(&http.Cookie{Name: browsersession.DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})

	user, authErr := pa.Authenticate(r)
	assert.NoError(t, authErr)
	require.NotNil(t, user)
	assert.Equal(t, "cookie-user", user.UserID)
	assert.Contains(t, user.Roles, "analyst")
}

func TestPortalAuthenticatorCookiePriority(t *testing.T) {
	// When both cookie and API key are present, cookie wins.
	cfg := browsersession.CookieConfig{Key: testSessionKey(), TTL: time.Hour}
	token, err := browsersession.SignSession(
		browsersession.SessionClaims{UserID: "cookie-user", Roles: []string{"analyst"}},
		&cfg,
	)
	require.NoError(t, err)

	ba := browsersession.NewAuthenticator(cfg)
	pa := NewAuthenticator(
		&mockAuthenticator{info: &mw.UserInfo{UserID: "api-key-user", Roles: []string{"admin"}}},
		WithBrowserAuth(ba),
	)

	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.AddCookie(&http.Cookie{Name: browsersession.DefaultCookieName, Value: token, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	r.Header.Set("X-API-Key", "some-key")

	user, authErr := pa.Authenticate(r)
	assert.NoError(t, authErr)
	require.NotNil(t, user)
	assert.Equal(t, "cookie-user", user.UserID, "cookie auth should take priority")
}

func TestPortalAuthenticatorCookieFallback(t *testing.T) {
	// When cookie is invalid, falls back to token.
	ba := browsersession.NewAuthenticator(browsersession.CookieConfig{Key: testSessionKey()})
	pa := NewAuthenticator(
		&mockAuthenticator{info: &mw.UserInfo{UserID: "api-user", Roles: []string{"admin"}}},
		WithBrowserAuth(ba),
	)

	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.AddCookie(&http.Cookie{Name: browsersession.DefaultCookieName, Value: "invalid-jwt", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	r.Header.Set("X-API-Key", "key")

	user, err := pa.Authenticate(r)
	assert.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "api-user", user.UserID, "should fall back to API key auth")
}

func TestPortalAuthenticatorNoBrowserAuth(t *testing.T) {
	// Without browser auth option, cookie is ignored.
	pa := NewAuthenticator(&mockAuthenticator{
		info: &mw.UserInfo{UserID: "u1", Roles: []string{"r1"}},
	})

	r := httptest.NewRequestWithContext(context.Background(), "GET", "/", http.NoBody)
	r.Header.Set("X-API-Key", "key")

	user, err := pa.Authenticate(r)
	assert.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "u1", user.UserID)
}

// TestPortalAuthenticatorServedInProcess: a request the platform-admin
// connection serves in process is taken as the caller it carries (#2086).
func TestPortalAuthenticatorServedInProcess(t *testing.T) {
	pa := NewAuthenticator(&mockAuthenticator{err: errors.New("the token chain must not be asked")})
	ctx := selfcall.With(context.Background(), mcpcontext.Caller{
		UserID: "script:s", Email: "owner@example.com", Roles: []string{"analyst"}, AuthType: "script",
		Claims: map[string]any{"team": "x"},
	})
	user, err := pa.Authenticate(httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody))
	require.NoError(t, err)
	assert.Equal(t, &User{UserID: "script:s", Email: "owner@example.com", Roles: []string{"analyst"}, AuthType: "script", Claims: map[string]any{"team": "x"}}, user)
}

// TestRequirePortalAuth_ACredentialThatCouldNotBeCheckedIs503 asks for another
// try: a client told 401 drops a key that is still good.
func TestRequirePortalAuth_ACredentialThatCouldNotBeCheckedIs503(t *testing.T) {
	for want, err := range map[int]error{
		http.StatusServiceUnavailable: fmt.Errorf("the account could not be read: %w", mw.ErrValidationUnavailable),
		http.StatusUnauthorized:       errors.New("invalid API key"),
	} {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
		r.Header.Set("X-API-Key", "test")
		w := httptest.NewRecorder()
		RequirePortalAuth(NewAuthenticator(&mockAuthenticator{err: err}))(http.NotFoundHandler()).ServeHTTP(w, r)
		assert.Equal(t, want, w.Code)
		assert.NotContains(t, w.Body.String(), "account could not be read")
	}
}
