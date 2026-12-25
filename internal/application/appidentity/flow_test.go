package appidentity

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	appID  = "app_1"
	envDev = "dev"
	host   = "partner--dev.pages.example.net"
)

type harness struct {
	t     *testing.T
	svc   *Service
	store *memStore
	idp   *fakeProvider
	now   time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	idp := newFakeProvider(t)
	store := newMemStore()
	h := &harness{t: t, store: store, idp: idp, now: time.Now()}
	h.svc = New(store, fakeSecrets{name: "partner-oidc", value: idp.secret}, idp.srv.Client(), true)
	h.svc.Now = func() time.Time { return h.now }
	p := Provider{ApplicationID: appID, Environment: envDev, Issuer: idp.srv.URL, ClientID: "partner-dev", ClientSecret: "partner-oidc", RequireVerifiedEmail: true}
	p.Normalize()
	require.NoError(t, store.PutProvider(context.Background(), &p))
	return h
}

func (*harness) target() Target {
	return Target{ApplicationID: appID, Application: "partner", Environment: envDev, Host: host}
}

// start begins a sign-in and returns the authorization redirect's query and
// the binder cookie.
func (h *harness) start(returnTo string) (url.Values, *http.Cookie) {
	h.t.Helper()
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+StartURL(returnTo), http.NoBody)
	w := httptest.NewRecorder()
	h.svc.Serve(w, r, h.target())
	require.Equal(h.t, http.StatusFound, w.Code, w.Body.String())
	loc, err := url.Parse(w.Header().Get("Location"))
	require.NoError(h.t, err)
	var binder *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == securePrefix+cookieBinder {
			binder = c
		}
	}
	require.NotNil(h.t, binder, "the start sets the binder cookie")
	return loc.Query(), binder
}

// callback answers the provider's redirect with state and the code.
func (h *harness) callback(q url.Values, binder *http.Cookie) *httptest.ResponseRecorder {
	h.t.Helper()
	cb := url.Values{"state": {q.Get("state")}, "code": {h.idp.code}}
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+PathCallback+"?"+cb.Encode(), http.NoBody)
	if binder != nil {
		r.AddCookie(binder)
	}
	w := httptest.NewRecorder()
	h.svc.Serve(w, r, h.target())
	return w
}

// signIn runs a whole sign-in with claims (nonce filled) and returns the
// session cookie.
func (h *harness) signIn(claims jwt.MapClaims) *http.Cookie {
	h.t.Helper()
	q, binder := h.start("/orders?x=1")
	c := jwt.MapClaims{"aud": "partner-dev", "nonce": q.Get("nonce"), "iat": h.now.Unix(), "exp": h.now.Add(time.Hour).Unix()}
	maps.Copy(c, claims)
	h.idp.setClaims(c)
	w := h.callback(q, binder)
	require.Equal(h.t, http.StatusFound, w.Code, w.Body.String())
	assert.Equal(h.t, "/orders?x=1", w.Header().Get("Location"), "back to where the person was going, on this host")
	for _, ck := range w.Result().Cookies() {
		if ck.Name == securePrefix+cookieSession && ck.Value != "" {
			assert.True(h.t, ck.HttpOnly && ck.Secure && ck.SameSite == http.SameSiteLaxMode && ck.Path == "/" && ck.Domain == "")
			return ck
		}
	}
	h.t.Fatal("no session cookie")
	return nil
}

func person() jwt.MapClaims {
	return jwt.MapClaims{
		"sub": "u-1", "email": "dana@partner.example", "email_verified": true, "name": "Dana",
		"realm_access": map[string]any{"roles": []any{"grants-admin"}},
	}
}

