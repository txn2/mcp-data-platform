//go:build integration

package connectionwire

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

// The pages of connections as the server puts them together: the stored
// connections, what was called on them, and the sign-in that ends in two days,
// told once (#3461, #3462).
func TestConnectionPagesAsTheServerMountsThem_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	for _, stmt := range []string{
		`INSERT INTO connection_instances (kind, name, config, description) VALUES
			('api', 'crm', '{"base_url":"https://crm.example.com","auth_mode":"oauth2_authorization_code","oauth2_authorization_url":"https://idp.example.com/auth","oauth2_token_url":"https://idp.example.com/token","oauth2_client_id":"c"}', 'Customers')`,
		`INSERT INTO connection_oauth_tokens (connection_kind, connection_name, access_token, refresh_token, authenticated_by, authenticated_at, updated_at, refresh_expires_at)
			VALUES ('api', 'crm', 'sealed-a', 'sealed-r', 'dana@example.com', NOW() - INTERVAL '30 days', NOW(), NOW() + INTERVAL '2 days')`,
		`INSERT INTO audit_logs (id, timestamp, created_date, user_email, persona, tool_name, toolkit_kind, connection, parameters, success, event_kind)
			VALUES ('c1', NOW(), CURRENT_DATE, 'lee@example.com', 'store', 'api_invoke_endpoint', 'api', 'shop', '{"method":"GET","path":"/orders/7"}', true, 'mcp_tool_call')`,
	} {
		_, err := db.ExecContext(t.Context(), stmt)
		require.NoError(t, err)
	}
	reg := registry.NewRegistry()
	api := apigatewaykit.New("api")
	require.NoError(t, api.AddConnection("shop", map[string]any{"base_url": "https://shop.example.com", "auth_mode": "none"}))
	require.NoError(t, reg.Register(api))
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"},
	}), platform.WithToolkitRegistry(reg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })

	mux := http.NewServeMux()
	open := func(*platform.Platform) func(http.Handler) http.Handler {
		return func(h http.Handler) http.Handler { return h }
	}
	stop := Mount(t.Context(), mux, p, open, func(*http.Request) string { return "sam@example.com" })
	t.Cleanup(stop)
	get := func(path string) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		require.Equal(t, http.StatusOK, w.Code, path+": "+w.Body.String())
		return w.Body.String()
	}
	list := get("/api/v1/admin/connection-instances/list")
	assert.Contains(t, list, `"crm"`)
	assert.Contains(t, list, `"shop"`)
	assert.False(t, strings.Contains(list, "sealed-"), "no token is in the list")
	assert.Contains(t, get("/api/v1/admin/connections/api/shop/calls/recent"), "lee@example.com")

	ending, err := EndingSignIns(t.Context(), p)
	require.NoError(t, err)
	assert.Empty(t, ending, "an end that may move with the next renewal")
	_, err = db.ExecContext(t.Context(), `UPDATE connection_states SET sign_in_ends_since = NOW() - INTERVAL '2 days' WHERE name = 'crm'`)
	require.NoError(t, err)
	ending, err = EndingSignIns(t.Context(), p)
	require.NoError(t, err)
	require.Len(t, ending, 1)
	assert.Equal(t, []string{"api", "crm", "dana@example.com"}, []string{ending[0].Kind, ending[0].Name, ending[0].AuthorizedBy})
	ending, err = EndingSignIns(t.Context(), p)
	require.NoError(t, err)
	assert.Empty(t, ending, "somebody was told already")
}
