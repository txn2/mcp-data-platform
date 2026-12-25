//go:build integration

package assetwire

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
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestRealDB_AdminChangesAreTakenBackByAdministrators: a change of tags or of
// owners is taken back through the server's own wiring only by who is an
// administrator then, and stays possible to take back for them.
func TestRealDB_AdminChangesAreTakenBackByAdministrators(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	on := true
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Admin: platform.AdminConfig{Enabled: &on},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	s := &site{db: db, mux: http.NewServeMux()}
	s.asset(t, "a", "ann", `["fin"]`)
	s.run(t, `INSERT INTO users (email, confirmed) VALUES ('kim@example.com', TRUE)`)
	s.run(t, `INSERT INTO identity_subjects (address, subject, from_person) VALUES ('kim@example.com', 'sub-kim', TRUE)`)

	admin, who := true, func(*http.Request) string { return "boss@example.com" }
	steps := undo.New(db)
	MountAdmin(s.mux, p, func(*platform.Platform) func(http.Handler) http.Handler {
		return func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !admin {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				h.ServeHTTP(w, r)
			})
		}
	}, who, steps)
	steps.Mount(s.mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: who})
	post := func(path, body string) (code int, step string) {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body)))
		var out struct{ Undo struct{ ID string } }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, "/api/v1/portal/undo/" + out.Undo.ID
	}
	for _, tc := range []struct{ path, body, state, after, before string }{
		{"/api/v1/admin/tags/rename", `{"from":"fin","to":"finance"}`, `SELECT tags::text FROM portal_assets WHERE id = $1`, `["finance"]`, `["fin"]`},
		{"/api/v1/admin/assets/owner", `{"ids":["a"],"email":"kim@example.com"}`, `SELECT owner_id FROM portal_assets WHERE id = $1`, "sub-kim", "sub-ann"},
	} {
		admin = true
		code, step := post(tc.path, tc.body)
		require.Equal(t, http.StatusOK, code, tc.path)
		admin = false
		code, _ = post(step, "")
		assert.Equal(t, http.StatusForbidden, code, tc.path)
		assert.Equal(t, tc.after, s.one(t, tc.state, "a"))
		admin = true
		code, _ = post(step, "")
		assert.Equal(t, http.StatusOK, code, tc.path)
		assert.Equal(t, tc.before, s.one(t, tc.state, "a"))
	}
}
