package apigateway

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// operationAddressing carries the two mutually-exclusive ways a caller
// can name the operation an invoke/export call targets:
//
//   - operation_id (+ optional spec, + optional path_params): the stable
//     identifier api_discover already
//     speak. path_params are substituted into the operation's path
//     template so the caller never hand-substitutes /users/{id}.
//   - method + path: the raw addressing for uncataloged calls, where
//     the caller has already substituted any path parameters.
//
// resolve collapses either form to the concrete (method, path) the rest
// of the request pipeline (route policy, validatePath, buildURL)
// consumes, so exactly one place understands the operation_id shortcut
// and the buffered invoke, raw passthrough, and api_export paths cannot
// drift on it (issue #1046).
type operationAddressing struct {
	Method      string
	Path        string
	OperationID string
	Spec        string
	PathParams  map[string]string
}

// resolve returns the concrete (method, path) for the call. In the plain
// method+path mode it returns them unchanged, once the path is inside the
// connection's required prefix. In the operation_id mode it
// resolves the id against the connection's catalog and substitutes
// path_params into the resolved path template. It is an error to supply
// both addressing modes at once, or to supply path_params without an
// operation_id (there is no template to substitute into).
func (a operationAddressing) resolve(c *conn) (method, path string, err error) {
	if a.OperationID == "" {
		if len(a.PathParams) > 0 {
			return "", "", errors.New("apigateway: path_params requires operation_id; without operation_id, substitute values into path directly")
		}
		if a.Method == "" && a.Path == "" {
			return "", "", errors.New("apigateway: provide operation_id, or method and path")
		}
		if err := c.checkRequiredPathPrefix(a.Method, a.Path); err != nil {
			return "", "", err
		}
		return a.Method, a.Path, nil
	}
	if a.Method != "" || a.Path != "" {
		return "", "", errors.New("apigateway: provide either operation_id or method+path, not both")
	}
	return resolveOperationTarget(c, a)
}

// resolveOperationTarget maps an operation_id (with optional spec filter
// and path_params) to the concrete (method, path) a call needs. It reuses
// the same resolveOperation walk api_discover uses so the id
// that reads a schema is exactly the id that invokes it. Errors are
// caller-actionable: no catalog, id-not-found, ambiguity across specs, or
// a path-parameter mismatch.
func resolveOperationTarget(c *conn, a operationAddressing) (method, path string, err error) {
	if len(c.specs) == 0 {
		return "", "", errors.New("apigateway: connection has no catalog specs; call with method+path instead of operation_id")
	}
	match, candidates := resolveOperation(c.specs, a.OperationID, a.Spec)
	if match == nil {
		if len(candidates) > 1 {
			return "", "", ambiguousOperationError(a.OperationID, candidates)
		}
		return "", "", fmt.Errorf("apigateway: operation_id %q not found in connection catalog", a.OperationID)
	}
	concrete, subErr := substitutePathParams(match.path, a.PathParams)
	if subErr != nil {
		return "", "", subErr
	}
	// An operation whose servers entry names an additional host is sent
	// there (#3130), as a whole URL the caller's host resolution reads.
	if host := c.cfg.hosts().ServerHost(match.op.Servers); host != "" {
		return match.method, c.cfg.hosts().AbsoluteOn(host, concrete), nil
	}
	return match.method, concrete, nil
}

// substitutePathParams replaces each {name} placeholder in an OpenAPI
// path template with the matching value from params, URL-path-escaping
// each value so a substituted id cannot smuggle path structure into the
// request. Placeholders are matched per occurrence rather than per
// segment, so a segment carrying two of them ("/points/{lat},{lon}") or
// mixing one with literal text ("/files/{name}.json") resolves to the
// parameter names the spec actually declares — the same rule
// segmentMatches applies when routing, so substitution and resolution
// agree on what a placeholder is (issue #1297). A template with no
// placeholders returns unchanged.
//
// Errors are returned for a missing required parameter, an empty value
// (which would collapse to an empty path segment), or a stray parameter
// that matches no placeholder (a typo guard — the caller almost always
// meant a different name or a query_params entry).
func substitutePathParams(template string, params map[string]string) (string, error) {
	segs := strings.Split(template, pathSep)
	used := make(map[string]bool, len(params))
	var missing []string
	for i, seg := range segs {
		substituted, absent, err := substituteSegment(seg, params, used)
		if err != nil {
			return "", err
		}
		missing = append(missing, absent...)
		segs[i] = substituted
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return "", fmt.Errorf("apigateway: missing required path parameter(s): %s", strings.Join(missing, ", "))
	}
	if unknown := unusedParams(params, used); len(unknown) > 0 {
		return "", fmt.Errorf("apigateway: path parameter(s) not present in the operation path template: %s", strings.Join(unknown, ", "))
	}
	return strings.Join(segs, pathSep), nil
}

