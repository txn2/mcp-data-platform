package browsersession

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// tokenProvider is a provider whose token endpoint answers as a test says.
type tokenProvider struct {
	*httptest.Server
	status int
	body   string
	got    url.Values
}

func newTokenProvider(t *testing.T, scopes string) (*tokenProvider, *Flow) {
	t.Helper()
	p := &tokenProvider{status: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q%s}`, p.URL+"/authorize", p.URL+"/token", scopes)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.got = r.PostForm
		w.WriteHeader(p.status)
		_, _ = w.Write([]byte(p.body))
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	flow, err := NewFlow(t.Context(), FlowConfig{
		Issuer: p.URL, ClientID: "portal", ClientSecret: "secret", RedirectURI: "https://data.example.com/portal/auth/callback",
		RoleClaim: "roles", Cookie: CookieConfig{Key: testKey()},
	})
	require.NoError(t, err)
	return p, flow
}

func (p *tokenProvider) says(t *testing.T, refresh, subject string, roles ...string) {
	t.Helper()
	claims := map[string]any{"iss": p.URL, "aud": "portal", "sub": subject, "email": "ana@example.com", "roles": roles, "exp": time.Now().Add(time.Hour).Unix()}
	raw, err := json.Marshal(map[string]any{"access_token": "a", "refresh_token": refresh, "id_token": unsignedToken(claims)})
	require.NoError(t, err)
	p.status, p.body = http.StatusOK, string(raw)
}

func unsignedToken(claims map[string]any) string {
	raw, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(raw) + ".s"
}

func TestAuthorizationURL(t *testing.T) {
	_, flow := newTokenProvider(t, "")
	query := func(a Authorization) url.Values {
		u, err := url.Parse(flow.AuthorizationURL(a))
		require.NoError(t, err)
		return u.Query()
	}
	plain := query(Authorization{State: "s", Verifier: "v"})
	assert.Equal(t, "openid profile email", plain.Get("scope"))
	assert.Equal(t, pkceChallenge("v"), plain.Get("code_challenge"))
	assert.False(t, plain.Has("prompt") || plain.Has("max_age"))
	app := query(Authorization{State: "s", Verifier: "v", Offline: true, ChooseAccount: true})
	assert.Equal(t, "openid profile email offline_access", app.Get("scope"))
	assert.Equal(t, "select_account", app.Get("prompt"))
	assert.Equal(t, "openid profile email", query(Authorization{}).Get("scope"), "one sign-in does not change the next")
	flow.cfg.Scopes = []string{"openid", ScopeOffline}
	assert.Equal(t, "openid offline_access", query(Authorization{Offline: true}).Get("scope"))
}

func TestMayOffline(t *testing.T) {
	for scopes, want := range map[string]bool{
		"": true, `,"scopes_supported":["openid","offline_access"]`: true, `,"scopes_supported":["openid","email"]`: false,
	} {
		_, flow := newTokenProvider(t, scopes)
		assert.Equal(t, want, flow.MayOffline(), scopes)
	}
}

func TestRenew(t *testing.T) {
	p, flow := newTokenProvider(t, "")
	p.says(t, "next", "kc-ana", "analyst")
	grant, err := flow.Renew(t.Context(), "first")
	require.NoError(t, err)
	assert.Equal(t, "next", grant.RefreshToken)
	assert.Equal(t, []string{"analyst"}, grant.Claims.Roles)
	assert.Equal(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"first"}, "client_id": {"portal"}, "client_secret": {"secret"}}, p.got)

	p.body = `{"access_token":"a"}`
	grant, err = flow.Renew(t.Context(), "first")
	require.NoError(t, err)
	assert.Equal(t, &Grant{}, grant, "no id_token: nothing is known about the person")

	p.body = `{"id_token":"nonsense"}`
	_, err = flow.Renew(t.Context(), "first")
	require.Error(t, err)
	assert.False(t, Refused(err))
}

// Only what the provider says about the person is a refusal. A fault of the
// platform's own settings, and a provider in trouble, are none.
func TestRefused(t *testing.T) {
	p, flow := newTokenProvider(t, "")
	for _, tt := range []struct {
		status  int
		body    string
		refused bool
		code    string
	}{
		{400, `{"error":"invalid_grant","error_description":"User disabled"}`, true, "invalid_grant"},
		{403, `{"error":"access_denied"}`, true, "access_denied"},
		{400, `{"error":"interaction_required"}`, true, "interaction_required"},
		{401, `{"error":"invalid_client"}`, false, "invalid_client"},
		{400, `{"error":"unauthorized_client"}`, false, "unauthorized_client"},
		{429, `slow down`, false, ""},
		{503, `{"error":"invalid_grant"}`, false, ""},
		{400, `{"error":"<b>refresh token abc</b>"}`, false, ""},
		{404, ``, false, ""},
	} {
		p.status, p.body = tt.status, tt.body
		_, err := flow.Renew(t.Context(), "secret-refresh-token")
		require.Error(t, err)
		assert.Equal(t, tt.refused, Refused(err), "%d %s", tt.status, tt.body)
		assert.Equal(t, tt.code, ProviderCode(err))
		assert.NotContains(t, err.Error(), "refresh token")
		assert.NotContains(t, err.Error(), "secret-refresh-token")
	}
	p.Close()
	_, err := flow.Renew(t.Context(), "x")
	require.Error(t, err)
	assert.False(t, Refused(err), "nobody answered")
	assert.False(t, Refused(nil))
}

func TestRedeem(t *testing.T) {
	p, flow := newTokenProvider(t, "")
	p.says(t, "first", "kc-ana", "analyst")
	grant, err := flow.Redeem(t.Context(), "code", "verifier")
	require.NoError(t, err)
	assert.Equal(t, "kc-ana", grant.Claims.UserID)
	assert.Equal(t, "verifier", p.got.Get("code_verifier"))
	p.body = `{"access_token":"a","refresh_token":"r"}`
	_, err = flow.Redeem(t.Context(), "code", "verifier")
	assert.Error(t, err, "nobody signed in")
}

// A session of the desktop app carries its computer, ends when it is told to,
// and is refused once the computer is signed out. A browser's session names no
// computer and is never asked about.
func TestASessionOfADevice(t *testing.T) {
	_, flow := newTokenProvider(t, "")
	auth := NewAuthenticator(flow.cfg.Cookie)
	asked, signedIn := 0, true
	auth.SetDevices(func(_ context.Context, device string) bool {
		asked++
		assert.Equal(t, "d-1", device)
		return signedIn
	})
	request := func(claims SessionClaims, ttl time.Duration) *http.Request {
		w := httptest.NewRecorder()
		require.NoError(t, flow.SetSession(w, claims, ttl))
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		for _, c := range w.Result().Cookies() {
			assert.Equal(t, int(ttl.Seconds()), c.MaxAge)
			r.AddCookie(c)
		}
		return r
	}
	app := request(SessionClaims{UserID: "kc-ana", Email: "ana@example.com", Device: "d-1", DeviceName: "Ana's Mac"}, 15*time.Minute)
	info, err := auth.AuthenticateHTTP(app)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, "kc-ana", info.UserID)
	assert.Equal(t, "Ana's Mac", auth.DeviceName(app))
	assert.Equal(t, "d-1", auth.Session(app).Device)
	assert.Equal(t, 1, asked)

	browser := request(SessionClaims{UserID: "kc-ana"}, time.Hour)
	info, err = auth.AuthenticateHTTP(browser)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Empty(t, auth.DeviceName(browser))
	assert.Equal(t, 1, asked, "a browser's session costs no question")

	signedIn = false
	info, err = auth.AuthenticateHTTP(app)
	require.NoError(t, err)
	assert.Nil(t, info)

	none := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	assert.Empty(t, auth.DeviceName(none))
	assert.Empty(t, (*Authenticator)(nil).DeviceName(app), "there is no browser sign-in")

	w := httptest.NewRecorder()
	require.Error(t, flow.SetSession(w, SessionClaims{UserID: "kc-ana"}, 0), "no time is not the default time")
	assert.Empty(t, w.Result().Cookies())
	w = httptest.NewRecorder()
	flow.ClearSession(w)
	assert.Equal(t, -1, w.Result().Cookies()[0].MaxAge)
	assert.Equal(t, DefaultTTL, flow.SessionTTL())
}

func TestIdentify(t *testing.T) {
	auth := NewAuthenticator(CookieConfig{Key: testKey()})
	verified := true
	claims := &SessionClaims{UserID: "kc-ana", Email: "old@example.com", EmailVerified: &verified}
	assert.Equal(t, map[string]any{ClaimEmailVerified: true}, auth.Identify(t.Context(), claims).Claims)
	auth.SetResolve(func(_ context.Context, info *middleware.UserInfo) *middleware.UserInfo {
		return &middleware.UserInfo{UserID: info.UserID, Email: "ana@example.com"}
	})
	assert.Equal(t, "ana@example.com", auth.Identify(t.Context(), claims).Email)
}

func TestSignedInTellsEveryHook(t *testing.T) {
	_, flow := newTokenProvider(t, "")
	var told []string
	flow.cfg.OnLogin = func(email, _, _, subject string, roles []string, _ *bool) {
		told = append(told, fmt.Sprint(email, subject, roles))
	}
	flow.AfterSignIn(func(_ context.Context, email string) { told = append(told, "after "+email) })
	claims := &SessionClaims{UserID: "kc", Email: "ana@example.com", Roles: []string{"analyst"}}
	flow.SignedIn(t.Context(), claims)
	flow.Seen(claims)
	assert.Equal(t, []string{"ana@example.comkc[analyst]", "after ana@example.com", "ana@example.comkc[analyst]"}, told)
}
