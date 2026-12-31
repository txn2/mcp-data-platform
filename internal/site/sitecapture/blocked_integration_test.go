//go:build integration

package sitecapture

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/headless/headlesstest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

// release serves one page with the policies its _headers gives it.
type release struct{ policies []string }

func (rel release) Tile(w http.ResponseWriter, r *http.Request, _ *site.Route, _ *epform.Viewer) {
	for _, p := range rel.policies {
		w.Header().Add("Content-Security-Policy", p)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><nav hidden>Menu</nav><script>document.querySelector("nav").hidden=false;document.body.append(new Image())</script><h1>` + r.Host + `</h1></body></html>`))
}

func (release) SiteOf(context.Context, string) (string, bool) { return "", false }

// TestCapture_APageIsHeldToItsOwnPolicy_RealDB holds #3743 from the release to
// the answer: the page is drawn under the policy its _headers gives it, so the
// inline script a visitor's browser stops is stopped in the capture too, and
// runs once its hash is in the policy.
func TestCapture_APageIsHeldToItsOwnPolicy_RealDB(t *testing.T) {
	f, _ := newFakes()
	s := New(f, f)
	s.gate = capturegate.New()
	renderer := headless.New(headlesstest.Start(t), nil)
	capture := func(policies ...string) *Result {
		t.Helper()
		s.Bind(renderer, func(ctx context.Context, route *site.Route, viewer *epform.Viewer, v tilepage.View) headless.Page {
			return tilepage.Release{Server: release{policies}}.Capture(ctx, route, viewer, v, tilepage.CaptureRoutes{})
		})
		got, err := s.Capture(as("x"), pat, Request{Site: "news", Sizes: []string{SizePhone, SizeDesktop}})
		require.NoError(t, err)
		return got
	}

	got := capture("default-src 'self'; script-src 'self'", site.FramingDefault)
	require.Len(t, got.Blocked, 1, "%v", got.Blocked)
	assert.Equal(t, "script-src", got.Blocked[0].Directive)
	assert.True(t, strings.HasPrefix(got.Blocked[0].Hash, "sha256-"))
	assert.True(t, got.Settled)
	assert.Empty(t, got.Failed)

	got = capture("default-src 'self'; script-src 'self' '"+got.Blocked[0].Hash+"'", site.FramingDefault)
	assert.Empty(t, got.Blocked)
	got = capture(site.FramingDefault)
	assert.Empty(t, got.Blocked, "the framing default stops nothing on the page itself")
	got = capture("sandbox")
	assert.True(t, got.Settled, "a page whose policy runs no script is still drawn")
}
