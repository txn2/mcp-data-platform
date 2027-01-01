//go:build integration

package httpserver

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/desktop"
	"github.com/txn2/mcp-data-platform/internal/desktop/desktoptest"
	"github.com/txn2/mcp-data-platform/internal/desktop/idptest"
	"github.com/txn2/mcp-data-platform/internal/platform/portalcfg"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// serveDesktop is one replica of a platform with the desktop app turned on.
func serveDesktop(t *testing.T, dsn, addr, public, issuer string, enabled bool) string {
	t.Helper()
	cfg := &platform.Config{
		Server: platform.ServerConfig{Name: "test", SlowRequestThreshold: time.Hour}, Semantic: platform.SemanticConfig{Provider: "noop"},
		Query: platform.QueryConfig{Provider: "noop"}, Database: platform.DatabaseConfig{DSN: dsn},
		Portal: platform.PortalConfig{Enabled: ptr(true), PublicBaseURL: public, Title: "Data & Reports", Desktop: portalcfg.Desktop{Enabled: enabled}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"analyst": {DisplayName: "Analyst", Roles: []string{"analyst"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
		}},
	}
	cfg.Auth.OIDC = platform.OIDCAuthConfig{Enabled: true, Issuer: issuer, ClientID: idptest.ClientID, ClientSecret: idptest.ClientSecret, Audience: idptest.ClientID, RoleClaimPath: "realm_access.roles"}
	cfg.Auth.BrowserSession = platform.BrowserSessionConfig{
		Enabled: true, Secure: ptr(false), SigningKey: base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
	}
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	errCh := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, p.Start(ctx), "a person has no roles before the people are read")
	go func() {
		errCh <- Serve(ctx, mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil), p, addr)
	}()
	t.Cleanup(func() {
		require.NoError(t, p.Stop(context.Background()))
		cancel()
		require.NoError(t, <-errCh)
	})
	awaitListener(t, "http://"+addr+"/healthz")
	return "http://" + addr
}

