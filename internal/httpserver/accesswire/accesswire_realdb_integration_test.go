//go:build integration

package accesswire_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accesswire"
	"github.com/txn2/mcp-data-platform/internal/routescan"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// The keys of the test's callers.
const (
	administrator = "administrator-key"
	member        = "member-key"
	outsider      = "outsider-key"
)

// mounted is the pages as a platform serves them, behind the administrators'
// authentication and the version check.
func mounted(t *testing.T, dsn string) http.Handler {
	t.Helper()
	cfg := &platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"},
		Auth: platform.AuthConfig{APIKeys: platform.APIKeyAuthConfig{Enabled: true, Keys: []platform.APIKeyDef{
			{Key: administrator, Name: "administrator", Email: "ada@example.com", Roles: []string{"admins"}},
			{Key: member, Name: "member", Email: "cy@example.com", Roles: []string{"analysts"}},
			{Key: outsider, Name: "outsider", Email: "eve@example.com", Roles: []string{"nobody-has-it"}},
		}}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"admin":   {DisplayName: "Administrators", Roles: []string{"admins"}},
			"analyst": {DisplayName: "Analysts", Roles: []string{"analysts"}},
		}},
	}
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	if dsn != "" {
		require.NoError(t, p.Start(context.Background()))
	}
	mux := http.NewServeMux()
	accesswire.Mount(mux, p, func(p *platform.Platform) func(http.Handler) http.Handler {
		return admin.RequirePersona(admin.NewPlatformAuthenticator(p.Authenticator(), "admin", p.PersonaRegistry()))
	}, func(*http.Request) string { return "ada@example.com" }, undo.New(p.DB()))
	return basedon.Guard("/api/v1/", mux)
}

func newPeople(t *testing.T) (*sql.DB, string) {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	_, err := db.ExecContext(context.Background(), `INSERT INTO users (email, roles, confirmed, email_verified) VALUES
		('ada@example.com', '["admins"]', true, true), ('cy@example.com', '["analysts"]', true, true)`)
	require.NoError(t, err)
	return db, dsn
}

type answer struct {
	*httptest.ResponseRecorder
}

func (a answer) into(t *testing.T, out any) {
	t.Helper()
	require.NoError(t, json.Unmarshal(a.Body.Bytes(), out), a.Body.String())
}

func call(h http.Handler, key, method, path, body, version string) answer {
	r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if key != "" {
		r.Header.Set("X-API-Key", key)
	}
	if version != "" {
		r.Header.Set(basedon.Header, version)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return answer{w}
}

// routes are the patterns the packages behind Mount register.
func routes(t *testing.T) []string {
	t.Helper()
	res, err := routescan.Scan(filepath.Join("..", "..", "admin"))
	require.NoError(t, err)
	out := []string{}
	for _, rt := range res.Routes {
		for _, pkg := range []string{"personaapi", "usersapi", "keysapi", "oauthclientapi", "secretapi"} {
			if strings.Contains(filepath.ToSlash(rt.Pos), "admin/"+pkg+"/") {
				out = append(out, rt.Pattern)
			}
		}
	}
	require.Greater(t, len(out), 40, "the scan found too few routes")
	return out
}

var wildcard = regexp.MustCompile(`\{[^}]*\}`)

func TestOnlyAnAdministratorReachesThePages_RealDB(t *testing.T) {
	db, dsn := newPeople(t)
	h := mounted(t, dsn)
	for _, route := range routes(t) {
		method, path, _ := strings.Cut(route, " ")
		path = wildcard.ReplaceAllString(path, "x1")
		for key, want := range map[string]int{
			member: http.StatusForbidden, outsider: http.StatusForbidden, "": http.StatusUnauthorized, "not-a-key": http.StatusUnauthorized,
		} {
			got := call(h, key, method, path, `{}`, "")
			assert.Equal(t, want, got.Code, "%s as %q: %s", route, key, got.Body)
		}
		// The route is there: an administrator is answered by its handler.
		got := call(h, administrator, method, path, `{}`, "")
		assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed}, got.Code, route)
		assert.NotContains(t, got.Body.String(), "404 page not found", route)
	}
	var people int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT count(*) FROM users WHERE NOT no_access`).Scan(&people))
	assert.Equal(t, 2, people)
}

func TestTheMountedPagesKeepAnAdministrator_RealDB(t *testing.T) {
	db, dsn := newPeople(t)
	h := mounted(t, dsn)
	stored := func() (n int) {
		require.NoError(t, db.QueryRowContext(context.Background(), `SELECT (SELECT count(*) FROM persona_definitions) + (SELECT count(*) FROM users WHERE no_access)`).Scan(&n))
		return n
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPatch, "/api/v1/admin/personas/admin", `{"roles":["nobody-has-it"]}`},
		{http.MethodPatch, "/api/v1/admin/personas/admin", `{"roles":[]}`},
		{http.MethodPost, "/api/v1/admin/people/access", `{"people":["ada@example.com"],"no_access":true}`},
	} {
		got := call(h, administrator, c.method, c.path, c.body, "")
		assert.Equal(t, http.StatusConflict, got.Code, "%s: %s", c.path, got.Body)
		assert.Contains(t, got.Body.String(), "At least one administrator is required", c.path)
	}
	assert.Zero(t, stored(), "nothing was stored")
}

func TestTheMountedPagesRefuseAStaleSave_RealDB(t *testing.T) {
	_, dsn := newPeople(t)
	h := mounted(t, dsn)
	const analyst = "/api/v1/admin/personas/analyst"
	var opened struct {
		Version string `json:"version"`
		SetIn   string `json:"set_in"`
		Deny    string `json:"not_deletable"`
	}
	call(h, administrator, http.MethodGet, analyst+"/page", "", "").into(t, &opened)
	assert.Equal(t, "file", opened.SetIn)
	assert.NotEmpty(t, opened.Deny, "a persona of the configuration file cannot be deleted")

	about := func(name string) string {
		return `{"about":{"display_name":"` + name + `","description":"","for":"internal"}}`
	}
	first := call(h, administrator, http.MethodPatch, analyst, about("First"), opened.Version)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	second := call(h, administrator, http.MethodPatch, analyst, about("Second"), opened.Version)
	require.Equal(t, http.StatusConflict, second.Code, second.Body.String())
	assert.Contains(t, second.Body.String(), "since you opened it")
	assert.Contains(t, call(h, administrator, http.MethodGet, analyst+"/page", "", "").Body.String(), `"First"`)
}

// Without a database the personas are those of the configuration file, and no
// route changes them.
func TestWithoutADatabaseNobodyChangesAPersona_RealDB(t *testing.T) {
	h := mounted(t, "")
	require.Equal(t, http.StatusOK, call(h, administrator, http.MethodGet, "/api/v1/admin/personas/analyst/page", "", "").Code)
	require.Equal(t, http.StatusForbidden, call(h, member, http.MethodGet, "/api/v1/admin/personas/analyst/page", "", "").Code)
	for _, c := range [][2]string{
		{http.MethodPatch, "/personas/analyst"},
		{http.MethodPost, "/personas/new"},
		{http.MethodPost, "/personas/analyst/members"},
		{http.MethodDelete, "/personas/analyst/members/cy@example.com"},
		{http.MethodPost, "/people/access"},
		{http.MethodPost, "/api-keys"},
	} {
		got := call(h, administrator, c[0], "/api/v1/admin"+c[1], `{}`, "")
		assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, got.Code, c[1])
	}
}