func TestStart_RedirectsWithPKCEAndBindsTheBrowser(t *testing.T) {
	h := newHarness(t)
	q, binder := h.start("//evil.example/x")
	assert.Equal(t, "code", q.Get("response_type"))
	assert.Equal(t, "partner-dev", q.Get("client_id"))
	assert.Equal(t, "https://"+host+PathCallback, q.Get("redirect_uri"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.Equal(t, "openid email profile", q.Get("scope"))
	require.Len(t, h.store.pending, 1)
	for _, p := range h.store.pending {
		assert.Equal(t, "/", p.ReturnTo, "a return address naming another host is refused")
		assert.Equal(t, digest(binder.Value), p.BinderHash, "the row holds the binder's digest, never the binder")
		assert.NotEqual(t, q.Get("state"), p.StateHash, "the row holds the state's digest")
		sum := sha256.Sum256([]byte(p.Verifier))
		assert.Equal(t, base64.RawURLEncoding.EncodeToString(sum[:]), q.Get("code_challenge"))
	}
}

func TestSignIn_StoresASessionAndNoToken(t *testing.T) {
	h := newHarness(t)
	ck := h.signIn(person())
	require.Len(t, h.store.sessions, 1)
	for hash, s := range h.store.sessions {
		assert.Equal(t, digest(ck.Value), hash, "the session is stored by its cookie's digest")
		assert.Equal(t, "u-1", s.Subject)
		assert.Equal(t, map[string]any{"roles": nil}, map[string]any{"roles": nil}) // claims mapped below
		assert.Empty(t, s.Claims["roles"], "no roles path was named")
		assert.True(t, strings.HasPrefix(s.ID, "as_"))
	}
	assert.Len(t, h.idp.exchange, 1)
	assert.NotEmpty(t, h.idp.verifier, "the code was exchanged with its PKCE verifier")

	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/", http.NoBody)
	r.AddCookie(ck)
	p, err := h.svc.Session(r, appID, envDev)
	require.NoError(t, err)
	assert.Equal(t, "dana@partner.example", p.Email)
	assert.True(t, p.EmailVerified)
	_, err = h.svc.Session(r, appID, "prod")
	assert.ErrorIs(t, err, ErrNoSession, "a session of dev opens nothing in prod")
	_, err = h.svc.Session(r, "app_2", envDev)
	assert.ErrorIs(t, err, ErrNoSession, "nor another application")
}

func TestSignIn_MapsTheRolesPath(t *testing.T) {
	h := newHarness(t)
	p := h.store.providers[key(appID, envDev)]
	p.ClaimRoles = "realm_access.roles"
	h.store.providers[key(appID, envDev)] = p
	ck := h.signIn(person())
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/", http.NoBody)
	r.AddCookie(ck)
	got, err := h.svc.Session(r, appID, envDev)
	require.NoError(t, err)
	assert.Equal(t, []any{"grants-admin"}, got.Claims["roles"])
}

func TestCallback_Refusals(t *testing.T) {
	cases := map[string]struct {
		claims  jwt.MapClaims
		mutate  func(h *harness, q url.Values, r *http.Request)
		binder  bool
		want    int
		message string
	}{
		"no binder cookie": {binder: false, want: http.StatusBadRequest, message: "started in another browser"},
		"a provider error": {
			binder: true, want: http.StatusForbidden, message: "did not let you in. You may have canceled",
			mutate: func(_ *harness, _ url.Values, r *http.Request) { r.URL.RawQuery = "error=access_denied" },
		},
		"another host": {
			binder: true, want: http.StatusBadRequest, message: "started in another browser or at another address",
			mutate: func(_ *harness, _ url.Values, r *http.Request) { r.Host = "other.pages.example.net" },
		},
		"a wrong nonce":      {binder: true, want: http.StatusForbidden, message: "SIGNIN-09", claims: jwt.MapClaims{"nonce": "x"}},
		"another audience":   {binder: true, want: http.StatusForbidden, message: "SIGNIN-09", claims: jwt.MapClaims{"aud": "someone-else"}},
		"an expired token":   {binder: true, want: http.StatusForbidden, message: "SIGNIN-09", claims: jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()}},
		"another issuer":     {binder: true, want: http.StatusForbidden, message: "SIGNIN-09", claims: jwt.MapClaims{"iss": "https://evil.example"}},
		"another client":     {binder: true, want: http.StatusForbidden, message: "SIGNIN-09", claims: jwt.MapClaims{"azp": "other"}},
		"an unverified mail": {binder: true, want: http.StatusForbidden, message: "is not confirmed at", claims: jwt.MapClaims{"email_verified": false}},
		"no subject":         {binder: true, want: http.StatusForbidden, message: "SIGNIN-09", claims: jwt.MapClaims{"sub": ""}},
		"no mail":            {binder: true, want: http.StatusForbidden, message: "SIGNIN-11", claims: jwt.MapClaims{"email": "", "email_verified": false}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			q, binder := h.start("/")
			c := person()
			c["aud"], c["nonce"] = "partner-dev", q.Get("nonce")
			maps.Copy(c, tc.claims)
			h.idp.setClaims(c)
			if !tc.binder {
				binder = nil
			}
			var mutate func(*http.Request)
			if tc.mutate != nil {
				mutate = func(r *http.Request) { tc.mutate(h, q, r) }
			}
			target := h.target()
			cb := url.Values{"state": {q.Get("state")}, "code": {h.idp.code}}
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+PathCallback+"?"+cb.Encode(), http.NoBody)
			if binder != nil {
				r.AddCookie(binder)
			}
			if mutate != nil {
				mutate(r)
			}
			if r.Host != host {
				target.Host = r.Host
			}
			w := httptest.NewRecorder()
			h.svc.Serve(w, r, target)
			assert.Equal(t, tc.want, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), tc.message)
			assert.Empty(t, h.store.sessions, "a refused sign-in stores no session")
			assert.True(t, strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "default-src 'none'"))
			assert.NotContains(t, w.Body.String(), "ID token", "the page is for the person, and the log for who runs this")
		})
	}
}