// substituteSegment rewrites one path-template segment, replacing every
// placeholder it carries with the escaped value from params, and returns
// the rewritten segment alongside the names params had no value for.
// Names are returned rather than reported so the caller can collect the
// misses across every segment and name them all in one error instead of
// making the caller discover them one retry at a time. A segment with no
// placeholder is returned verbatim; an unsubstituted placeholder is left
// in place, which only ever reaches the caller on the error path.
func substituteSegment(seg string, params map[string]string, used map[string]bool) (
	substituted string, missing []string, err error,
) {
	matches := pathtemplate.Placeholder.FindAllStringSubmatchIndex(seg, -1)
	if len(matches) == 0 {
		return seg, nil, nil
	}
	var (
		out    strings.Builder
		copied int
	)
	for _, m := range matches {
		name := seg[m[nameStart]:m[nameEnd]]
		val, ok := params[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		if val == "" {
			return "", nil, fmt.Errorf("apigateway: path parameter %q is empty; provide a non-empty value", name)
		}
		_, _ = out.WriteString(seg[copied:m[holeStart]])
		_, _ = out.WriteString(escapePathParam(val))
		copied = m[holeEnd]
		used[name] = true
	}
	_, _ = out.WriteString(seg[copied:])
	return out.String(), missing, nil
}

// escapePathParam escapes one path_params value as one segment, its "@" as
// "%40" too: the gateway refuses a raw "@" in a path, and "%40" cannot move
// the host (#3123).
func escapePathParam(val string) string {
	return strings.ReplaceAll(url.PathEscape(val), "@", "%40")
}

// Offsets into one FindAllStringSubmatchIndex match for
// placeholderPattern: the pair bounding the whole "{name}" hole, then
// the pair bounding the captured name inside the braces.
const (
	holeStart = 0
	holeEnd   = 1
	nameStart = 2
	nameEnd   = 3
)

// unusedParams returns the sorted names in params that were not consumed
// by a placeholder. Empty when every supplied parameter matched.
func unusedParams(params map[string]string, used map[string]bool) []string {
	var unknown []string
	for name := range params {
		if !used[name] {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	return unknown
}

// ambiguousOperationError formats the "operation_id defined in more than
// one spec" case into a caller-actionable error naming the candidate
// specs, so the model can retry with spec=<name>. Mirrors the
// disambiguation contract api_discover exposes.
func ambiguousOperationError(operationID string, candidates []schemaCandidate) error {
	specs := make([]string, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		if seen[c.Spec] {
			continue
		}
		seen[c.Spec] = true
		specs = append(specs, c.Spec)
	}
	sort.Strings(specs)
	return fmt.Errorf("apigateway: %w: %q is defined in multiple specs (%s); pass spec to disambiguate",
		ErrAmbiguousOperation, operationID, strings.Join(specs, ", "))
}

// operationTemplate returns the catalog path template that a concrete
// (method, path) resolves to, or "" when the connection has no catalog
// or declares no operation serving that path.
//
// The route policy needs it because the two surfaces that consult a
// persona's rules hold the path in different forms: api_discover
// filters the operations the catalog declares, whose paths are
// templates, while an invoke has already substituted its parameters. A
// rule naming "/v1/orders/{id}" hides the operation from the listing,
// and without this lookup it would let the call to "/v1/orders/42"
// through.
//
// A literal path wins over a templated one, so a rule against
// "/v1/orders/summary" is not answered with "/v1/orders/{id}" when the
// catalog declares both.
func operationTemplate(c *conn, method, path string) string {
	if c == nil {
		return ""
	}
	var templated string
	for _, op := range c.operations {
		if !strings.EqualFold(op.Method, method) {
			continue
		}
		if op.Path == path {
			return op.Path
		}
		if templated == "" && pathtemplate.Match(path, op.Path) {
			templated = op.Path
		}
	}
	return templated
}

// routeTemplateFor resolves the catalog template only when a policy will read
// it. The lookup walks the connection's whole operation index, and a
// deployment with no route policy installed pays nothing for a value nobody
// consults.
func routeTemplateFor(policy RoutePolicy, c *conn, method, path string) string {
	if policy == nil {
		return ""
	}
	return operationTemplate(c, method, path)
}
