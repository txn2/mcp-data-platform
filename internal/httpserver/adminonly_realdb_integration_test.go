//go:build integration

package httpserver

import (
	"context"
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

// openAdminRoutes are the routes under /api/v1/admin that answer everyone, with
// the reason. Every other one refuses who is not an administrator.
var openAdminRoutes = map[string]string{
	"GET /api/v1/admin/public/branding":            "the sign-in page draws it",
	"/api/v1/admin/docs/":                          "the reference of the API",
	"/api/v1/admin/docs/doc.json":                  "the reference of the API",
	"GET /api/v1/admin/oauth/callback":             "a service sends the browser back to it; the state of the sign-in is what it accepts",
	"GET /api/v1/admin/api-gateway/oauth/callback": "a service sends the browser back to it; the state of the sign-in is what it accepts",
}

// A member and somebody with no sign-in are refused by every administrators'
// route, on the listener as it is served (#3479 to #3489).
func TestOnlyAnAdministratorReachesAnAdminRoute_RealDB(t *testing.T) {
	const member = "member-key"
	_, dsn := testdb.NewWithDSN(t)
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test", SlowRequestThreshold: time.Hour}, Semantic: platform.SemanticConfig{Provider: "noop"},
		Query: platform.QueryConfig{Provider: "noop"}, Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: ptr(true)},
		Admin: platform.AdminConfig{Enabled: ptr(true), Persona: "admin"},
		Auth: platform.AuthConfig{APIKeys: platform.APIKeyAuthConfig{Enabled: true, Keys: []platform.APIKeyDef{
			{Key: member, Name: "member", Roles: []string{"analysts"}},
		}}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"admin": {DisplayName: "Administrators", Roles: []string{"admins"}}, "analyst": {DisplayName: "Analysts", Roles: []string{"analysts"}},
		}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	addr, errCh := freeAddr(t), make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		errCh <- Serve(ctx, mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil), p, addr)
	}()
	t.Cleanup(func() { cancel(); require.NoError(t, <-errCh) })
	awaitListener(t, "http://"+addr+"/healthz")

	asked, open := 0, 0
	for _, route := range scannedRoutes(t) {
		method, path := splitPattern(route)
		if !strings.HasPrefix(path, "/api/v1/admin/") {
			continue
		}
		if openAdminRoutes[route] != "" {
			open++
			continue
		}
		asked++
		for key, want := range map[string]int{member: http.StatusForbidden, "": http.StatusUnauthorized} {
			req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+requestPath(path), http.NoBody)
			require.NoError(t, err)
			if key != "" {
				req.Header.Set("X-API-Key", key)
			}
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			_ = res.Body.Close()
			assert.Equal(t, want, res.StatusCode, "%s as %q", route, key)
		}
	}
	assert.Greater(t, asked, 300)
	assert.Len(t, openAdminRoutes, open, "an entry names a route that is not there any more")
}
