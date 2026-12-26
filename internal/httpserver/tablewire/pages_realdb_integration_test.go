//go:build integration

package tablewire

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinotoolkit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// The table pages as the server puts them together: the tables on the
// connections a person reaches, and why one of these cannot hold any.
func TestTablePagesAsTheServerMountsThem_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, size_bytes)
		VALUES ('a1', 'dana', 'dana@example.com', 'Targets', 'text/csv', 'b', 'artifacts/dana/a1/content.csv', 10)`)
	require.NoError(t, err)
	kit, err := trinotoolkit.NewMulti(trinotoolkit.MultiConfig{DefaultConnection: "warehouse", Instances: map[string]trinotoolkit.Config{
		"warehouse": {Host: "trino.example.com", User: "u"},
		"scratch":   {Host: "trino.example.com", User: "u", Scratch: trinotoolkit.ScratchConfig{Catalog: "scratch", Schema: "uploads"}},
	}})
	require.NoError(t, err)
	toolkits, personas := registry.NewRegistry(), persona.NewRegistry()
	require.NoError(t, toolkits.Register(kit))
	require.NoError(t, personas.Register(&persona.Persona{Name: "analyst", Roles: []string{"dp_analyst"}, Connections: persona.ConnectionRules{Allow: []string{"warehouse"}}}))
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"},
		Portal: platform.PortalConfig{Enabled: new(true), S3Connection: "files", S3Bucket: "b"},
		Toolkits: map[string]any{"s3": map[string]any{"enabled": true, "instances": map[string]any{"files": map[string]any{
			"endpoint": "http://127.0.0.1:1", "region": "us-east-1", "access_key_id": "k", "secret_access_key": "s", "use_path_style": true,
		}}}},
	}), platform.WithToolkitRegistry(toolkits), platform.WithPersonaRegistry(personas))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	require.True(t, tableRegistrar(p).Available())

	mux := http.NewServeMux()
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role := r.Header.Get("X-Role")
			h.ServeHTTP(w, r.WithContext(portal.ContextWithUser(r.Context(), &portal.User{UserID: "dana", Email: "dana@example.com", Roles: []string{role}})))
		})
	}
	Mount(mux, p, wrap, func(roles []string) bool { return roles[0] == "admin" }, func(roles []string) *portal.PersonaInfo {
		if roles[0] == "dp_analyst" {
			return &portal.PersonaInfo{Name: "analyst"}
		}
		return nil
	})
	MountAdmin(mux, p, func(*platform.Platform) func(http.Handler) http.Handler { return wrap })
	assert.NotNil(t, HooksOf(p).AssetDeleted, "a file that is deleted leaves no table behind")

	get := func(role, path string) map[string]any {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/"+path, http.NoBody)
		r.Header.Set("X-Role", role)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code, "%s: %s", path, w.Body.String())
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
		return out
	}
	assert.Equal(t, 0.0, get("dp_analyst", "tables/list")["all"])
	mine, err := json.Marshal(get("dp_analyst", "tables/connections"))
	require.NoError(t, err)
	assert.Contains(t, string(mine), "Scratch tables are not supported")
	assert.NotContains(t, string(mine), `"scratch"`)
	every, err := json.Marshal(get("admin", "tables/connections"))
	require.NoError(t, err)
	assert.Contains(t, string(every), `"scratch"`)
	files, err := json.Marshal(get("dp_analyst", "tables/files"))
	require.NoError(t, err)
	assert.Contains(t, string(files), "Targets")
	get("admin", "admin/tables/registrations")
}
