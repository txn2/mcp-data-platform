package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/connsave"
	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// fakeSecretScopes is the secret store as the admin save reads it: scope,
// never value.
type fakeSecretScopes map[string]secretstore.Secret

func (f fakeSecretScopes) Get(_ context.Context, name string) (secretstore.Secret, error) {
	if name == "down" {
		return secretstore.Secret{}, errors.New("database down")
	}
	sec, ok := f[name]
	if !ok {
		return secretstore.Secret{}, secretstore.ErrNotFound
	}
	return sec, nil
}

func (f fakeSecretScopes) Waiting(context.Context) ([]string, error) {
	if _, down := f["down"]; down {
		return nil, errors.New("database down")
	}
	var out []string
	for name, sec := range f {
		if sec.Waiting {
			out = append(out, name)
		}
	}
	return out, nil
}

// issueSecrets holds the issue's PAT (#2066), allowed only on "tableau", and
// two that the save refuses for their scope.
var issueSecrets = fakeSecretScopes{
	"tableau-rest": {Name: "tableau-rest", AllowConnections: []string{"tableau"}},
	"elsewhere":    {Name: "elsewhere", AllowConnections: []string{"other"}},
	"finance-only": {Name: "finance-only", AllowConnections: []string{"tableau"}, AllowPersonas: []string{"finance"}},
}

// tableauConnection is the issue's session_login connection.
const tableauConnection = `{"config":{
	"base_url":"https://tableau.example.com/api/3.22",
	"auth_mode":"session_login",
	"session_login_url":"auth/signin",
	"session_login_body":"{\"credentials\":{\"personalAccessTokenName\":\"plexara-rest\",\"personalAccessTokenSecret\":\"{{secret:tableau-rest}}\",\"site\":{\"contentUrl\":\"acme\"}}}",
	"session_token_source":"body:credentials.token",
	"session_token_header":"X-Tableau-Auth"}}`

// detailOf is a refusal's problem detail, as an operator reads it.
func detailOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Detail string `json:"detail"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &p))
	return p.Detail
}

func secretsHandler(store *mockConnectionStore, secrets SecretScopes) *Handler {
	h := connTestHandler(store, true)
	h.deps.Secrets = secrets
	return h
}

func TestSaveStoresASecretReferenceAsWrittenAndReadsItBack(t *testing.T) {
	store := &mockConnectionStore{}
	h := secretsHandler(store, issueSecrets)

	w := putConnection(t, h, "tableau", tableauConnection)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, store.setCalls, 1)
	stored := store.setCalls[0].Config
	assert.Contains(t, stored["session_login_body"], "{{secret:tableau-rest}}", "stored as written, never resolved")

	// A credential that is only a reference reads back as written, not as
	// [REDACTED]: it names a secret and holds none.
	w = putConnection(t, h, "tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer",
		"credential":"{{secret:tableau-rest}}","static_headers":{"X-Sub":"{{secret:tableau-rest}}","X-Plain":"literal"}}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var inst platform.ConnectionInstance
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &inst))
	assert.Equal(t, "{{secret:tableau-rest}}", inst.Config["credential"])
	headers, _ := inst.Config["static_headers"].(map[string]any)
	assert.Equal(t, "{{secret:tableau-rest}}", headers["X-Sub"])
	assert.Equal(t, connredacted.Placeholder, headers["X-Plain"], "a literal value is still redacted")
}

func TestSaveRefusesAnUnusableSecretReference(t *testing.T) {
	cases := map[string]struct {
		name, body, want string
	}{
		"not allowed on the connection": {
			"tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer","credential":"{{secret:elsewhere}}"}}`,
			`field credential: secret "elsewhere" may not be used by connection "tableau"; it is allowed on other`,
		},
		"missing": {
			"tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer","credential":"{{secret:nope}}"}}`,
			`field credential names secret "nope", which does not exist`,
		},
		"limited to personas": {
			"tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer","credential":"{{secret:finance-only}}"}}`,
			"clear its allow_personas",
		},
		"a field nothing fills": {
			"tableau", `{"config":{"base_url":"https://t.example.com/{{secret:tableau-rest}}","auth_mode":"none"}}`,
			"field base_url names a stored secret, which a api connection does not fill there",
		},
		"malformed": {
			"tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer","credential":"{{secret:Tableau}}"}}`,
			"not {{secret:<name>}}",
		},
		"a one-time code": {
			"tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer","credential":"{{totp:tableau-rest}}"}}`,
			"filled only in an api call's request",
		},
		"unreadable": {
			"tableau", `{"config":{"base_url":"https://t.example.com","auth_mode":"bearer","credential":"{{secret:down}}"}}`,
			"could not be read",
		},
		"the issue's body on another connection": {
			"other", tableauConnection,
			`secret "tableau-rest" may not be used by connection "other"`,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			store := &mockConnectionStore{}
			w := putConnection(t, secretsHandler(store, issueSecrets), c.name, c.body)
			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Contains(t, detailOf(t, w), c.want)
			assert.Empty(t, store.setCalls, "nothing was stored")
		})
	}
}

