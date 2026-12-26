package outsidebrand

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform"
)

func platformWith(t *testing.T, change func(*platform.PortalConfig)) *platform.Platform {
	t.Helper()
	cfg := &platform.Config{}
	change(&cfg.Portal)
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// The name is the brand's, else the portal's title, else what the platform is.
func TestName(t *testing.T) {
	assert.Equal(t, "Harbor Stores", Name(platformWith(t, func(c *platform.PortalConfig) { c.BrandName, c.Title = " Harbor Stores ", "Portal" })))
	assert.Equal(t, "Portal", Name(platformWith(t, func(c *platform.PortalConfig) { c.Title = "Portal" })))
	assert.NotEmpty(t, Name(platformWith(t, func(c *platform.PortalConfig) { c.Title = " " })))
}

func TestOf(t *testing.T) {
	d := Of(platformWith(t, func(c *platform.PortalConfig) {
		c.LogoDark, c.SupportContact, c.TermsURL, c.Timezone = "https://cdn.example.com/dark.png", "help@example.com", "https://example.com/terms", "America/Chicago"
	}), "Harbor Stores")
	assert.Equal(t, "https://cdn.example.com/dark.png", d.Brand.LogoLight, "the one logo there is serves both themes")
	assert.Equal(t, "help@example.com", d.Brand.Help)
	assert.Equal(t, "https://example.com/terms", d.Brand.TermsURL)
	assert.Equal(t, "America/Chicago", d.Zone.String())
	assert.Equal(t, "/portal/", d.Portal)
	assert.NotEmpty(t, d.Images, "the page may load the logo it names")
}

// A page at a site's or an application's address loads nothing from another
// host, the operator's logo included, and links to the portal by its whole
// address or not at all.
func TestElsewhereLoadsNothing(t *testing.T) {
	d := Elsewhere(platformWith(t, func(c *platform.PortalConfig) {
		c.Logo, c.PublicBaseURL = "https://cdn.example.com/logo.png", "https://platform.example.com/"
	}))
	assert.Empty(t, d.Images)
	assert.Empty(t, d.Brand.LogoLight+d.Brand.LogoDark)
	assert.NotContains(t, string(d.Brand.Logo), "cdn.example.com")
	assert.Equal(t, "https://platform.example.com/portal/", d.Portal)
	assert.Empty(t, Elsewhere(platformWith(t, func(*platform.PortalConfig) {})).Portal)
}

// A browser gets a page with a way to try again, and a program what it always
// got. Neither says what went wrong inside.
func TestSignInFailed(t *testing.T) {
	failed := SignInFailed(platformWith(t, func(c *platform.PortalConfig) { c.BrandName = "Harbor Stores" }))
	ask := func(accept string) *httptest.ResponseRecorder {
		w, r := httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/portal/auth/login?return_url=%2Fportal%2Fassets", http.NoBody)
		r.Header.Set("Accept", accept)
		failed(w, r, "failed to initialize login", errors.New("dial tcp 10.0.0.1: refused"))
		return w
	}
	page := ask("text/html,*/*")
	assert.Equal(t, http.StatusInternalServerError, page.Code)
	assert.Contains(t, page.Header().Get("Content-Type"), "text/html")
	assert.Contains(t, page.Body.String(), "Sign-in could not be started")
	assert.Contains(t, page.Body.String(), "/portal/auth/login?return_url=%2Fportal%2Fassets")
	program := ask("application/json")
	assert.Equal(t, http.StatusInternalServerError, program.Code)
	assert.Equal(t, "failed to initialize login\n", program.Body.String())
	assert.NotContains(t, page.Body.String()+program.Body.String(), "10.0.0.1")
}
