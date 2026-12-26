package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

func add(t *testing.T, h *Handler, name, body string, only bool) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/api/"+name, strings.NewReader(body))
	if only {
		r.Header.Set("If-None-Match", "*")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Adding a connection never replaces another's (#3470).
func TestAddingAConnectionRefusesATakenName(t *testing.T) {
	store := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "maps", Config: map[string]any{"base_url": "https://maps.example.com"}}}
	h := NewHandler(Deps{Config: testConfig(), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"}}, nil)
	const body = `{"config":{"base_url":"https://other.example.com"}}`
	w := add(t, h, "maps", body, true)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "already a connection")
	assert.Empty(t, store.setCalls)
	assert.Equal(t, http.StatusOK, add(t, h, "maps", body, false).Code, "a change of the one that is there")

	store.getResult, store.getErr = nil, platform.ErrConnectionNotFound
	w = add(t, h, "maps", `{"config":{"base_url":"https://x.example.com","auth_mode":"bearer","credential":"[REDACTED]"}}`, true)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "Enter it", "the placeholder is never stored as the secret")
	for _, name := range []string{"Maps", "9maps", "a.b", strings.Repeat("a", 65), "~trying:maps"} {
		assert.Equal(t, http.StatusBadRequest, add(t, h, name, body, false).Code, name)
	}
	long, err := json.Marshal(map[string]any{"config": map[string]any{"base_url": "https://x.example.com"}, "description": strings.Repeat("ü", 4001)})
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, add(t, h, "maps", string(long), false).Code)
	store.getResult, store.getErr = &platform.ConnectionInstance{Kind: "api", Name: "maps", Description: strings.Repeat("ü", 4001)}, nil
	assert.Equal(t, http.StatusOK, add(t, h, "maps", string(long), false).Code, "a longer one that is stored is saved again as it is")
}

// changingSecrets also changes which connections a secret may be sent by.
type changingSecrets struct{ fakeSecretScopes }

func (s changingSecrets) Change(_ context.Context, name string, c secretstore.Change) (before, after secretstore.Secret, err error) {
	before = s.fakeSecretScopes[name]
	after = before
	after.AllowConnections = *c.AllowConnections
	s.fakeSecretScopes[name] = after
	return before, after, nil
}

func TestSavingAllowsAStoredSecretForTheConnection(t *testing.T) {
	secrets := changingSecrets{fakeSecretScopes{"maps-key": {Name: "maps-key", AllowConnections: []string{"other"}}}}
	store := &mockConnectionStore{getErr: platform.ErrConnectionNotFound}
	h := NewHandler(Deps{Config: testConfig(), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"}, Secrets: secrets}, nil)
	const config = `"config":{"base_url":"https://maps.example.com","auth_mode":"bearer","credential":"{{secret:maps-key}}"}`
	assert.Equal(t, http.StatusBadRequest, add(t, h, "maps", `{`+config+`}`, true).Code, "it is not allowed without saying so")

	store.setErr = assert.AnError
	assert.Equal(t, http.StatusInternalServerError, add(t, h, "maps", `{`+config+`,"allow_secrets":["maps-key"]}`, true).Code)
	assert.Equal(t, []string{"other"}, secrets.fakeSecretScopes["maps-key"].AllowConnections, "a save that failed allows nothing")

	store.setErr = nil
	w := add(t, h, "maps", `{`+config+`,"allow_secrets":["maps-key"]}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"other", "maps"}, secrets.fakeSecretScopes["maps-key"].AllowConnections)
}

func TestTheEditorsRoutesAreThere(t *testing.T) {
	h := NewHandler(Deps{
		Config: testConfig(), ConnectionStore: &mockConnectionStore{getErr: platform.ErrConnectionNotFound}, ConfigStore: &mockConfigStore{mode: "database"},
		PublicBaseURL: "https://portal.example.com",
	}, nil)
	ask := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, "/api/v1/admin/connection-instances/"+path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	code, body := ask(http.MethodGet, "name-available?kind=api&name=maps", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"available":true}`, body)
	_, body = ask(http.MethodGet, "name-available?kind=api&name=Maps", "")
	assert.Contains(t, body, `"available":false`)
	_, body = ask(http.MethodGet, "editor", "")
	assert.JSONEq(t, `{"servers":0,"redirect_url":"https://portal.example.com/api/v1/admin/oauth/callback"}`, body)
	code, body = ask(http.MethodPost, "check", `{"kind":"api","name":"maps","config":{"base_url":"https://maps.example.com","auth_mode":"bearer","credential":"[REDACTED]"}}`)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"state":"enter_again"`)
	_, body = ask(http.MethodPost, "read-file", `{"kind":"certificate","text":"hello"}`)
	assert.Contains(t, body, `"ok":false`)
	_, body = ask(http.MethodPost, "read-file", `{"kind":"google_key","text":"{\"type\":\"authorized_user\"}"}`)
	assert.Contains(t, body, "not an OAuth client")
	code, _ = ask(http.MethodPost, "bulk", `{"action":"test","ids":["api/../x"]}`)
	assert.NotEqual(t, http.StatusNotFound, code)
}

// The settings nothing reads are removed without the form, and no other one is
// touched (#3462).
func TestRemovingUnusedSettings(t *testing.T) {
	store := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "maps", Description: "Maps.", Config: map[string]any{
		"base_url": "https://maps.example.com", "auth_mode": "bearer", "credential": "kept-value", "old_timeout": "5",
	}}}
	h := NewHandler(Deps{Config: testConfig(), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"}}, nil)
	remove := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/connection-instances/api/maps/remove-unused", http.NoBody))
		return w
	}
	w := remove()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, store.setCalls, 1)
	saved := store.setCalls[0]
	assert.NotContains(t, saved.Config, "old_timeout")
	assert.Equal(t, "kept-value", saved.Config["credential"])
	assert.Equal(t, "Maps.", saved.Description)
	assert.NotContains(t, w.Body.String(), "kept-value")

	delete(store.getResult.Config, "old_timeout")
	assert.Equal(t, http.StatusConflict, remove().Code)
	store.getResult, store.getErr = nil, platform.ErrConnectionNotFound
	assert.Equal(t, http.StatusNotFound, remove().Code)
}
