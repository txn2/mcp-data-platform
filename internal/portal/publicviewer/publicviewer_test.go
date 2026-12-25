package publicviewer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/publicviewer"
)

// requiredDirectives are the policy fragments the public viewers depend on. A
// CSP is only ever wrong in production — the browser silently blocks whatever
// the policy forgot — so each directive a viewer needs is asserted by name.
var requiredDirectives = []string{
	"default-src 'none'",
	// Audio and video render from the same-origin raw content endpoint; without
	// media-src the browser refuses the element's source outright.
	"media-src 'self' blob: data:",
	// The PDF viewer embeds the content endpoint.
	"object-src 'self'",
	"script-src",
	"style-src",
	"img-src",
	"font-src",
	"connect-src",
}

func TestCSP(t *testing.T) {
	t.Parallel()

	csp := publicviewer.CSP(nil)
	for _, directive := range requiredDirectives {
		require.Containsf(t, csp, directive, "asset CSP is missing %q", directive)
	}
	require.Contains(t, csp, "frame-src blob: data: 'self'")
}

// directives splits a policy into directive name → source list.
func directives(csp string) map[string][]string {
	out := map[string][]string{}
	for part := range strings.SplitSeq(csp, ";") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 {
			continue
		}
		out[fields[0]] = fields[1:]
	}
	return out
}

// TestActiveDirectivesDenyPlaintextAndEval pins the two properties that make
// this policy worth having. The active surface is script, the fetches script
// makes, and the frames that get to run script under this policy by
// inheritance: a source list that admits plain http: lets a network attacker
// on a plaintext deployment supply code to a page rendering someone else's
// asset, and 'unsafe-eval' hands every artifact a runtime compiler. Both are
// asserted on the parsed directive rather than on the whole string so a
// permissive source in a passive directive (img-src, font-src) cannot
// satisfy them.
func TestActiveDirectivesDenyPlaintextAndEval(t *testing.T) {
	t.Parallel()

	parsed := directives(publicviewer.CSP(nil))
	for _, directive := range []string{"script-src", "connect-src", "frame-src"} {
		sources := parsed[directive]
		require.NotEmptyf(t, sources, "%s carries no sources", directive)
		require.NotContainsf(t, sources, "http:", "%s admits script over plaintext http", directive)
		require.NotContainsf(t, sources, "*", "%s admits any source at all", directive)
	}
	require.NotContains(t, parsed["script-src"], "'unsafe-eval'",
		"the JSX pipeline transforms in the parent page and runs the result as a module; nothing evaluates source at runtime")
	require.Contains(t, parsed["script-src"], "'unsafe-inline'",
		"the viewer page's own scripts are inline, and a stored HTML asset's inline script is the artifact")
	require.Contains(t, parsed["script-src"], "https:",
		"the JSX import map resolves from esm.sh and HTML artifacts reference CDN libraries")
	require.Contains(t, parsed["script-src"], "blob:",
		"worker-src falls back through child-src to script-src, so dropping blob: refuses an artifact its own worker")
	require.Contains(t, parsed["script-src"], "'wasm-unsafe-eval'",
		"an HTML asset drawing with a WebAssembly library (Graphviz, dotLottie) compiles its module under this source (#2373)")
}

// TestCSPCarriesTheEmbedHosts is #2069 on the share viewer: the embed hosts are
// sources of frame-src and media-src and of nothing else, and an empty list
// leaves both at the platform's own origin.
func TestCSPCarriesTheEmbedHosts(t *testing.T) {
	t.Parallel()
	hosts := []string{"https://fast.wistia.net", "cdn.example.com"}
	d := directives(publicviewer.CSP(hosts))
	for _, dir := range []string{"frame-src", "media-src"} {
		assert.Contains(t, d[dir], "https://fast.wistia.net", dir)
		assert.Contains(t, d[dir], "https://cdn.example.com", "%s, a bare host gains https", dir)
	}
	for dir, sources := range d {
		if dir == "frame-src" || dir == "media-src" {
			continue
		}
		assert.NotContains(t, sources, "https://fast.wistia.net", "%s widened", dir)
	}
	off := directives(publicviewer.CSP([]string{}))
	assert.Equal(t, []string{"blob:", "data:", "'self'"}, off["frame-src"])
	assert.Equal(t, []string{"'self'", "blob:", "data:"}, off["media-src"])
}

// TestCSPRefusesAHostThatWouldInjectADirective: a value that never passed
// through the admin route's check still cannot end a directive in the header.
func TestCSPRefusesAHostThatWouldInjectADirective(t *testing.T) {
	t.Parallel()
	csp := publicviewer.CSP([]string{"https://ok.example.com", "evil.example.com; script-src *"})
	assert.NotContains(t, csp, "script-src *")
	assert.NotContains(t, csp, "evil.example.com")
	assert.Equal(t, []string{"blob:", "data:", "'self'"}, directives(csp)["frame-src"],
		"an invalid list adds nothing rather than part of itself")
}