// The app signs in over two replicas of the platform as it is served, and
// reads who signed in. Its computer is listed for them and can be removed.
func TestTheDesktopAppSignsIn_RealDB(t *testing.T) {
	t.Setenv("ENCRYPTION_KEY", strings.Repeat("ab", 32))
	_, dsn := testdb.NewWithDSN(t)
	idp := idptest.New(t, &idptest.Person{Subject: "kc-ana", Email: "ana@example.com", First: "Ana", Last: "Silva", Roles: []string{"analyst"}})
	first, second := freeAddr(t), freeAddr(t)
	public := "http://" + first
	idp.Register(public + "/portal/auth/callback")
	one := serveDesktop(t, dsn, first, public, idp.URL, true)
	two := serveDesktop(t, dsn, second, public, idp.URL, true)

	browser, app := desktoptest.NewClient(t), desktoptest.App(t)
	attempt := desktoptest.NewAttempt("anas-laptop")
	// The browser passes the provider and arrives at the page that asks. The
	// test binary has no portal build, so the page itself is not served.
	res := browser.Ask(http.MethodGet, one+attempt.Path(), nil)
	require.Equal(t, http.StatusFound, res.Status, res.Body)
	res = browser.Ask(http.MethodGet, res.Header.Get("Location"), nil)
	back, err := url.Parse(res.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, first, back.Host)
	require.Equal(t, "/portal/auth/callback", back.Path)
	back.Host = second
	res = browser.Ask(http.MethodGet, back.String(), nil)
	require.Equal(t, http.StatusFound, res.Status, res.Body)
	require.Equal(t, desktop.SignInPage, res.Header.Get("Location"))

	res = browser.Ask(http.MethodGet, one+"/portal/auth/desktop/request", nil)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	var asked struct{ Token string }
	res.JSON(t, &asked)
	res = browser.Ask(http.MethodPost, two+"/portal/auth/desktop/confirm", asked, "Origin", public)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	var opened struct{ Open string }
	res.JSON(t, &opened)
	link, err := url.Parse(opened.Open)
	require.NoError(t, err)
	require.Equal(t, public, link.Query().Get("url"))

	res = app.Ask(http.MethodPost, one+"/portal/auth/desktop/session", map[string]string{"code": link.Query().Get("code"), "verifier": attempt.Verifier})
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	var held struct{ Credential string }
	res.JSON(t, &held)
	for _, at := range []string{one, two} {
		res = app.Ask(http.MethodGet, at+"/api/v1/portal/me", nil)
		require.Equal(t, http.StatusOK, res.Status, res.Body)
		assert.Contains(t, res.Body, `"ana@example.com"`)
	}
	var me struct {
		CSRF string `json:"csrf_token"`
	}
	res.JSON(t, &me)
	assert.Equal(t, http.StatusUnauthorized, browser.Ask(http.MethodGet, one+"/api/v1/portal/me", nil).Status, "the browser is not signed in to the portal by it")

	res = app.Ask(http.MethodPost, two+"/portal/auth/desktop/renew", held)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	res.JSON(t, &held)

	res = app.Ask(http.MethodGet, one+"/api/v1/portal/desktop/devices", nil)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	var list struct{ Devices []struct{ ID, Name string } }
	res.JSON(t, &list)
	require.Len(t, list.Devices, 1)
	assert.Equal(t, "anas-laptop", list.Devices[0].Name)
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, app.Ask(http.MethodGet, one+"/api/v1/admin/people/ana@example.com/devices", nil).Status, "an analyst is no administrator")

	mine := one + "/api/v1/portal/desktop/devices/" + list.Devices[0].ID
	require.Equal(t, http.StatusForbidden, app.Ask(http.MethodDelete, mine, nil).Status)
	res = app.Ask(http.MethodDelete, mine, nil, "X-CSRF-Token", me.CSRF)
	require.Equal(t, http.StatusNoContent, res.Status, "the page's token is good after the app renewed the session: %s", res.Body)
	assert.Equal(t, http.StatusUnauthorized, app.Ask(http.MethodGet, one+"/api/v1/portal/me", nil).Status)
	assert.Equal(t, http.StatusUnauthorized, app.Ask(http.MethodPost, two+"/portal/auth/desktop/renew", held).Status)

	var branding struct {
		Desktop struct {
			Version int
			Enabled bool
			Name    string
		}
	}
	res = desktoptest.NewClient(t).Ask(http.MethodGet, one+"/api/v1/admin/public/branding", nil)
	require.Equal(t, http.StatusOK, res.Status)
	res.JSON(t, &branding)
	assert.True(t, branding.Desktop.Enabled)
	assert.Equal(t, 1, branding.Desktop.Version)
	assert.Equal(t, "Data & Reports", branding.Desktop.Name)
}

// Turned off, which it is by default, the start leads to the setup page and
// no program gets a session.
func TestTheDesktopAppIsOff_RealDB(t *testing.T) {
	_, dsn := testdb.NewWithDSN(t)
	idp := idptest.New(t, &idptest.Person{Subject: "kc-ana", Email: "ana@example.com"})
	addr := freeAddr(t)
	at := serveDesktop(t, dsn, addr, "http://"+addr, idp.URL, false)
	c := desktoptest.App(t)
	res := c.Ask(http.MethodGet, at+desktoptest.NewAttempt("laptop").Path(), nil)
	assert.Equal(t, http.StatusFound, res.Status)
	assert.Equal(t, desktop.SetupPage, res.Header.Get("Location"))
	assert.Equal(t, http.StatusUnauthorized, c.Ask(http.MethodPost, at+"/portal/auth/desktop/session", map[string]string{"code": "a", "verifier": "b"}).Status)
	res = c.Ask(http.MethodGet, at+"/api/v1/admin/public/branding", nil)
	assert.Contains(t, strings.ReplaceAll(res.Body, " ", ""), `"desktop":{"version":1,"enabled":false`)
}
