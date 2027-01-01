// Package idptest is an identity provider for the tests of the desktop
// app's sign-in. It answers as Keycloak 26 was seen to answer: a refresh token
// used twice under rotation ends the sign-in it belongs to, a person without
// the offline role is refused when the code is exchanged, and a disabled
// person is refused at the next refresh.
package idptest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// The platform's client at the provider.
const (
	ClientID     = "portal"
	ClientSecret = "portal-secret"
)

const (
	keyID   = "key-1"
	keyBits = 3072
	// accessSeconds is how long an access token works.
	accessSeconds = 300
	// paramError is the field an OAuth error is named in.
	paramError = "error"
)

// Person is an account at the provider.
type Person struct {
	Subject, Email, First, Last string
	Roles                       []string
	// NoOffline is a person without the role for offline_access.
	NoOffline bool
	Disabled  bool
}

// Provider is an identity provider.
type Provider struct {
	*httptest.Server
	key *rsa.PrivateKey

	mu sync.Mutex
	// callback is the one address a sign-in goes back to.
	callback string
	// person signs in next.
	person *Person
	// rotates replaces a refresh token each time it is used.
	rotates bool
	// down answers every request to the token endpoint with a 503.
	down bool
	// slow is how long the token endpoint takes.
	slow time.Duration
	// refuses is the error the next sign-in comes back with.
	refuses string
	// noIDToken leaves the id_token out of a refresh.
	noIDToken bool

	codes     map[string]*login
	tokens    map[string]*login
	issued    []string
	asked     []url.Values // the authorization requests
	refreshes int
}

// login is one sign-in at the provider.
type login struct {
	person              *Person
	challenge, redirect string
	offline, over       bool
	refresh             string
}

// New is a provider at which person signs in.
func New(t *testing.T, person *Person) *Provider {
	t.Helper()
	p := &Provider{person: person, codes: map[string]*login{}, tokens: map[string]*login{}}
	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	require.NoError(t, err)
	p.key = key
	p.Server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Close)
	return p
}

func (p *Provider) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		answer(w, http.StatusOK, map[string]any{
			"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"end_session_endpoint": p.URL + "/logout", "jwks_uri": p.URL + "/keys",
			"scopes_supported": []string{"openid", "profile", "email", "offline_access"},
		})
	case "/keys":
		answer(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": keyID, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes()),
		}}})
	case "/authorize":
		p.authorize(w, r)
	case "/token":
		p.token(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// Register names the address a sign-in goes back to. A request with another
// address is refused.
func (p *Provider) Register(callback string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callback = callback
}

// Set changes the provider while nobody asks it.
func (p *Provider) Set(change func(p *Settings)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := Settings{Person: p.person, Rotates: p.rotates, Down: p.down, Slow: p.slow, Refuses: p.refuses, NoIDToken: p.noIDToken}
	change(&s)
	p.person, p.rotates, p.down, p.slow, p.refuses, p.noIDToken = s.Person, s.Rotates, s.Down, s.Slow, s.Refuses, s.NoIDToken
}

// Settings are what a test changes.
type Settings struct {
	// Person signs in next.
	Person *Person
	// Rotates replaces a refresh token each time it is used.
	Rotates bool
	// Down answers the token endpoint with 503, after Slow.
	Down bool
	Slow time.Duration
	// Refuses is the error the next sign-in comes back with.
	Refuses string
	// NoIDToken leaves the id_token out of a refresh.
	NoIDToken bool
}

// Asked are the authorization requests so far.
func (p *Provider) Asked() []url.Values {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

// Refreshes is how often a refresh token was used.
func (p *Provider) Refreshes() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refreshes
}

// Secrets are every token given out so far.
func (p *Provider) Secrets() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.issued)
}

func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	q := r.URL.Query()
	p.asked = append(p.asked, q)
	if p.callback == "" || q.Get("redirect_uri") != p.callback {
		answer(w, http.StatusBadRequest, map[string]string{paramError: "invalid_redirect_uri"})
		return
	}
	back := url.Values{"state": {q.Get("state")}}
	if p.refuses != "" {
		back.Set(paramError, p.refuses)
		p.refuses = ""
	} else {
		code := random()
		p.codes[code] = &login{person: p.person, challenge: q.Get("code_challenge"), redirect: p.callback, offline: strings.Contains(q.Get("scope"), "offline_access")}
		back.Set("code", code)
	}
	w.Header().Set("Location", p.callback+"?"+back.Encode())
	w.WriteHeader(http.StatusFound)
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	slow := p.slow
	p.mu.Unlock()
	select {
	case <-time.After(slow):
	case <-r.Context().Done():
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if r.PostFormValue("client_id") != ClientID || r.PostFormValue("client_secret") != ClientSecret {
		answer(w, http.StatusUnauthorized, map[string]string{paramError: "invalid_client"})
		return
	}
	if r.PostFormValue("grant_type") == "refresh_token" {
		p.refresh(w, r.PostFormValue("refresh_token"))
		return
	}
	p.exchange(w, r)
}

// exchange answers a code. The mutex is held.
func (p *Provider) exchange(w http.ResponseWriter, r *http.Request) {
	in := p.codes[r.PostFormValue("code")]
	delete(p.codes, r.PostFormValue("code"))
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	switch {
	case in == nil, in.redirect != r.PostFormValue("redirect_uri"), in.challenge != base64.RawURLEncoding.EncodeToString(sum[:]):
		answer(w, http.StatusBadRequest, map[string]string{paramError: "invalid_grant"})
	case in.offline && in.person.NoOffline:
		answer(w, http.StatusBadRequest, map[string]string{paramError: "not_allowed", "error_description": "Offline tokens not allowed for the user or client"})
	default:
		p.give(w, in, true)
	}
}

func (p *Provider) refresh(w http.ResponseWriter, token string) {
	p.refreshes++
	in := p.tokens[token]
	if in != nil && in.refresh != token {
		in.over = true // a token that was replaced is used again
	}
	if in == nil || in.over || in.person.Disabled {
		answer(w, http.StatusBadRequest, map[string]string{paramError: "invalid_grant", "error_description": "User disabled"})
		return
	}
	p.give(w, in, !p.noIDToken)
}

// give answers with the tokens of a sign-in. The mutex is held.
func (p *Provider) give(w http.ResponseWriter, in *login, idToken bool) {
	if in.refresh == "" || p.rotates {
		in.refresh = "refresh-" + random()
		p.tokens[in.refresh] = in
	}
	access := "access-" + random()
	p.issued = append(p.issued, in.refresh, access)
	out := map[string]any{"access_token": access, "refresh_token": in.refresh, "token_type": "Bearer", "expires_in": accessSeconds}
	if idToken {
		id := p.idToken(in.person)
		p.issued = append(p.issued, id)
		out["id_token"] = id
	}
	answer(w, http.StatusOK, out)
}

func (p *Provider) idToken(who *Person) string {
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": p.URL, "aud": ClientID, "sub": who.Subject, "email": who.Email, "email_verified": true,
		"given_name": who.First, "family_name": who.Last, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
		"realm_access": map[string]any{"roles": who.Roles}, "jti": random(),
	})
	token.Header["kid"] = keyID
	signed, _ := token.SignedString(p.key)
	return signed
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}

func random() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
