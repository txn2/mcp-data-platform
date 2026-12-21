package apigateway

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/callargs"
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

// address settles where a call goes before any gating or upstream work: an
// operation id becomes its method and path, so the route policy, path
// validation and audit all see the values a plain method+path call would
// (#1046), and a path written as a whole URL, which names its host (#3130), is
// made relative, so the route policy reads the same path on every host.
func (c *conn) address(in *InvokeInput) error {
	method, path, err := operationAddressing{
		Method: in.Method, Path: in.Path, OperationID: in.OperationID,
		Spec: in.Spec, PathParams: in.PathParams,
	}.resolve(c)
	if err != nil {
		return err
	}
	host, path, err := c.cfg.hosts().Resolve(in.Host, path)
	if err != nil {
		return err
	}
	in.Method, in.Path, in.Host = method, path, host
	return nil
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
	concrete, subErr := pathtemplate.Fill(match.path, a.PathParams)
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

// The toolkit answers what a call's records may keep (#3183).
var _ callargs.Gateway = (*Toolkit)(nil)

// CallTarget is the connection's keep_call_arguments and the catalog operation
// a call addresses. Every name in it is the catalog's own: a caller's string
// no operation matches is never in it.
func (t *Toolkit) CallTarget(ctx context.Context, a callargs.Address) callargs.Target {
	c, ok := t.serving(ctx, a.Connection)
	if !ok {
		return callargs.Target{}
	}
	out := callargs.Target{Served: true, Keeps: c.cfg.KeepCallArguments}
	if out.Keeps {
		return out
	}
	if a.OperationID != "" {
		return c.declaredTarget(out, a)
	}
	method, err := validateMethod(a.Method)
	if err != nil {
		return out
	}
	out.Method = method
	_, path, err := c.cfg.hosts().Resolve("", a.Path)
	if err != nil {
		return out
	}
	path = ensureLeadingSlash(stripQueryAndFragment(path))
	out.Template = operationTemplate(c, method, path)
	out.OperationID = c.resolveViaRouter(method, path)
	return out
}

// declaredTarget is the target of a call naming an operation id the catalog
// declares. An id several specs declare is kept without a path, since which of
// them was meant is not known.
func (c *conn) declaredTarget(out callargs.Target, a callargs.Address) callargs.Target {
	if _, ok := c.specs[a.Spec]; ok {
		out.Spec = a.Spec
	}
	match, candidates := resolveOperation(c.specs, a.OperationID, out.Spec)
	switch {
	case match != nil:
		out.OperationID, out.Method, out.Template = a.OperationID, match.method, match.path
	case len(candidates) > 0:
		out.OperationID = a.OperationID
	}
	return out
}
