package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/connregister"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// problemFields are the settings a refusal asks to be entered again.
func problemFields(t *testing.T, rec *httptest.ResponseRecorder) []any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	assert.Equal(t, "urn:mcp-data-platform:problem:enter-secret-again", body["type"])
	fields, _ := body["fields"].([]any)
	return fields
}

// addressHandler saves connections with their sign-ins and stored secrets, and
// put answers with what a save said.
func addressHandler(t *testing.T, store *mockConnectionStore, tokens connoauth.Store, audited *auditEvents) (put func(config string) string) {
	t.Helper()
	h := NewHandler(Deps{
		Config: testConfig(), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"}, AuditLogger: audited,
		Secrets: fakeSecretScopes{"shop-key": {Name: "shop-key", AllowConnections: []string{"shop"}}}, ClientRegistration: connregister.New(connregister.Config{Connections: store, Tokens: tokens}),
	}, nil)
	return func(config string) string {
		rec := putConnection(t, h, "shop", `{"config":`+config+`}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out connectionSaveResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return strings.Join(out.Warnings, " ")
	}
}

// A renewal that is under way while the address changes does not bring the
// sign-in back (#3470).
func TestARenewalUnderWayEndsWithTheSignIn(t *testing.T) {
	asked, answer := make(chan struct{}), make(chan struct{})
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(asked)
		<-answer
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"late","refresh_token":"late","expires_in":3600}`))
	}))
	defer idp.Close()
	config := map[string]any{
		"base_url": "https://api.example.com", "auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_token_url": idp.URL,
		"oauth_authorization_url": "https://id.example.com/a", "oauth_client_id": "c", "oauth_client_secret": "s",
	}
	store := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "shop", Config: config}}
	ctx, tokens, key := context.Background(), connoauth.NewMemoryStore(), connoauth.Key{Kind: "api", Name: "shop"}
	require.NoError(t, tokens.Set(ctx, connoauth.PersistedToken{Key: key, AccessToken: "t", RefreshToken: "r"}))
	put := addressHandler(t, store, tokens, &auditEvents{})

	renewed := make(chan error, 1)
	go func() {
		renewed <- connoauth.NewSource(tokens, key, connoauth.Config{TokenURL: idp.URL, ClientID: "c", ClientSecret: "s", SentTo: []string{"https://api.example.com"}}).Reacquire(ctx)
	}()
	<-asked
	said := put(`{"base_url":"https://api.other.example","auth_mode":"oauth","oauth_grant":"authorization_code","oauth_token_url":"` + idp.URL + `","oauth_authorization_url":"https://id.example.com/a","oauth_client_id":"c","oauth_client_secret":"typed"}`)
	assert.Contains(t, said, "The address was changed, so the sign-in was ended.")
	close(answer)
	require.ErrorIs(t, <-renewed, connoauth.ErrNeedsReauth)
	_, err := tokens.Get(ctx, key)
	require.ErrorIs(t, err, connoauth.ErrTokenNotFound)
}

// What is still kept under the name of a new connection, or of one that cannot
// be read any more, is not its sign-in.
func TestANewConnectionHasNoSignIn(t *testing.T) {
	ctx := context.Background()
	for kind, tc := range map[string]struct {
		read   error
		config map[string]any
	}{
		"api":     {platform.ErrConnectionNotFound, map[string]any{"base_url": "https://api.example.com", "auth_mode": "none"}},
		"graphql": {errors.New("does not open"), map[string]any{"endpoint_url": "https://api.example.com/graphql", "auth_mode": "none"}},
	} {
		key, tokens := connoauth.Key{Kind: kind, Name: "shop"}, connoauth.NewMemoryStore()
		require.NoError(t, tokens.Set(ctx, connoauth.PersistedToken{Key: key, AccessToken: "t"}))
		h := NewHandler(Deps{
			Config: testConfig(), ConnectionStore: &mockConnectionStore{getErr: tc.read}, ConfigStore: &mockConfigStore{mode: "database"},
			ClientRegistration: connregister.New(connregister.Config{Tokens: tokens}),
		}, nil)
		rec := putConnectionConfig(t, h, kind, "shop", tc.config)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "An earlier sign-in for a connection with this name was ended.", kind)
		_, err := tokens.Get(ctx, key)
		require.ErrorIs(t, err, connoauth.ErrTokenNotFound, kind)
	}
}