func TestSaveRefusesAReferenceWithoutASecretStore(t *testing.T) {
	store := &mockConnectionStore{}
	w := putConnection(t, secretsHandler(store, nil), "tableau", tableauConnection)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, detailOf(t, w), "stored secrets are not available")
}

// The portal sends a stored session_login_secret back as [REDACTED]. When the
// body now names a stored secret instead, that carried value is dropped
// rather than merged back and refused (#2066).
func TestSaveDropsACarriedSessionSecret(t *testing.T) {
	store := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "tableau", Config: map[string]any{
		"session_login_secret": "old-pat-value",
	}}}
	body := strings.Replace(tableauConnection, `"auth_mode":"session_login",`, `"auth_mode":"session_login","session_login_secret":"[REDACTED]",`, 1)
	w := putConnection(t, secretsHandler(store, issueSecrets), "tableau", body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, store.setCalls[0].Config, "session_login_secret")

	// A new value typed beside a body with nowhere to put it is still refused.
	store = &mockConnectionStore{}
	body = strings.Replace(tableauConnection, `"auth_mode":"session_login",`, `"auth_mode":"session_login","session_login_secret":"typed-now",`, 1)
	w = putConnection(t, secretsHandler(store, issueSecrets), "tableau", body)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "so clear it")
}

func TestCheckSecretReferencesByKind(t *testing.T) {
	h := secretsHandler(&mockConnectionStore{}, fakeSecretScopes{
		"vendor-token": {Name: "vendor-token", AllowConnections: []string{"vendor"}},
	})
	ctx := context.Background()
	check := func(ctx context.Context, kind, name string, config map[string]any) error {
		_, err := h.saver().SecretReferences(ctx, kind, name, config)
		return err
	}
	// An mcp connection is addressed by its connection_name.
	require.NoError(t, check(ctx, connectionKindMCP, "instance", map[string]any{
		"credential": "{{secret:vendor-token}}", "connection_name": "vendor",
	}))
	err := check(ctx, connectionKindMCP, "instance", map[string]any{"credential": "{{secret:vendor-token}}"})
	require.ErrorContains(t, err, `connection "instance"`)
	// A trino connection fills its password (#1806), and nothing else.
	require.NoError(t, check(ctx, connectionKindTrino, "vendor", map[string]any{"password": "{{secret:vendor-token}}"}))
	err = check(ctx, connectionKindTrino, "vendor", map[string]any{"host": "{{secret:vendor-token}}"})
	require.ErrorContains(t, err, "may be named in password")
	err = check(ctx, connectionKindTrino, "other", map[string]any{"password": "{{secret:vendor-token}}"})
	require.ErrorContains(t, err, `connection "other"`)
	require.NoError(t, check(ctx, connectionKindTrino, "vendor", map[string]any{"password": "plain"}))
}

// waitingSecrets are two secrets an administrator created without a value,
// and one that has its own (#3199).
var waitingSecrets = fakeSecretScopes{
	"ship-key":  {Name: "ship-key", AllowConnections: []string{"shipping"}, Waiting: true},
	"ship-user": {Name: "ship-user", AllowConnections: []string{"shipping"}, Waiting: true},
	"known-key": {Name: "known-key", AllowConnections: []string{"shipping"}},
	"elsewhere": {Name: "elsewhere", AllowConnections: []string{"other"}, Waiting: true},
}

func TestAConnectionNamingAWaitingSecretSavesAndSaysSo(t *testing.T) {
	store := &mockConnectionStore{}
	h := secretsHandler(store, waitingSecrets)
	basic := `{"config":{"base_url":"https://ship.example.com","auth_mode":"basic","username":"{{secret:ship-user}}","password":"{{secret:ship-key}}"}}`
	w := putConnection(t, h, "shipping", basic)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"waiting_for":["ship-key","ship-user"]`)
	require.Len(t, store.setCalls, 1)
	assert.Equal(t, "{{secret:ship-key}}", store.setCalls[0].Config["password"], "stored as written")

	// One that has its value waits for nothing, and says so with a list.
	known := `{"config":{"base_url":"https://ship.example.com","auth_mode":"bearer","credential":"{{secret:known-key}}"}}`
	w = putConnection(t, h, "shipping", known)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"waiting_for":[]`)

	// Waiting relaxes nothing about which connections may use a secret.
	w = putConnection(t, h, "shipping", strings.Replace(known, "known-key", "elsewhere", 1))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, detailOf(t, w), "may not be used by connection")
	w = putConnection(t, h, "shipping", strings.Replace(known, "known-key", "never-created", 1))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, detailOf(t, w), "does not exist")
}