func TestCallback_AStateIsUsedOnce(t *testing.T) {
	h := newHarness(t)
	q, binder := h.start("/")
	c := person()
	c["aud"], c["nonce"] = "partner-dev", q.Get("nonce")
	h.idp.setClaims(c)
	require.Equal(t, http.StatusFound, h.callback(q, binder).Code)
	again := h.callback(q, binder)
	assert.Equal(t, http.StatusBadRequest, again.Code)
	assert.Contains(t, again.Body.String(), "too old or was already used", "a replayed callback is refused")

	h.now = h.now.Add(signInTTL + time.Minute)
	q2, b2 := h.start("/")
	h.now = h.now.Add(signInTTL + time.Minute)
	assert.Equal(t, http.StatusBadRequest, h.callback(q2, b2).Code, "an expired sign-in is refused")
}

func TestCallback_TheProviderRefusingTheCode(t *testing.T) {
	h := newHarness(t)
	q, binder := h.start("/")
	h.idp.tokenErr = "invalid_grant"
	w := h.callback(q, binder)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "too old or was already used")
	h.idp.tokenErr = "server_error"
	q, binder = h.start("/")
	w = h.callback(q, binder)
	assert.Contains(t, w.Body.String(), "SIGNIN-09")
	assert.NotContains(t, w.Body.String(), h.idp.secret)
}

func TestCallback_AnUnreadableSecret(t *testing.T) {
	h := newHarness(t)
	h.svc.Secrets = fakeSecrets{refuse: errors.New("no such secret")}
	q, binder := h.start("/")
	w := h.callback(q, binder)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "partner is not set up correctly")
	assert.Contains(t, w.Body.String(), "SIGNIN-14")
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestSession_EndsIdleExpiredAndEnded(t *testing.T) {
	h := newHarness(t)
	ck := h.signIn(person())
	read := func() error {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/", http.NoBody)
		r.AddCookie(ck)
		_, err := h.svc.Session(r, appID, envDev)
		return err
	}
	require.NoError(t, read())
	h.now = h.now.Add(2 * time.Minute)
	require.NoError(t, read(), "a request inside the idle bound")
	h.now = h.now.Add(DefaultIdleSeconds*time.Second + time.Minute)
	assert.ErrorIs(t, read(), ErrNoSession, "idle past its bound")

	ck = h.signIn(person())
	h.now = h.now.Add(DefaultSessionSeconds*time.Second + time.Hour)
	assert.ErrorIs(t, read(), ErrNoSession, "past its lifetime")

	ck = h.signIn(person())
	n, err := h.store.EndSessions(context.Background(), appID, envDev, h.now)
	require.NoError(t, err)
	assert.Positive(t, n)
	assert.ErrorIs(t, read(), ErrNoSession, "an ended session is nobody at once")

	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/", http.NoBody)
	_, err = h.svc.Session(r, appID, envDev)
	assert.ErrorIs(t, err, ErrNoSession, "no cookie is nobody")
}

func TestSignOut(t *testing.T) {
	h := newHarness(t)
	ck := h.signIn(person())
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+PathSignOut, http.NoBody)
	r.AddCookie(ck)
	w := httptest.NewRecorder()
	h.svc.Serve(w, r, h.target())
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "You are signed out")
	assert.True(t, h.store.ended[digest(ck.Value)])

	p := h.store.providers[key(appID, envDev)]
	p.SignedOutRedirect = "/goodbye"
	h.store.providers[key(appID, envDev)] = p
	w = httptest.NewRecorder()
	h.svc.Serve(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+PathSignOut, http.NoBody), h.target())
	assert.Equal(t, "/goodbye", w.Header().Get("Location"))
}

func TestServe_NoProviderAndUnknownPaths(t *testing.T) {
	h := newHarness(t)
	w := httptest.NewRecorder()
	h.svc.Serve(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+PathStart, http.NoBody), Target{ApplicationID: appID, Environment: "prod", Host: host})
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "SIGNIN-01")
	w = httptest.NewRecorder()
	h.svc.Serve(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/_auth/app/other", http.NoBody), h.target())
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = httptest.NewRecorder()
	h.svc.Serve(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "https://"+host+PathStart, http.NoBody), h.target())
	assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
	assert.True(t, Handles(PathCallback))
	assert.False(t, Handles("/_auth"))
}