// A stored secret that a connection did not name before is told and audited,
// whatever the save changes besides.
func TestAStoredSecretThatIsNewToAConnectionIsTold(t *testing.T) {
	typed := map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": "typed"}
	for name, store := range map[string]*mockConnectionStore{
		"a new connection":          {getErr: platform.ErrConnectionNotFound},
		"in place of a typed value": {getResult: &platform.ConnectionInstance{Kind: "api", Name: "shop", Config: typed}},
	} {
		audited := &auditEvents{}
		put := addressHandler(t, store, connoauth.NewMemoryStore(), audited)
		said := put(`{"base_url":"https://api.example.com","auth_mode":"bearer","credential":"{{secret:shop-key}}"}`)
		assert.Contains(t, said, "The stored secret shop-key is now sent to the address of this connection.", name)
		require.Len(t, audited.events, 1, name)
		assert.Equal(t, []string{"shop-key"}, audited.events[0].Parameters["secrets"], name)
	}
}

// A save keeps a secret only at the address it was saved for (#3470): the same
// rule a try has.
func TestASaveKeepsASecretOnlyAtItsAddress(t *testing.T) {
	store := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "shop", Config: map[string]any{
		"base_url": "https://api.example.com/v1", "auth_mode": "bearer", "credential": "hidden-1",
		"static_headers": map[string]any{"X-Account": "hidden-2"},
	}}}
	h := connTestHandler(store, true)
	with := func(base, credential string) string {
		return `{"config":{"base_url":"` + base + `","auth_mode":"bearer","credential":"` + credential + `","static_headers":{"X-Account":"[REDACTED]"}}}`
	}

	refused := putConnection(t, h, "shop", with("https://api.other.example/v1", "[REDACTED]"))
	assert.Equal(t, http.StatusBadRequest, refused.Code)
	assert.Equal(t, []any{"credential", "static_headers.X-Account"}, problemFields(t, refused))
	assert.NotContains(t, refused.Body.String(), "hidden")
	refused = putConnection(t, h, "shop", with("http://api.example.com/v1", "typed"))
	assert.Equal(t, http.StatusBadRequest, refused.Code)
	assert.Equal(t, []any{"static_headers.X-Account"}, problemFields(t, refused))
	assert.Empty(t, store.setCalls, "nothing is stored")

	kept := putConnection(t, h, "shop", with("https://API.example.com:443/v2", "[REDACTED]"))
	require.Equal(t, http.StatusOK, kept.Code, kept.Body.String())
	require.Len(t, store.setCalls, 1)
	assert.Equal(t, "hidden-1", store.setCalls[0].Config["credential"])
	assert.Equal(t, map[string]any{"X-Account": "hidden-2"}, store.setCalls[0].Config["static_headers"])
}

// A stored secret is not entered again, since its own list of connections says
// who may use it. That it goes to a new address is said and audited, and a
// sign-in for the old address ends (#3470).
func TestASaveToANewAddressIsToldAndAudited(t *testing.T) {
	config := map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": "{{secret:shop-key}}"}
	store := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "shop", Config: config}}
	tokens, audited := connoauth.NewMemoryStore(), &auditEvents{}
	key := connoauth.Key{Kind: "api", Name: "shop"}
	signIn := func() {
		require.NoError(t, tokens.Set(context.Background(), connoauth.PersistedToken{Key: key, AccessToken: "t"}))
	}
	signIn()
	save := addressHandler(t, store, tokens, audited)
	put := func(base string) string {
		return save(`{"base_url":"` + base + `","auth_mode":"bearer","credential":"{{secret:shop-key}}"}`)
	}

	same := put("https://api.example.com/v2")
	assert.NotContains(t, same, "address")
	assert.Empty(t, audited.events)
	_, err := tokens.Get(context.Background(), key)
	require.NoError(t, err, "the sign-in stays at the same address")

	said := put("https://api.other.example")
	assert.Contains(t, said, "The address was changed, so the sign-in was ended.")
	assert.Contains(t, said, "The stored secret shop-key is now sent to a different address (changed: base_url).")
	_, err = tokens.Get(context.Background(), key)
	require.ErrorIs(t, err, connoauth.ErrTokenNotFound)
	require.Len(t, audited.events, 1)
	assert.Equal(t, "connection_secret_new_address", audited.events[0].ToolName)
	assert.Equal(t, []string{"shop-key"}, audited.events[0].Parameters["secrets"])
	assert.Equal(t, []string{"base_url"}, audited.events[0].Parameters["changed"])
}
