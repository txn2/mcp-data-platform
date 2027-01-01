package brandingapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

func TestHandlerReportsTheReferenceScheme(t *testing.T) {
	require.NoError(t, refscheme.Configure("acme", ""))
	t.Cleanup(func() { _ = refscheme.Configure("", "") })
	cfg := &platform.Config{}
	cfg.Portal.Title = "ACME"
	rec := httptest.NewRecorder()
	Handler(cfg)(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/public/branding", http.NoBody))
	var body Response
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "acme", body.ReferenceScheme)
	assert.Equal(t, "ACME", body.PortalTitle)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))

	rec = httptest.NewRecorder()
	Handler(nil)(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/public/branding", http.NoBody))
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.True(t, body.AllowAPIKeyLogin)
}

// The setup page learns whether the desktop app may be used here, what its tab
// is called and which address it is set up with (#3720).
func TestHandlerReportsTheDesktopApp(t *testing.T) {
	desktop := func(change func(*platform.Config)) Desktop {
		cfg := &platform.Config{}
		cfg.Auth.OIDC.Enabled, cfg.Auth.BrowserSession.Enabled = true, true
		cfg.Portal.PublicBaseURL, cfg.Portal.Desktop.Enabled = "https://data.example.com", true
		cfg.Portal.Title = "ACME data portal"
		change(cfg)
		rec := httptest.NewRecorder()
		Handler(cfg)(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/public/branding", http.NoBody))
		var body Response
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body.Desktop
	}
	on := Desktop{Version: 1, Enabled: true, Name: "ACME data portal", URL: "https://data.example.com"}
	assert.Equal(t, on, desktop(func(*platform.Config) {}))
	for name, change := range map[string]func(*platform.Config){
		"turned off":                   func(c *platform.Config) { c.Portal.Desktop.Enabled = false },
		"no sign-in at the provider":   func(c *platform.Config) { c.Auth.OIDC.Enabled = false },
		"no sign-in through a browser": func(c *platform.Config) { c.Auth.BrowserSession.Enabled = false },
	} {
		assert.False(t, desktop(change).Enabled, name)
	}
	assert.Equal(t, "ACME", desktop(func(c *platform.Config) { c.Portal.BrandName = "ACME" }).Name)
	assert.Equal(t, "Büro & データ", desktop(func(c *platform.Config) { c.Portal.Desktop.Name = "Büro & データ" }).Name)
	assert.Len(t, []rune(desktop(func(c *platform.Config) { c.Portal.Title = strings.Repeat("ä", 90) }).Name), 60)
}
