package connregister

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// keeping is a connection store that holds one connection.
type keeping struct {
	inst *platform.ConnectionInstance
	fail bool
}

func (k *keeping) Get(context.Context, string, string) (*platform.ConnectionInstance, error) {
	if k.inst == nil {
		return nil, platform.ErrConnectionNotFound
	}
	return k.inst, nil
}

func (k *keeping) Set(_ context.Context, inst platform.ConnectionInstance) error {
	if k.fail {
		return assert.AnError
	}
	k.inst = &inst
	return nil
}

// registrar is an MCP server and an authorization server that registers
// clients, counting them.
type registrar struct {
	*httptest.Server
	made    int
	deleted []string
	token   string // the token endpoint it lists, "" for its own
}

func newRegistrar(t *testing.T) *registrar {
	t.Helper()
	require.NoError(t, egressguard.Configure(egressguard.Config{OAuthRegistrationAllowPrivateCIDRs: []string{"127.0.0.0/8"}}))
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
	g := &registrar{}
	mux := http.NewServeMux()
	g.Server = httptest.NewTLSServer(mux)
	t.Cleanup(g.Close)
	answer := func(w http.ResponseWriter, status int, v map[string]any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]any{"resource": g.URL + "/mcp", "authorization_servers": []string{g.URL}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		token := g.token
		if token == "" {
			token = g.URL + "/token"
		}
		answer(w, http.StatusOK, map[string]any{
			"issuer": g.URL, "authorization_endpoint": g.URL + "/a", "token_endpoint": token, "registration_endpoint": g.URL + "/r",
			"code_challenge_methods_supported": []string{"S256"},
		})
	})
	mux.HandleFunc("POST /r", func(w http.ResponseWriter, _ *http.Request) {
		g.made++
		id := fmt.Sprintf("c%d", g.made)
		answer(w, http.StatusCreated, map[string]any{
			"client_id": id, "client_secret": "s" + id, "registration_access_token": "t" + id, "registration_client_uri": g.URL + "/r/" + id,
		})
	})
	mux.HandleFunc("DELETE /r/{id}", func(w http.ResponseWriter, r *http.Request) {
		g.deleted = append(g.deleted, r.PathValue("id")+" "+r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNoContent)
	})
	return g
}

func (g *registrar) config() map[string]any {
	c := automaticConfig(nil)
	c["endpoint"] = g.URL + "/mcp"
	c["tls_ca_bundle_pem"] = "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(g.Certificate().Raw) + "\n-----END CERTIFICATE-----\n"
	return c
}

// save is what the admin API's save does around this package.
func save(t *testing.T, s *Service, store *keeping, sent map[string]any) int {
	t.Helper()
	config, v := s.Begin(context.Background(), "mcp", "crm", sent)
	w, r := post()
	if !v.Complete(w, r, config, "admin@example.com") {
		return w.Code
	}
	err := store.Set(r.Context(), platform.ConnectionInstance{Kind: "mcp", Name: "crm", Config: config})
	v.Settle(r.Context(), err == nil, "admin@example.com")
	return http.StatusOK
}

