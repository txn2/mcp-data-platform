//go:build integration

package httpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestEverySettingsSection_RealDB opens each section of Admin > Settings
// through the assembled listener (#3502): its own route answers, its figures
// are read, and what a save changes shows in where the values come from.
func TestEverySettingsSection_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server:   platform.ServerConfig{Name: "test"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn},
		Portal:   platform.PortalConfig{Enabled: ptr(true)},
		Admin:    platform.AdminConfig{Enabled: ptr(true)},
		Auth: platform.AuthConfig{APIKeys: platform.APIKeyAuthConfig{Enabled: true, Keys: []platform.APIKeyDef{
			{Key: "admin-key", Name: "admin", Email: "admin@example.com", Roles: []string{"admin"}},
			{Key: "member-key", Name: "member", Email: "member@example.com", Roles: []string{"analyst"}},
		}}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"admin":   {DisplayName: "Administrator", Roles: []string{"admin"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
			"analyst": {DisplayName: "Analyst", Roles: []string{"analyst"}, Tools: platform.ToolRulesDef{Allow: []string{"trino_*"}}},
		}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	addr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil), p, addr)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Error("Serve did not stop")
		}
	})
	awaitListener(t, "http://"+addr+"/healthz")
	ask := func(key, method, path, body, version string) (int, map[string]any) {
		req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+"/api/v1/admin/"+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("X-API-Key", key)
		if version != "" {
			req.Header.Set("If-Match", version)
		}
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out
	}

	code, list := ask("admin-key", http.MethodGet, "settings/sections", "", "")
	require.Equal(t, http.StatusOK, code, "%v", list)
	sections := list["sections"].([]any)
	assert.Len(t, sections, 25)
	for _, s := range sections {
		id := s.(map[string]any)["id"].(string)
		code, view := ask("admin-key", http.MethodGet, "settings/sections/"+id, "", "")
		require.Equal(t, http.StatusOK, code, "%s: %v", id, view)
		assert.Nil(t, view["facts_failed"], id)
		assert.NotEmpty(t, view["name"], id)
		if view["can_save"] == false {
			assert.NotEmpty(t, view["why_not"], id)
		}
	}

	// A save names who made it, and one based on what was there before it is
	// refused.
	_, before := ask("admin-key", http.MethodGet, "settings/sections/embed-hosts", "", "")
	code, _ = ask("admin-key", http.MethodPut, "settings/embed-hosts", `{"hosts":["https://player.example.com"]}`, before["version"].(string))
	require.Equal(t, http.StatusOK, code)
	_, after := ask("admin-key", http.MethodGet, "settings/sections/embed-hosts", "", "")
	assert.Equal(t, "settings", after["sources"].(map[string]any)["hosts"])
	assert.NotEqual(t, before["version"], after["version"])
	assert.NotEmpty(t, after["changed_by"])
	assert.NotEmpty(t, after["changed_at"])
	code, refused := ask("admin-key", http.MethodPut, "settings/embed-hosts", `{"hosts":[]}`, before["version"].(string))
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, "urn:mcp-data-platform:problem:changed-since", refused["type"])

	code, _ = ask("member-key", http.MethodGet, "settings/sections", "", "")
	assert.Equal(t, http.StatusForbidden, code)
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM config_changelog WHERE key = 'portal_embeds'`).Scan(&n))
	assert.Equal(t, 1, n)
}
