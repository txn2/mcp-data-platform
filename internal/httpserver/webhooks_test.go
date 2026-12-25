package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/httpserver/accesswire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/adminwire"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/httpserver/corshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/webhookwire"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestWithoutCORS_HooksAnswerTheirOwnOptions proves an OPTIONS to /hooks/
// reaches the receiver, which answers the CloudEvents handshake or refuses it,
// while every other path keeps the CORS preflight answer (#1870).
func TestWithoutCORS_HooksAnswerTheirOwnOptions(t *testing.T) {
	receiver := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	h := corshttp.WithoutHooks(receiver, corshttp.Middleware(http.NotFoundHandler()))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/hooks/esp", http.NoBody))
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), "a webhook is never a browser request")

	// Endpoints and their bot check answer their own preflights from each
	// binding's origins (#2174).
	for _, path := range []string{"/endpoints/orders", "/botcheck/challenge"} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, path, http.NoBody)
		req.Header.Set("Origin", "https://elsewhere.example.com")
		h.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusMethodNotAllowed, rec.Code, path)
		assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), path)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/api/v1/portal/assets", http.NoBody))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestWebhookMountsWithoutPlatform(t *testing.T) {
	hooks, err := buildWebhooks(nil, ":8080")
	assert.Nil(t, hooks)
	assert.NoError(t, err)
	(*webhookwire.Webhooks)(nil).MountAdmin(http.NewServeMux(), nil, buildAdminAuth, adminEmail)
}

// TestSecretAdminAPIMountsOnlyWithADatabase: a secret is a database row, so
// with no platform or no database the routes are not mounted.
func TestSecretAdminAPIMountsOnlyWithADatabase(t *testing.T) {
	mux := http.NewServeMux()
	accesswire.Mount(mux, nil, buildAdminAuth, adminEmail, nil)
	p := newTestPlatform(t, &platform.Config{Server: platform.ServerConfig{Name: "test"}, Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"}})
	defer func() { _ = p.Close() }()
	accesswire.Mount(mux, p, buildAdminAuth, adminEmail, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/secrets", http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestResourceIndexAdminAPIMountsOnlyWithADatabase: the counts and the
// reclassification read and write resources rows (#2111), so with no
// platform or no database the routes are not mounted.
func TestResourceIndexAdminAPIMountsOnlyWithADatabase(t *testing.T) {
	mux := http.NewServeMux()
	adminwire.MountDatabaseAPIs(mux, nil, buildAdminAuth)
	p := newTestPlatform(t, &platform.Config{Server: platform.ServerConfig{Name: "test"}, Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"}})
	defer func() { _ = p.Close() }()
	adminwire.MountDatabaseAPIs(mux, p, buildAdminAuth)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/resources/index", http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestWebhooksMountAdmin(t *testing.T) {
	sources := func(mux *http.ServeMux) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet,
			"/api/v1/admin/webhooks/sources", http.NoBody))
		return w.Code
	}
	on := newTestPlatform(t, &platform.Config{
		Server:   platform.ServerConfig{Name: "test", Transport: "http"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
		Admin:    platform.AdminConfig{Enabled: new(true), Persona: "admin"},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"admin": {Roles: []string{"admin"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
		}},
	})
	t.Cleanup(func() { _ = on.Close() })
	off := newTestPlatform(t, &platform.Config{
		Server: platform.ServerConfig{Name: "test"},
		Admin:  platform.AdminConfig{Enabled: new(false)},
	})
	t.Cleanup(func() { _ = off.Close() })

	mux := http.NewServeMux()
	(*webhookwire.Webhooks)(nil).MountAdmin(mux, on, buildAdminAuth, adminEmail)
	assert.Equal(t, http.StatusNotFound, sources(mux), "no webhooks, no routes")

	mux = http.NewServeMux()
	(&webhookwire.Webhooks{}).MountAdmin(mux, nil, buildAdminAuth, adminEmail)
	assert.Equal(t, http.StatusNotFound, sources(mux), "no platform, no routes")

	mux = http.NewServeMux()
	(&webhookwire.Webhooks{}).MountAdmin(mux, off, buildAdminAuth, adminEmail)
	assert.Equal(t, http.StatusNotFound, sources(mux), "the admin API off, no routes")

	mux = http.NewServeMux()
	(&webhookwire.Webhooks{}).MountAdmin(mux, on, buildAdminAuth, adminEmail)
	assert.Equal(t, http.StatusUnauthorized, sources(mux), "mounted behind the admin API's authentication")
}
