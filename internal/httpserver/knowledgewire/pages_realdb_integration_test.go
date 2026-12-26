//go:build integration

package knowledgewire

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// The Knowledge pages as the server puts them together: a memory is its
// author's, and what is wired reads the stores the platform has.
func TestKnowledgePagesAsTheServerMountsThem_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	for _, stmt := range []string{
		`INSERT INTO memory_records (id, content, created_by, sink_class) VALUES ('m1', 'Prefers charts with numbers.', 'ann@example.com', 'personal')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_by, created_email) VALUES ('kp1', 'returns', 'Returns', 'Returns count twice on Monday.', 'ann', 'ann@example.com')`,
	} {
		_, err := db.ExecContext(t.Context(), stmt)
		require.NoError(t, err)
	}
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: new(true)},
		Knowledge: platform.KnowledgeConfig{Enabled: new(true)},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	require.NotNil(t, p.KnowledgeInsightStore())
	require.NotNil(t, p.PortalKnowledgePageStore())

	mux := http.NewServeMux()
	deps := portal.Deps{KnowledgePageStore: p.PortalKnowledgePageStore(), AdminRule: func(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" }}
	Wire(&deps, p, Shared{Undo: undo.New(p.DB()), Lists: mux, Claims: func(r *http.Request) (*resource.Claims, error) {
		c := resource.BuildClaims(portal.GetUser(r.Context()).UserID, portal.GetUser(r.Context()).Email, "", nil, false)
		return &c, nil
	}}, nil)
	mux.Handle("/", portal.NewHandler(deps, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := r.Header.Get("X-Who")
			h.ServeHTTP(w, r.WithContext(portal.ContextWithUser(r.Context(), &portal.User{UserID: who, Email: who + "@example.com", Roles: []string{who}})))
		})
	}))
	ask := func(who, method, path string) (int, map[string]any) {
		r := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/portal"+path, strings.NewReader("{}"))
		r.Header.Set("X-Who", who)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	for who, want := range map[string]float64{"ann": 1, "bob": 0} {
		code, list := ask(who, http.MethodGet, "/memory/records/list")
		require.Equal(t, http.StatusOK, code, list)
		assert.Equal(t, want, list["all"], who)
	}
	code, _ := ask("bob", http.MethodGet, "/memory/records/m1")
	assert.Equal(t, http.StatusNotFound, code, "somebody else's memory")
	code, _ = ask("ann", http.MethodPost, "/memory/records/m1/forget")
	assert.Equal(t, http.StatusOK, code)
	for _, path := range []string{"/knowledge/insights/list", "/knowledge/changes/list", "/knowledge-pages/list", "/knowledge-pages/graph/everything"} {
		code, got := ask("admin", http.MethodGet, path)
		assert.Equal(t, http.StatusOK, code, "%s: %v", path, got)
	}
	shown, err := ShownChanges(&deps, p)(t.Context(), &portal.User{Email: "ann@example.com"}, "gone")
	require.NoError(t, err)
	assert.Empty(t, shown, "a change that is not there shows nothing")
}
