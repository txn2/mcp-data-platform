package appidentity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// memStore is the Store in memory.
type memStore struct {
	mu        sync.Mutex
	providers map[string]Provider
	pending   map[string]pending
	sessions  map[string]*Session
	ended     map[string]bool
	accounts  map[string]CaptureAccount
	fail      error
}

func newMemStore() *memStore {
	return &memStore{accounts: map[string]CaptureAccount{}, providers: map[string]Provider{}, pending: map[string]pending{}, sessions: map[string]*Session{}, ended: map[string]bool{}}
}

func key(app, env string) string { return app + "/" + env }

func (m *memStore) Provider(_ context.Context, appID, env string) (*Provider, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	p, ok := m.providers[key(appID, env)]
	if !ok {
		return nil, ErrNotFound
	}
	return &p, nil
}

func (m *memStore) Providers(_ context.Context, appID string) ([]Provider, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Provider{}
	for k, p := range m.providers {
		if strings.HasPrefix(k, appID+"/") {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memStore) PutProvider(_ context.Context, p *Provider) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providers[key(p.ApplicationID, p.Environment)] = *p
	return nil
}

func (m *memStore) DeleteProvider(_ context.Context, appID, env string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.providers, key(appID, env))
	for h, s := range m.sessions {
		if s.ApplicationID == appID && s.Environment == env {
			m.ended[h] = true
		}
	}
	return nil
}

func (m *memStore) beginSignIn(_ context.Context, p pending) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending[p.StateHash] = p
	return nil
}

func (m *memStore) takeSignIn(_ context.Context, stateHash string, now time.Time) (*pending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[stateHash]
	delete(m.pending, stateHash)
	if !ok || now.After(p.ExpiresAt) {
		return nil, nil //nolint:nilnil // none
	}
	return &p, nil
}

func (m *memStore) createSession(_ context.Context, idHash string, s *Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *s
	m.sessions[idHash] = &cp
	return nil
}

func (m *memStore) session(_ context.Context, idHash string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[idHash]
	if !ok || m.ended[idHash] {
		return nil, ErrNoSession
	}
	cp := *s
	return &cp, nil
}

func (m *memStore) touch(_ context.Context, idHash string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[idHash]; ok {
		s.LastSeenAt = now
	}
	return nil
}

func (m *memStore) Sessions(_ context.Context, appID, env string, now time.Time) ([]Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Session{}
	for h, s := range m.sessions {
		if s.ApplicationID == appID && s.Environment == env && !m.ended[h] && now.Before(s.EndsAt()) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (m *memStore) EndSession(_ context.Context, appID, env, id string, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for h, s := range m.sessions {
		if s.ApplicationID == appID && s.Environment == env && s.ID == id && !m.ended[h] {
			m.ended[h] = true
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) EndSessions(_ context.Context, appID, env string, _ time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for h, s := range m.sessions {
		if s.ApplicationID == appID && s.Environment == env && !m.ended[h] {
			m.ended[h] = true
			n++
		}
	}
	return n, nil
}

func (m *memStore) endByHash(_ context.Context, idHash string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ended[idHash] = true
	return nil
}

// fakeSecrets answers the one secret it holds for the reserved use.
type fakeSecrets struct {
	name, value string
	refuse      error
}

func (f fakeSecrets) UseValue(_ context.Context, name, use, _ string, _ bool) (string, error) {
	if f.refuse != nil {
		return "", f.refuse
	}
	if name != f.name || use != SecretUse {
		return "", errors.New("secret " + name + " may not be used as a " + use + " key")
	}
	return f.value, nil
}

var (
	keyOnce sync.Once
	rsaKey  *rsa.PrivateKey
)

func signingKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	keyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		rsaKey = k
	})
	return rsaKey
}

// fakeProvider is an OpenID Connect provider: its description, keys, and a
// token endpoint that answers the code it was told to with claims.
type fakeProvider struct {
	srv      *httptest.Server
	key      *rsa.PrivateKey
	mu       sync.Mutex
	claims   jwt.MapClaims
	code     string
	secret   string
	verifier string
	tokenErr string
	signOut  string
	exchange []url.Values
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	f := &fakeProvider{key: signingKey(t), code: "the-code", secret: "s3cr3t-value"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/auth", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/keys", "end_session_endpoint": f.signOut,
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		pub := f.key.PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "k1", "kty": "RSA", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.exchange = append(f.exchange, r.PostForm)
		_, pass, _ := r.BasicAuth()
		pass, _ = url.QueryUnescape(pass)
		switch {
		case f.tokenErr != "":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": f.tokenErr})
			return
		case pass != f.secret, r.PostForm.Get("code") != f.code:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		f.verifier = r.PostForm.Get("code_verifier")
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": f.sign(t, f.claims), "access_token": "opaque"})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// sign signs claims with the provider's key, issuer and kid filled when unset.
func (f *fakeProvider) sign(t *testing.T, c jwt.MapClaims) string {
	t.Helper()
	out := jwt.MapClaims{"iss": f.srv.URL, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
	maps.Copy(out, c)
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, out)
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *fakeProvider) setClaims(c jwt.MapClaims) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claims = c
}

func (m *memStore) confirmCaptureAccount(_ context.Context, a *CaptureAccount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.accounts[a.UserID+"/"+key(a.ApplicationID, a.Environment)] = *a
	return nil
}

func (m *memStore) captureAccount(_ context.Context, userID, appID, env string) (*CaptureAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	a, ok := m.accounts[userID+"/"+key(appID, env)]
	if !ok {
		return nil, ErrNotConfirmed
	}
	return &a, nil
}

func (m *memStore) removeCaptureAccount(_ context.Context, userID, appID, env string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := userID + "/" + key(appID, env)
	_, ok := m.accounts[k]
	delete(m.accounts, k)
	return ok, m.fail
}

func (m *memStore) sessionOf(_ context.Context, a *CaptureAccount, now time.Time) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for h, s := range m.sessions {
		if s.ApplicationID == a.ApplicationID && s.Environment == a.Environment && s.Issuer == a.Issuer && s.Subject == a.Subject && !m.ended[h] && now.Before(s.EndsAt()) {
			cp := *s
			return &cp, nil
		}
	}
	return nil, ErrNoSession
}

func (m *memStore) SessionCounts(ctx context.Context, appID string, now time.Time) (map[string]int, error) {
	out := map[string]int{}
	for _, env := range []string{"dev", "prod"} {
		list, err := m.Sessions(ctx, appID, env, now)
		if err != nil {
			return nil, err
		}
		out[env] = len(list)
	}
	return out, nil
}
