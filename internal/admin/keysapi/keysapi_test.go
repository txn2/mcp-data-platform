package keysapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/keysapi"
	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Without a database there are the keys of the configuration file, to look at.
func TestOnlyTheKeysOfTheFile(t *testing.T) {
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", DisplayName: "Analysts", Roles: []string{"dp_analyst"}}))
	manager := auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{Keys: []auth.APIKey{
		{Key: "file-secret", Name: "shop-sync", Roles: []string{"dp_analyst"}},
		{Key: "her-secret", Name: "hers", UserEmail: "dana@example.com", Roles: []string{"dp_analyst"}},
	}})
	mux := http.NewServeMux()
	keysapi.Register(mux, func(h http.Handler) http.Handler { return h }, keysapi.Config{
		Held: manager.ListKeys, Personas: reg, AdminPersona: "admin",
		Inventory: func(context.Context) personaaccess.Inventory { return personaaccess.Inventory{} },
	})
	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/api-keys"+path, strings.NewReader("{}")))
		return w
	}

	w := call("GET", "/list")
	require.Equal(t, 200, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
	var got keysapi.List
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.False(t, got.CanMake)
	require.Len(t, got.Keys, 2)
	assert.Equal(t, "dana@example.com", got.Keys[0].Owner.Email)
	for _, k := range got.Keys {
		assert.Equal(t, "file", k.SetIn)
		assert.Equal(t, []keysapi.PersonaRef{{Name: "analyst", DisplayName: "Analysts"}}, k.Access.Personas)
	}
	for _, c := range [][2]string{{"POST", ""}, {"DELETE", "/shop-sync"}, {"PATCH", "/shop-sync"}, {"POST", "/shop-sync/replace"}} {
		assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, call(c[0], c[1]).Code, c)
	}
}
