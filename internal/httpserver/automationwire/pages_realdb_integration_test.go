//go:build integration

package automationwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// The pages of Automations as the server puts them together: a person sees and
// changes their own, an administrator every one, and nobody else anything.
func TestAutomationPagesAsTheServerMountsThem_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	store := scriptstore.New(db)
	mux := http.NewServeMux()
	open := func(h http.Handler) http.Handler { return h }
	Portal(mux, open, p, scripthttp.Deps{
		Scripts: store, Versions: store, Runs: store, Schedules: store,
		PortalUser: func(r *http.Request) *scripthttp.PortalIdentity {
			who := r.Header.Get("X-Who")
			if who == "" {
				return nil
			}
			return &scripthttp.PortalIdentity{UserID: who, Email: who + "@example.com", IsAdmin: who == "sam", Persona: "analyst"}
		},
	})
	Admin(mux, "/api/v1/admin", open, p)
	ask := func(who, method, path, body string) (int, map[string]any) {
		r := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, strings.NewReader(body))
		r.Header.Set("X-Who", who)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, made := ask("jane", http.MethodPost, "/portal/scripts", `{"display_name":"Daily sales","description":"Adds up the day.","start_with":"empty"}`)
	require.Equal(t, http.StatusCreated, code, made)
	id, _ := made["id"].(string)
	require.NotEmpty(t, id, made)

	for who, want := range map[string]float64{"jane": 1, "lee": 0} {
		code, list := ask(who, http.MethodGet, "/portal/scripts/list", "")
		require.Equal(t, http.StatusOK, code, list)
		assert.Equal(t, 1.0, list["all"], "everyone signed in sees every automation")
		code, list = ask(who, http.MethodGet, "/portal/scripts/list?f.show=yours", "")
		require.Equal(t, http.StatusOK, code, list)
		assert.Equal(t, want, list["total"], who)
	}
	code, free := ask("lee", http.MethodGet, "/portal/scripts/name-available?name=Daily%20sales", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, false, free["available"], free)
	for _, page := range []string{"/overview", "/versions/list", "/runs/list", "/files/list", "/tests", "/event-sources/list", "/used-values"} {
		code, got := ask("jane", http.MethodGet, "/portal/scripts/"+id+page, "")
		assert.Equal(t, http.StatusOK, code, "%s: %v", page, got)
	}
	for _, route := range []string{"GET /files/list", "GET /event-sources/list", "POST /disable"} {
		method, page, _ := strings.Cut(route, " ")
		code, got := ask("lee", method, "/portal/scripts/"+id+page, "{}")
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, code, "somebody else's %s: %v", route, got)
	}
	code, _ = ask("jane", http.MethodGet, "/portal/scripts/"+id+"/runs/dpx_gone/again", "")
	assert.Equal(t, http.StatusNotFound, code)
	code, runs := ask("jane", http.MethodGet, "/portal/scripts/runs/list", "")
	require.Equal(t, http.StatusOK, code, runs)
	assert.Equal(t, 0.0, runs["total"])
	for _, page := range []string{"/admin/scripts/runs/numbers", "/admin/handlers/list", "/admin/script-endpoints/list"} {
		code, got := ask("sam", http.MethodGet, page, "")
		assert.Equal(t, http.StatusOK, code, "%s: %v", page, got)
	}
}

// The access given to a key of the configuration file ends some time after the
// key left the file, and not that of a key that is still there (#3421).
func TestEndGoneKeys_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	cfg := &platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn},
	}
	cfg.Auth.APIKeys.Keys = []platform.APIKeyDef{{Name: "etl", Key: "k"}}
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	for _, stmt := range []string{
		`INSERT INTO scripts (name, owner_email) VALUES ('daily', 'jane@example.com')`,
		`INSERT INTO script_grants (script_id, principal_kind, principal, granted_by) SELECT id, 'api_key', k, '' FROM scripts, unnest('{etl,left}'::text[]) k`,
		`INSERT INTO file_api_keys (name, seen_at) VALUES ('etl', NOW() - INTERVAL '3 hours'), ('left', NOW() - INTERVAL '3 hours')`,
	} {
		_, err := db.ExecContext(t.Context(), stmt)
		require.NoError(t, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); EndGoneKeys(ctx, p) }()
	assert.Eventually(t, func() bool {
		var names string
		return db.QueryRowContext(t.Context(), `SELECT COALESCE(string_agg(principal, ',' ORDER BY principal), '') FROM script_grants WHERE principal_kind = 'api_key'`).Scan(&names) == nil && names == "etl"
	}, 10*time.Second, 20*time.Millisecond)
	cancel()
	<-done
}
