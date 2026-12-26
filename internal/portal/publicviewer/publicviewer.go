// Package publicviewer holds the Content-Security-Policy of the pages a
// shared link opens (internal/portal/shareview). A change to it is reviewed
// here on its own, apart from the code that decides who reaches the pages.
package publicviewer

import "github.com/txn2/mcp-data-platform/internal/portal/embedhosts"

// CSP is the policy of every shared page, with the deployment's embed hosts.
//
// It governs two documents at once, which is what bounds how far it narrows:
// the viewer page, and the untrusted HTML and JSX assets it renders in blob:
// URL iframes, which inherit the creating document's policy. Each remaining
// permissive source is required by one of them:
//
//   - script-src 'unsafe-inline' — both documents carry inline script. The
//     page chooses its theme before it is painted
//     (internal/portal/shareview/page.html), and a stored HTML asset's own <script>
//     blocks are the artifact itself. A per-response nonce would cover the
//     page and blank every HTML asset, because the inherited policy would
//     then reject script the server never saw. What isolates an artifact is
//     the frame, not this directive: the renderers set
//     sandbox="allow-scripts allow-downloads" without allow-same-origin, so
//     artifact script runs in an opaque origin with no reach into the
//     viewer's origin or storage.
//   - script-src 'self' — the content-viewer bundle is loaded from
//     /portal/view/_assets/ as a module rather than inlined, and its chunks
//     are fetched by the same directive as it renders each family (#1355).
//     On an https deployment `https:` already covered this; 'self' is what
//     makes a plaintext deployment work too. It grants the server's own
//     origin, which is where the page itself came from. An HTML asset's frame
//     is an srcdoc document, which inherits this policy with the viewer's
//     origin as its 'self', so it grants the same origin there: that is how
//     a deck loads the served slide runtime on a plaintext deployment.
//   - script-src https: — assets legitimately load third-party script. The
//     JSX renderer resolves react, react-dom, recharts and lucide-react from
//     esm.sh through an import map, and stored HTML artifacts reference CDN
//     libraries directly. Plain http: is not permitted: an https page blocks
//     it as mixed content anyway, so allowing it only widened the policy for
//     plaintext deployments.
//   - script-src blob: — worker-src falls back through child-src to this
//     directive, so dropping blob: would refuse an artifact its own web
//     worker while buying nothing: a blob URL can only be minted by script
//     that is already running, which 'unsafe-inline' has already permitted.
//   - style-src 'unsafe-inline', img-src, font-src — the page and its assets
//     style themselves inline and reference images and webfonts from
//     arbitrary hosts. All three are passive. style-src also carries 'self'
//     for the same reason script-src does: the slide runtime the platform
//     serves under /portal/vendor/reveal/ (#1767) is stylesheets as well as
//     script, and on a plaintext deployment `https:` covers neither.
//   - media-src and object-src 'self' — audio and video stream from the
//     same-origin raw content endpoint, and PDFs render through an <object>
//     pointed at it (ui/src/components/renderers/MediaRenderer.tsx). media-src
//     and frame-src also take the deployment's embed hosts (#2069,
//     internal/portal/embedhosts): the video players and CDNs an HTML asset
//     may frame or play from, and nothing else.
//   - connect-src https: — no viewer path issues a request this directive
//     governs; the page hands content URLs to elements instead. It is here
//     for artifacts that call an API. 'self' rides along for the page's own
//     origin, and, inherited by an srcdoc asset frame as above, it is what
//     lets a map read the basemap archive and the map runtime's glyphs from
//     /portal/maps/ and /portal/vendor/maplibre/ on a plaintext deployment
//     (#2068); a map on an https deployment is covered by `https:` too.
//   - script-src 'wasm-unsafe-eval' — an HTML asset may draw with a library
//     built on WebAssembly (Graphviz, the dotLottie player, #2373), and a
//     WebAssembly module is compiled under this source. It compiles nothing
//     from text: script that is already allowed to run gains no API it did
//     not have, inside a frame whose origin is opaque.
//
// 'unsafe-eval' is deliberately absent: Sucrase transforms JSX in the parent
// page and the iframe runs the result as a module, so no viewer path
// evaluates source at runtime.
//
// CSP directives are necessarily long.
func CSP(hosts []string) string {
	embeds := embedSources(hosts)
	return "frame-src blob: data: 'self'" + embeds + "; " +
		"default-src 'none'; " +
		"script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval' blob: https:; " +
		"style-src 'self' 'unsafe-inline' https:; " +
		"img-src * data: blob:; " +
		"media-src 'self' blob: data:" + embeds + "; " +
		"object-src 'self'; " +
		"font-src * data:; " +
		"connect-src 'self' https:;"
}

// embedSources renders the embed hosts as sources to append to a directive,
// each re-checked by embedhosts so nothing else reaches the header.
func embedSources(hosts []string) string {
	if s := embedhosts.Sources(hosts); s != "" {
		return " " + s
	}
	return ""
}
