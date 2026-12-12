// Package apibasepath is where an API connection's operations sit on its
// upstream: the path each spec server declares, the prefix a spec contributes
// once the connection's base_url is taken into account, and the one join of
// that prefix and an operation's spec-relative path (#3013). It was moved out
// of the api gateway toolkit, which reads it everywhere it prefixes an
// operation.
package apibasepath

import (
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// pathSep is the URL path separator.
const pathSep = "/"

// Servers returns the path component of every declared
// servers[].url, in declaration order, with any trailing slash
// stripped. Vendors that ship each component spec under a distinct
// version segment (for example a connection whose connection.base_url
// is the host and whose specs each declare "https://host/foo/v1",
// "https://host/bar/v2") rely on the first entry so api_discover
// reports the full path the model should pass to api_invoke_endpoint,
// not the spec-relative path that 404s when the segment is missing
// from the connection's base_url.
//
// The remaining entries matter when one curated spec is shared across
// several connections that speak the identical API — the intended
// pattern for a multi-connection catalog. Each connection's base_url
// matches a different servers[] entry, and Effective
// consults them all so the connection whose base_url already carries
// its own documented prefix does not get some other server's prefix
// glued on top (issue #1298).
//
// Entries are positional: a server with an empty, unparseable, or
// root-only path yields "" rather than being dropped, so index 0 is
// always servers[0] and the prefix a spec contributes stays whatever
// its first server declares. A spec whose servers are bare hosts
// therefore contributes no prefix, and operations carry their
// spec-relative paths with the connection's base_url as the only prefix
// the toolkit joins.
//
// Only the path component is extracted; the scheme and host on each
// servers[].url are ignored because the connection's base_url is the
// operator's authoritative choice of host (one spec author's preferred
// host should not override an operator who pointed the connection at a
// sandbox or proxied endpoint).
func Servers(doc *openapi3.T) []string {
	if doc == nil {
		return nil
	}
	paths := make([]string, 0, len(doc.Servers))
	for _, s := range doc.Servers {
		if s == nil {
			paths = append(paths, "")
			continue
		}
		paths = append(paths, ServerPath(s.URL))
	}
	return paths
}

// ServerPath extracts the normalized path component of one
// servers[].url. Returns "" for an empty, unparseable, or root-only
// URL, which the caller treats as "this server contributes no prefix".
func ServerPath(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	p := strings.TrimSuffix(u.Path, pathSep)
	if p == "" {
		return ""
	}
	// OpenAPI 3.0 explicitly allows relative server URLs whose path
	// has no leading slash (e.g. servers: [{url: "v1"}]). The
	// downstream invoke validator rejects paths that do not start
	// with "/", so any synthesized OperationSummary.Path built from
	// such a base would 400 at invoke time. Prepend the slash so
	// the synthesized full path is a valid request path.
	if !strings.HasPrefix(p, pathSep) {
		return pathSep + p
	}
	return p
}

// Effective returns the prefix to apply to every
// operation's spec-relative path so the toolkit's invoke-time URL
// join produces the upstream URL without doubling segments.
//
// specBases are the spec's declared server paths in order (see
// Servers); specBases[0] is the prefix the spec contributes.
// The rule: drop that prefix when the connection's base_url path
// already ends with ANY declared server path — that connection is
// already pointed at a base the spec documents, so prefixing would
// double it. In every other case specBases[0] is preserved.
//
// Consulting every server, not just the first, is what lets one
// curated spec back several connections that speak the identical API.
// Each such connection's base_url matches a different servers[] entry;
// checking only the first meant every connection but that one had the
// first server's path glued onto its own, producing an upstream URL
// that concatenated two different deployments' prefixes (issue #1298).
//
// Examples (spec declares servers /v1 and /api/v2):
//
//	conn=https://api.example.com         -> "/v1"
//	conn=https://api.example.com/v1      -> ""
//	conn=https://api.example.com/api/v2  -> ""
//	conn=https://api.example.com/legacy  -> "/v1"
//
// Empty inputs short-circuit: an empty spec base means there is
// nothing to prefix, an unparseable connection URL falls back to
// the spec base verbatim (preserves the pre-existing behavior of
// every connection that ships before this dedupe landed).
func Effective(connBaseURL string, specBases []string) string {
	if len(specBases) == 0 {
		return ""
	}
	// A base of "/" is the root: no prefix (#3013). An operator's
	// base_path of "/" still wins over the spec's servers[] paths, since
	// it reaches here as specBases[0] in their place.
	primary := strings.TrimSuffix(specBases[0], pathSep)
	if primary == "" {
		return ""
	}
	u, err := url.Parse(connBaseURL)
	if err != nil {
		return primary
	}
	connPath := strings.TrimSuffix(u.Path, pathSep)
	if connPath == "" {
		return primary
	}
	for _, base := range specBases {
		if base != "" && strings.HasSuffix(connPath, base) {
			return ""
		}
	}
	return primary
}

// Join is an operation's runtime path: the effective base path
// and the spec-relative path joined with exactly one "/" between them
// (#3013). Every place that prefixes an operation goes through it, so a
// base of "/" or one ending in "/" never yields a "//" path, which the
// invoke validator refuses as a protocol-relative address.
func Join(base, raw string) string {
	base = strings.TrimRight(base, pathSep)
	if !strings.HasPrefix(raw, pathSep) {
		raw = pathSep + raw
	}
	return base + raw
}
