// Package assetrefs serves and rewrites the things an asset's content
// references: a managed resource (#1474) or another asset (#1488).
//
// It owns three things a reference needs and no single caller could own alone:
// the URL a reference is served under, the rewrite that swaps a declared
// reference string for that URL as content is served, and the HTTP handler
// that answers the URL with the target's bytes. The portal's own asset and
// version reads, the public share and collection-item reads, and the admin
// console's reads all pass content through the same rewrite, so a reference
// renders identically wherever the asset is opened.
//
// What it deliberately does not touch is the read an agent makes before it
// patches (manage_asset get_content). That path serves the stored content with
// its declared references intact, because an agent handed a rewritten URL would
// write a platform-internal path back into the asset on its next patch and the
// reference would be gone.
package assetrefs

import (
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/contentrefs"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// PathPrefix is the unauthenticated route prefix references are served under.
// It is its own prefix rather than a path below /api/v1/portal/ because the
// route takes no session: the reader is inside a sandboxed frame or holds a
// public share link, and neither carries the portal's cookie. Being a distinct
// prefix is what lets the composition root mount it outside the portal's
// authentication chain instead of carving an exception out of it.
const PathPrefix = "/portal/refs/"

// pathSep separates a URL's path segments.
const pathSep = "/"

// downloadQuery marks a reference URL that serves the target as an attachment
// rather than inline (#2127).
const downloadQuery = "download=1"

// DownloadURL is URL serving the target as an attachment: what a download
// anchor naming a declared reference is rewritten to. A sandboxed frame has an
// opaque origin, so a browser ignores the anchor's download attribute on any
// URL it could fetch and navigates instead; the attachment disposition is
// what turns that navigation into a saved file.
func DownloadURL(base, assetID, refToken string) string {
	return URL(base, assetID, refToken) + "?" + downloadQuery
}

// URL returns the absolute, credential-free URL a reference is served under.
//
// Absolute because the serving surfaces render an asset inside an iframe whose
// document came from a blob: URL: a root-relative path resolved against a
// blob: base does not name the server at all. base is the origin BaseURL
// resolved, with or without a trailing slash; an empty base yields a
// root-relative URL, which is still correct for a reader whose page is served
// from the origin directly.
func URL(base, assetID, refToken string) string {
	return strings.TrimSuffix(base, "/") + PathPrefix + assetID + "/" + refToken
}

// Scheme values that may appear in a resolved origin. They are also the
// allow-list for X-Forwarded-Proto, so a misbehaving proxy cannot put an
// arbitrary scheme into a URL the platform emits.
const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// BaseURL resolves the absolute origin a reader reaches this deployment at:
// the configured public base URL when there is one, and otherwise the scheme
// and host of the request being answered.
//
// The fallback is not a nicety. A reference URL has to be absolute, and a
// deployment that never set portal.public_base_url still serves share links,
// which resolve the same way -- so without it references would be the one
// surface that silently produced URLs no reader could follow.
//
// X-Forwarded-Proto is honored only when r.TLS is nil, which is when a reverse
// proxy is plausibly in front. Where the server terminates TLS itself, an
// attacker-supplied header must not be able to downgrade the real scheme. A
// multi-proxy chain may send a comma-separated list; the leftmost token is the
// originating client's scheme. Anything that is not http or https falls back to
// the default, so a malformed header cannot produce a malformed URL.
//
// An empty result (a request with no Host, which is a unit-test shape rather
// than a served one) yields a root-relative URL from URL above.
func BaseURL(r *http.Request, configured string) string {
	if s := strings.TrimRight(configured, "/"); s != "" {
		return s
	}
	if r == nil || r.Host == "" {
		return ""
	}
	if r.TLS != nil {
		return schemeHTTPS + "://" + r.Host
	}
	return forwardedScheme(r) + "://" + r.Host
}

// forwardedScheme reads the originating client's scheme from
// X-Forwarded-Proto, defaulting to http and refusing anything that is not one
// of the two schemes above.
func forwardedScheme(r *http.Request) string {
	forwarded := r.Header.Get("X-Forwarded-Proto")
	if forwarded == "" {
		return schemeHTTP
	}
	if i := strings.IndexByte(forwarded, ','); i >= 0 {
		forwarded = forwarded[:i]
	}
	forwarded = strings.TrimSpace(forwarded)
	if forwarded == schemeHTTP || forwarded == schemeHTTPS {
		return forwarded
	}
	return schemeHTTP
}

// Rewrite returns content with every declared reference string replaced by the
// URL its reference is served under.
//
// Only the URIs in refs are rewritten. A reference string that appears in the
// content but was never declared is left exactly as written and resolves to
// nothing, so the grant is always the declaration and never a string that
// happens to appear in the body.
//
// Non-textual content is returned untouched: a stored PNG is bytes, and
// scanning it for URIs could only corrupt it.
func Rewrite(content []byte, contentType, base, assetID string, refs []Ref) []byte {
	return FormQuery(nil).Rewrite(content, contentType, base, assetID, refs)
}

// FormQuery is the query string one copy of an asset hands each form page it
// embeds and each endpoint it calls (kind TargetForm or TargetEndpoint): the
// embed marker that lets the asset frame the form (#2331) or call the endpoint
// from its sandbox (#2457), and, for a signed-in reader, their viewer token
// (#2177). Nil or empty values hand none.
type FormQuery func(kind TargetKind, endpoint string) url.Values

// Rewrite is the package's Rewrite with each form page handed what q says; a
// nil FormQuery hands none anything.
func (q FormQuery) Rewrite(content []byte, contentType, base, assetID string, refs []Ref) []byte {
	if len(refs) == 0 || len(content) == 0 || !contenttype.IsTextual(contentType) {
		return content
	}
	pairs := replacements(base, assetID, refs, q)
	if len(pairs) == 0 {
		return content
	}
	in := string(content)
	out := strings.NewReplacer(pairs...).Replace(downloads(in, contentType, base, assetID, refs))
	if out == in {
		// Returning the caller's slice rather than a fresh one keeps a read
		// that changed nothing from costing a copy of the whole document.
		return content
	}
	return []byte(out)
}

// replacements builds the flat old/new argument list strings.NewReplacer takes,
// longest URI first.
//
// The order matters and is not cosmetic. One declared URI can be a prefix of
// another -- "mcp://global/brand/logo.png" and
// "mcp://global/brand/logo.png.bak" differ only by a suffix -- and a replacer
// fed the shorter one first would rewrite the head of the longer URI and leave
// its tail stranded in the markup. Sorting longest-first makes the more
// specific URI win, which is the only reading that can be right.
//
// A reference with an empty URI or token contributes nothing: it could only
// match everywhere or resolve to nothing.
//
// A reference is matched as stored and under the deployment's display scheme
// (#3104): a script's body is exported as it built it, so a page written
// before exports were canonicalized may name a resource as acme:// while the
// declaration is stored as mcp://.
func replacements(base, assetID string, refs []Ref, query FormQuery) []string {
	type pair struct{ old, new string }
	var all []pair
	for _, ref := range refs {
		if ref.URI == "" || ref.RefToken == "" {
			continue
		}
		target := URL(base, assetID, ref.RefToken)
		if ref.TargetKind.Endpoint() {
			target = endpointURL(base, ref.TargetKind, ref.TargetID, query)
		}
		all = append(all, pair{ref.URI, target})
		if shown := refscheme.Display(ref.URI); shown != ref.URI {
			all = append(all, pair{shown, target})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		return len(all[i].old) > len(all[j].old)
	})
	pairs := make([]string, 0, len(all))
	for _, p := range all {
		pairs = append(pairs, p.old, p.new)
	}
	return pairs
}

// endpointURL is the absolute address of a form's page or an endpoint, with
// the query this copy of the asset hands it, if any.
func endpointURL(base string, kind TargetKind, endpoint string, query FormQuery) string {
	prefix := FormPagePrefix
	if kind == TargetEndpoint {
		prefix = EndpointPathPrefix
	}
	u := strings.TrimRight(base, pathSep) + prefix + url.PathEscape(endpoint)
	if query == nil {
		return u
	}
	if q := query(kind, endpoint); len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// downloads rewrites the declared references the content's download anchors
// name to their attachment URL, ahead of the rewrite of every other
// occurrence. Only markup has anchors: a CSV or JSON body is data, and text in
// it that looks like an anchor is left alone.
func downloads(content, contentType, base, assetID string, refs []Ref) string {
	switch contenttype.Normalize(contentType) {
	case contenttype.HTML, contenttype.XHTML, contenttype.JSX, contenttype.SVG, contenttype.Markdown:
	default:
		return content
	}
	tokens := make(map[string]string, len(refs))
	for _, ref := range refs {
		if ref.URI != "" && ref.RefToken != "" && !ref.TargetKind.Endpoint() {
			tokens[ref.URI] = ref.RefToken
		}
	}
	return contentrefs.RewriteDownloadAnchors(content, func(uri string) (string, bool) {
		token, ok := tokens[uri]
		if !ok {
			token, ok = tokens[refscheme.Canon(uri)]
		}
		if !ok {
			return "", false
		}
		return DownloadURL(base, assetID, token), true
	})
}
