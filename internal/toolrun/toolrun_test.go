package toolrun

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

type tokens map[string]*middleware.UserInfo

func (t tokens) Authenticate(ctx context.Context) (*middleware.UserInfo, error) {
	if u := t[middleware.GetToken(ctx)]; u != nil {
		return u, nil
	}
	return nil, errors.New("not known")
}

var analyst = &persona.Persona{Name: "analyst", DisplayName: "Analyst", Roles: []string{"role_analyst"}}

type leaked struct{}

func request(ctx context.Context) *http.Request {
	return httptest.NewRequestWithContext(context.WithValue(ctx, leaked{}, "of the request"), http.MethodPost, "/", http.NoBody)
}

// signedIn is a request of an administrator's browser.
func signedIn(t *testing.T, verified *bool) (Callers, *http.Request) {
	t.Helper()
	cfg := browsersession.CookieConfig{Key: []byte(strings.Repeat("k", 32)), TTL: time.Hour}
	cookie, err := browsersession.SignSession(browsersession.SessionClaims{
		UserID: "u-dana", Email: "dana@example.com", Roles: []string{"admin"}, IDToken: "identity-token", EmailVerified: verified,
	}, &cfg)
	require.NoError(t, err)
	r := request(t.Context())
	r.AddCookie(&http.Cookie{Name: browsersession.DefaultCookieName, Value: cookie, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	return Callers{Browser: browsersession.NewAuthenticator(cfg)}, r
}

// onlyThePersona checks that a run has the person's name and nothing they may
// do.
func onlyThePersona(ctx context.Context, t *testing.T) *middleware.UserInfo {
	t.Helper()
	u := middleware.GetPreAuthenticatedUser(ctx)
	require.NotNil(t, u)
	assert.Equal(t, "u-dana", u.UserID)
	assert.Equal(t, "dana@example.com", u.Email)
	assert.Equal(t, []string{persona.AssignedRole("analyst")}, u.Roles)
	assert.Equal(t, "Tested with the permissions of the persona Analyst", u.Purpose)
	assert.Equal(t, middleware.SourceAdmin, middleware.GetSource(ctx))
	assert.Empty(t, middleware.GetToken(ctx), "no credential to pass on")
	assert.Nil(t, ctx.Value(leaked{}), "nothing of the request")
	return u
}

func TestAs_FromTheBrowser(t *testing.T) {
	callers, r := signedIn(t, nil)
	ctx, err := callers.As(r, analyst)
	require.NoError(t, err)
	assert.Empty(t, onlyThePersona(ctx, t).Claims)

	callers, r = signedIn(t, new(false))
	ctx, err = callers.As(r, analyst)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{browsersession.ClaimEmailVerified: false}, onlyThePersona(ctx, t).Claims, "what takes something away stays")
}

func TestAs_FromAKeyAndFromInside(t *testing.T) {
	dana := &middleware.UserInfo{UserID: "u-dana", Email: "dana@example.com", Roles: []string{"admin"}, Claims: map[string]any{"groups": []string{"admin"}}, APIKeyName: "ops"}
	callers := Callers{Tokens: tokens{"key-1": dana}}
	r := request(t.Context())
	r.Header.Set("X-API-Key", "key-1")
	ctx, err := callers.As(r, analyst)
	require.NoError(t, err)
	u := onlyThePersona(ctx, t)
	assert.Empty(t, u.Claims)
	assert.Equal(t, "ops", u.APIKeyName)
	assert.Equal(t, []string{"admin"}, dana.Roles, "the key keeps its own")

	r = request(selfcall.With(t.Context(), mcpcontext.Caller{UserID: "u-dana", Email: "dana@example.com", Roles: []string{"admin"}, Claims: map[string]any{"groups": []string{"admin"}}}))
	ctx, err = callers.As(r, analyst)
	require.NoError(t, err)
	assert.Empty(t, onlyThePersona(ctx, t).Claims)
}

func TestAs_NobodyRunsNothing(t *testing.T) {
	callers, _ := signedIn(t, nil)
	callers.Tokens = tokens{}
	_, err := callers.As(request(t.Context()), analyst)
	require.Error(t, err)
	r := request(t.Context())
	r.Header.Set("Authorization", "Bearer made-up")
	_, err = callers.As(r, analyst)
	require.Error(t, err)
}

func TestAs_EndsWithTheRequest(t *testing.T) {
	base, stop := context.WithCancel(t.Context())
	callers, r := signedIn(t, nil)
	ctx, err := callers.As(r.WithContext(base), analyst)
	require.NoError(t, err)
	stop()
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
}

func TestOwn(t *testing.T) {
	callers, r := signedIn(t, nil)
	assert.Equal(t, []string{"admin"}, middleware.GetPreAuthenticatedUser(callers.Own(r)).Roles)
	r.Header.Set("Authorization", "Bearer token-1")
	assert.Equal(t, "token-1", middleware.GetToken(callers.Own(r)))
	assert.Nil(t, middleware.GetPreAuthenticatedUser(Callers{}.Own(request(t.Context()))))
}