func TestWaitingConnectionsAreReadAsWaiting(t *testing.T) {
	inst := platform.ConnectionInstance{Kind: "api", Name: "shipping", Config: map[string]any{
		"base_url": "https://ship.example.com", "auth_mode": "bearer", "credential": "{{secret:ship-key}}",
	}}
	h := secretsHandler(&mockConnectionStore{getResult: &inst, instances: []platform.ConnectionInstance{inst}}, waitingSecrets)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody))
		return w
	}
	one := get("/api/v1/admin/connection-instances/api/shipping")
	require.Equal(t, http.StatusOK, one.Code, one.Body.String())
	assert.Contains(t, one.Body.String(), `"waiting_for":["ship-key"]`)
	list := get("/api/v1/admin/connection-instances/effective")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Contains(t, list.Body.String(), `"waiting_for":["ship-key"]`)

	// What waits cannot be read: no route answers that nothing does.
	h.deps.Secrets = fakeSecretScopes{"down": {}}
	for _, path := range []string{"/api/v1/admin/connection-instances/api/shipping", "/api/v1/admin/connection-instances/effective"} {
		w := get(path)
		assert.Equal(t, http.StatusInternalServerError, w.Code, path)
		assert.Contains(t, w.Body.String(), "which stored secrets have no value yet")
	}
}

func TestAWaitingConnectionIsNotTested(t *testing.T) {
	inst := platform.ConnectionInstance{Kind: "api", Name: "shipping", Config: map[string]any{
		"auth_mode": "basic", "username": "{{secret:ship-user}}", "password": "{{secret:ship-key}}",
	}}
	store := &mockConnectionStore{getResult: &inst}
	h := secretsHandler(store, waitingSecrets)
	test := func() (int, testConnectionResponse, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/connection-instances/api/shipping/test", http.NoBody))
		var got testConnectionResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		return w.Code, got, w.Body.String()
	}
	code, got, _ := test()
	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.Equal(t, testConnectionResponse{Kind: "api", Name: "shipping", Detail: notTestedDetail, Error: "Not tested: ship-key and ship-user have no value yet"}, got)

	delete(inst.Config, "username")
	_, got, _ = test()
	assert.Equal(t, "Not tested: ship-key has no value yet", got.Error)

	// One the configuration file declares is judged on what the file says.
	h.deps.Config = &platform.Config{Toolkits: map[string]any{"api": map[string]any{"instances": map[string]any{
		"shipping": map[string]any{"credential": "{{secret:ship-user}}"},
	}}}}
	h.deps.Config.SnapshotDeclaredConnections()
	h.deps.ToolkitsConfig = h.deps.Config.Toolkits
	_, got, _ = test()
	assert.Equal(t, "Not tested: ship-user has no value yet", got.Error)

	h.deps.Secrets = fakeSecretScopes{"down": {}}
	code, _, body := test()
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Contains(t, body, connsave.ErrReadWaits.Error())

	// With no store there is no configuration to judge, and the test goes on.
	h.deps.Secrets, h.deps.Config, h.deps.ConnectionStore = waitingSecrets, nil, nil
	code, _, body = test()
	assert.Equal(t, http.StatusConflict, code, body)
}

// TestAWaitingGatewayConnectionIsNotTested: the mcp kind's own test and its
// tool refresh say what the connection waits for, and dial nothing (#3199).
func TestAWaitingGatewayConnectionIsNotTested(t *testing.T) {
	prev := secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		return "", &secretref.WaitingError{Secret: name, Connection: connection}
	})
	t.Cleanup(func() { secretref.SetConnectionSource(prev) })
	var dialed atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { dialed.Add(1) }))
	t.Cleanup(upstream.Close)
	cfg := map[string]any{"endpoint": upstream.URL, "auth_mode": "bearer", "credential": "{{secret:crm-key}}", "connect_timeout": "3s"}
	h, _ := gatewayHandlerDeps(t, &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "mcp", Name: "crm", Config: cfg}})
	h.deps.Secrets = fakeSecretScopes{"crm-key": {Name: "crm-key", AllowConnections: []string{"crm"}, Waiting: true}}

	body, err := json.Marshal(testGatewayConnectionRequest{Config: cfg})
	require.NoError(t, err)
	post := func(path string, body []byte) testGatewayConnectionResponse {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/gateway/connections/crm/"+path, bytes.NewReader(body)))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
		var got testGatewayConnectionResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		return got
	}
	assert.Equal(t, "Not tested: crm-key has no value yet", post("test", body).Error)
	assert.Contains(t, post("refresh", nil).Error, "crm was not called: its secret crm-key has no value yet.")
	assert.Zero(t, dialed.Load())
}