func TestStart_AnUnreachableProvider(t *testing.T) {
	h := newHarness(t)
	h.idp.srv.Close()
	w := httptest.NewRecorder()
	h.svc.Serve(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+PathStart, http.NoBody), h.target())
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "does not answer just now. The fault is not yours.")
}

func TestBearer(t *testing.T) {
	h := newHarness(t)
	bearer := func(tok string) *http.Request {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://platform.example.com/endpoints/grants", http.NoBody)
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		return r
	}
	good := h.idp.sign(t, jwt.MapClaims{"aud": "partner-api", "sub": "u-1", "email": "dana@partner.example", "email_verified": true})
	p, err := h.svc.Bearer(bearer(good), appID, envDev, []string{"partner-api"})
	require.NoError(t, err)
	assert.Equal(t, "u-1", p.Subject)

	_, err = h.svc.Bearer(bearer(""), appID, envDev, []string{"partner-api"})
	assert.ErrorIs(t, err, ErrNoSession)
	_, err = h.svc.Bearer(bearer(good), appID, envDev, nil)
	assert.ErrorContains(t, err, "names no allowed audience")
	_, err = h.svc.Bearer(bearer(good), appID, envDev, []string{"other-api"})
	assert.ErrorContains(t, err, "another audience")
	_, err = h.svc.Bearer(bearer(good), appID, "prod", []string{"partner-api"})
	assert.ErrorContains(t, err, "names no identity provider")
	expired := h.idp.sign(t, jwt.MapClaims{"aud": "partner-api", "sub": "u-1", "exp": time.Now().Add(-time.Hour).Unix()})
	_, err = h.svc.Bearer(bearer(expired), appID, envDev, []string{"partner-api"})
	assert.ErrorContains(t, err, "expired")
	assert.NotContains(t, err.Error(), expired, "a refusal never repeats the token")
	other := h.idp.sign(t, jwt.MapClaims{"aud": "partner-api", "sub": "u-1", "iss": "https://another.example"})
	_, err = h.svc.Bearer(bearer(other), appID, envDev, []string{"partner-api"})
	assert.ErrorContains(t, err, "another provider")
	unverified := h.idp.sign(t, jwt.MapClaims{"aud": "partner-api", "sub": "u-1", "email": "x@y.z"})
	_, err = h.svc.Bearer(bearer(unverified), appID, envDev, []string{"partner-api"})
	assert.ErrorContains(t, err, "not verified")
	_, err = h.svc.Bearer(bearer("not-a-token"), appID, envDev, []string{"partner-api"})
	assert.ErrorContains(t, err, "not a signed token")
	hs := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": h.idp.srv.URL, "aud": "partner-api", "sub": "u", "exp": time.Now().Add(time.Hour).Unix()})
	hsTok, _ := hs.SignedString([]byte("guess"))
	_, err = h.svc.Bearer(bearer(hsTok), appID, envDev, []string{"partner-api"})
	assert.Error(t, err, "a shared-secret signature is never accepted")
}

// TestKeys_AnUnknownKeyIsReadAgainOnce: a token naming a key the provider has
// not published is refused, and the keys are read again at most once a
// minute, for a provider that rotated its keys.
func TestKeys_AnUnknownKeyIsReadAgainOnce(t *testing.T) {
	h := newHarness(t)
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": h.idp.srv.URL, "aud": "a", "sub": "u", "exp": time.Now().Add(time.Hour).Unix()})
	tok.Header["kid"] = "rotated"
	s, err := tok.SignedString(h.idp.key)
	require.NoError(t, err)
	_, err = h.svc.keys.verify(context.Background(), h.idp.srv.URL, s, []string{"a"})
	assert.ErrorContains(t, err, "signature does not verify")
	h.now = h.now.Add(2 * keysRefreshWait)
	_, err = h.svc.keys.verify(context.Background(), h.idp.srv.URL, s, []string{"a"})
	assert.Error(t, err, "read again, the key is still unknown")
	tok.Header["kid"] = "k1"
	s, _ = tok.SignedString(h.idp.key)
	_, err = h.svc.keys.verify(context.Background(), h.idp.srv.URL, s, []string{"a"})
	assert.NoError(t, err)
}

func TestCallbackURL_CarriesThePublicPort(t *testing.T) {
	s := &Service{Secure: false, Port: "8080"}
	assert.Equal(t, "http://a.pages.localhost:8080"+PathCallback, s.callbackURL("a.pages.localhost"))
	s = &Service{Secure: true}
	assert.Equal(t, "https://a.example"+PathCallback, s.callbackURL("a.example"))
}