func TestAClientFollowsItsConnection(t *testing.T) {
	g := newRegistrar(t)
	store, tokens, events := &keeping{}, connoauth.NewMemoryStore(), authevents.NewMemoryStore()
	s := New(Config{
		Connections: store, Tokens: tokens, AuthEvents: authevents.NewWriter(events, nil), ClientName: "ACME", PublicBaseURL: "http://localhost:8080",
	})
	ctx := context.Background()
	key := connoauth.Key{Kind: "mcp", Name: "crm"}
	signIn := func() { require.NoError(t, tokens.Set(ctx, connoauth.PersistedToken{Key: key, AccessToken: "at"})) }
	signedIn := func() bool { _, err := tokens.Get(ctx, key); return err == nil }

	require.Equal(t, http.StatusOK, save(t, s, store, g.config()))
	assert.Equal(t, "sc1", store.inst.Config["oauth_client_secret"])
	assert.Equal(t, "tc1", store.inst.Config["oauth_registration_access_token"])
	signIn()
	require.Equal(t, http.StatusOK, save(t, s, store, g.config()))
	assert.Equal(t, 1, g.made, "the same address, the same client")
	assert.True(t, signedIn())

	mux := http.NewServeMux()
	activated := 0
	s.Register(mux, Routes{
		Mutable: true, FileDeclares: func(string, string) bool { return false }, Activate: func(platform.ConnectionInstance) { activated++ },
		Author: func(context.Context) string { return "second@example.com" },
	})
	again := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/connections/mcp/crm/register-oauth", http.NoBody))
		return w
	}
	w := again()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"client_id":"c2"`)
	assert.Contains(t, w.Body.String(), `"registered_by":"second@example.com"`)
	assert.NotContains(t, w.Body.String(), "sc2")
	assert.Equal(t, 1, activated)
	assert.False(t, signedIn())
	assert.Equal(t, []string{"c1 Bearer tc1"}, g.deleted)

	// One that is not stored is deleted, and the connection keeps what it had.
	store.fail = true
	assert.Equal(t, http.StatusInternalServerError, again().Code)
	store.fail = false
	assert.Equal(t, "c3 Bearer tc3", g.deleted[1])
	assert.Equal(t, "c2", store.inst.Config["oauth_client_id"])

	history, err := events.List(ctx, authevents.Filter{Kind: "mcp", Name: "crm", Limit: 10})
	require.NoError(t, err)
	kinds := map[authevents.Type]int{}
	for _, ev := range history {
		kinds[ev.Type]++
	}
	assert.Equal(t, map[authevents.Type]int{authevents.TypeClientRegistered: 2, authevents.TypeTokenDeletedAdmin: 1}, kinds)

	// A client of the administrator's own: the registered secret does not come
	// along under its placeholder.
	typed := maps.Clone(store.inst.Config)
	delete(typed, "oauth_registration")
	typed["oauth_client_secret"], typed["oauth_registration_access_token"] = "[REDACTED]", "[REDACTED]"
	config, v := s.Begin(ctx, "mcp", "crm", typed)
	require.NotNil(t, v)
	for _, key := range []string{"oauth_client_secret", "oauth_registration_access_token", "oauth_registration_details"} {
		assert.NotContains(t, config, key)
	}

	leaving := s.Leaving(ctx, "mcp", "crm")
	store.inst = nil
	leaving()
	assert.Equal(t, "c2 Bearer tc2", g.deleted[2])
}

// An address the registration accepts and a connection does not is refused, and
// its client deleted.
func TestAClientTheConnectionCannotUse(t *testing.T) {
	g := newRegistrar(t)
	store := &keeping{}
	s := New(Config{Connections: store, Tokens: connoauth.NewMemoryStore()})
	config := g.config()
	config["trust_level"] = "whatever"
	assert.Equal(t, http.StatusBadRequest, save(t, s, store, config))
	assert.Equal(t, []string{"c1 Bearer tc1"}, g.deleted)
	assert.Nil(t, store.inst)
	g.token = "https://10.0.0.1/token"
	assert.Equal(t, http.StatusBadRequest, save(t, s, store, g.config()))
	assert.Equal(t, 1, g.made, "nothing is registered with a server that names an address inside the network")
}

// SignOut ends a sign-in of any kind of connection and says whether there was
// one (#3470).
func TestSignOut(t *testing.T) {
	ctx := context.Background()
	var none *Service
	ended, err := none.SignOut(ctx, "api", "shop", "admin@example.com")
	require.NoError(t, err)
	assert.False(t, ended)

	tokens, key := connoauth.NewMemoryStore(), connoauth.Key{Kind: "api", Name: "shop"}
	s := New(Config{Tokens: tokens, AuthEvents: authevents.NewWriter(authevents.NewMemoryStore(), nil)})
	ended, err = s.SignOut(ctx, "api", "shop", "admin@example.com")
	require.NoError(t, err)
	assert.False(t, ended)
	require.NoError(t, tokens.Set(ctx, connoauth.PersistedToken{Key: key, AccessToken: "t"}))
	ended, err = s.SignOut(ctx, "api", "shop", "admin@example.com")
	require.NoError(t, err)
	assert.True(t, ended)
	_, err = tokens.Get(ctx, key)
	require.ErrorIs(t, err, connoauth.ErrTokenNotFound)

	_, err = New(Config{Tokens: brokenTokens{}}).SignOut(ctx, "api", "shop", "admin@example.com")
	require.ErrorIs(t, err, assert.AnError)
}

// With another CA to trust the client is registered again, as at another
// address.
func TestAClientIsRegisteredAgainForAnotherCA(t *testing.T) {
	g := newRegistrar(t)
	store := &keeping{}
	s := New(Config{Connections: store, Tokens: connoauth.NewMemoryStore(), PublicBaseURL: "https://platform.example"})
	require.Equal(t, http.StatusOK, save(t, s, store, g.config()))
	require.Equal(t, http.StatusOK, save(t, s, store, g.config()))
	assert.Equal(t, 1, g.made, "the same settings keep it")
	twice := g.config()
	twice["tls_ca_bundle_pem"] = fmt.Sprint(twice["tls_ca_bundle_pem"], twice["tls_ca_bundle_pem"])
	require.Equal(t, http.StatusOK, save(t, s, store, twice))
	assert.Equal(t, 2, g.made)
}
