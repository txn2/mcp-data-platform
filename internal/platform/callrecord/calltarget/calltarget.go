// Package calltarget names what a recorded call addressed: the tables a
// statement reads, the fields a GraphQL document selects, the resource an API
// request is for. Two calls addressed the same thing when their targets are
// equal, which is how one is found to replace another.
package calltarget

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/sqltables"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// SQL names the datasets a statement reads, as the URNs the catalog knows
// them by.
//
// A reference the statement does not qualify (schema.table, or a bare table)
// is completed by the URN builder with the connection's configured catalog and
// schema, which is what the query engine resolves it against: the SQL tools
// take no catalog or schema of their own, so a call's session catalog is its
// connection's (#2384). The builder names no dataset for a connection it cannot
// resolve or a part it cannot complete, and such a reference is left out. A
// record with no targets is still a record; it is only never declared
// superseded, since supersession compares targets.
func SQL(urn func(connectionKind, connection, catalogName, schema, table string) string, connectionKind, connection, statement string) []string {
	if urn == nil || statement == "" {
		return nil
	}
	var urns []string
	for _, ref := range sqltables.Extract(statement) {
		if ref.Table == "" {
			continue
		}
		if u := urn(connectionKind, connection, ref.Catalog, ref.Schema, ref.Table); u != "" {
			urns = append(urns, u)
		}
	}
	return urns
}

// graphqlTargetPrefix opens the target of a GraphQL call. Like an API call's,
// it is not a dataset URN — there is no catalog entity for a schema field — so
// it is spelled distinctly rather than made to look like one. It is scoped by
// connection for the same reason: the same field name against two endpoints is
// two things.
const graphqlTargetPrefix = "graphql:"

// GraphQL is what a document addresses: whether it only reads (QUERY) or
// writes (MUTATION), the one field it selects as a path, and each field it
// selects as a target. A document that does not parse addresses nothing.
func GraphQL(connection, document, operation string) (method, path string, targets []string) {
	doc, err := gqlschema.Parse(document, operation)
	if err != nil {
		return "", "", nil
	}
	fields := doc.TopLevelFields()
	if len(fields) == 1 {
		path = "/" + fields[0]
	}
	targets = make([]string, 0, len(fields))
	for _, f := range fields {
		targets = append(targets, graphqlTargetPrefix+connection+":"+f)
	}
	return string(doc.Kind()), path, targets
}

// apiTargetPrefix opens the resource target of an API call: the operation with
// its path values resolved, which names one resource rather than the
// operation. The operation itself is a catalog dataset, and the recorder
// adds its mcp:dataset reference as a second target; this one is spelled
// distinctly because no catalog entity is a single resource.
const apiTargetPrefix = "api:"

// API names the resource an API call addressed: its operation id with
// every path parameter resolved into it, or the request line when the caller
// addressed the endpoint by path directly. It is scoped by connection for the
// same reason a dataset URN is scoped by platform: the same operation id
// against two upstreams is two endpoints.
//
// The path parameters are part of the target, not decoration. A target is what
// decides whether two calls addressed the same thing, so an operation id alone
// would make the same mutation against two different resources one target, and
// every call through a generic dispatch endpoint one target (#1352).
//
// A target that cannot distinguish the call is not returned at all. An
// operation id holding a placeholder no path parameter resolved names a
// template rather than a resource, and the empty target it yields is the same
// answer the SQL side gives when it cannot tell what a statement read: not
// comparable, so never declared superseded and never credited as reuse.
func API(connection, method, path, operationID string, pathParams map[string]string) string {
	switch {
	case operationID != "":
		resolved, used, complete := resolveTemplate(operationID, pathParams)
		if !complete {
			return ""
		}
		return apiTargetPrefix + connection + ":" + resolved + unresolvedParams(pathParams, used)
	case path != "":
		// Only the path itself is a template question. A query string may
		// legitimately carry braces in a filter value, and dropping the target
		// over that would lose the endpoint for no reason.
		if route, _, _ := strings.Cut(path, "?"); placeholderPattern.MatchString(route) {
			return ""
		}
		return apiTargetPrefix + connection + ":" + strings.TrimSpace(method+" "+path)
	default:
		return ""
	}
}

// placeholderPattern matches one {name} slot of a path template. The name
// cannot span a path segment, which is what an OpenAPI template guarantees.
var placeholderPattern = regexp.MustCompile(`\{[^{}/]+\}`)

// resolveTemplate substitutes path parameters into a path template, reporting
// which parameters it consumed and whether every slot was filled. A slot with
// no value, or an empty one, leaves the template incomplete: an address with a
// hole in it identifies nothing.
func resolveTemplate(template string, params map[string]string) (resolved string, used map[string]bool, complete bool) {
	used = make(map[string]bool, len(params))
	complete = true
	resolved = placeholderPattern.ReplaceAllStringFunc(template, func(slot string) string {
		name := slot[1 : len(slot)-1]
		value := strings.TrimSpace(params[name])
		if value == "" {
			complete = false
			return slot
		}
		used[name] = true
		return value
	})
	return resolved, used, complete
}

// unresolvedParams renders the path parameters no slot consumed. An operation id
// that is a name rather than a template — which is what a spec declaring
// operationIds gives — carries no slots at all, so this is where its resolved
// resource is stated.
//
// It is rendered as JSON because a target is an identity: Go orders a map's keys
// when it marshals one, so two calls carrying the same values compare equal, and
// a value holding a separator cannot make two different parameter sets render
// alike. Substituting into a template needs no such care — a resolved path is
// the address the request actually used, so two calls resolving to the same one
// did address the same resource.
func unresolvedParams(params map[string]string, used map[string]bool) string {
	extra := make(map[string]string, len(params))
	for name, value := range params {
		value = strings.TrimSpace(value)
		if used[name] || value == "" {
			continue
		}
		extra[name] = value
	}
	if len(extra) == 0 {
		return ""
	}
	encoded, err := json.Marshal(extra)
	if err != nil {
		// Unreachable for map[string]string; a target that cannot be rendered
		// is no target rather than a partial one.
		return ""
	}
	return "(" + string(encoded) + ")"
}

// IsRequest reports whether a target names the resource of an API request,
// which is no dataset of the catalog.
func IsRequest(target string) bool { return strings.HasPrefix(target, apiTargetPrefix) }

// Operation is the operation of the API catalog a request called: the one it
// named, or the one its method and path matched when it was recorded. An
// example is found by it, so a request without one has no place to be listed.
func Operation(named string, targets []string) string {
	if named != "" {
		return named
	}
	for _, t := range targets {
		if ref, err := catalog.ParseRef(t); err == nil && ref.Kind == catalog.KindDataset && len(ref.Path) == 1 {
			return ref.Path[0]
		}
	}
	return ""
}
