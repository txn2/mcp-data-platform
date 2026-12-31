package persona

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// ToolFilter filters tools based on persona rules.
type ToolFilter struct {
	registry *Registry
}

// NewToolFilter creates a new tool filter.
func NewToolFilter(registry *Registry) *ToolFilter {
	return &ToolFilter{registry: registry}
}

// IsAllowed checks if a tool is allowed for a persona.
func (*ToolFilter) IsAllowed(persona *Persona, toolName string) bool {
	allowed, _, _ := evaluateToolAccess(persona, toolName)
	return allowed
}

// AccessSource indicates which clause of a persona's tool rules
// produced an allow/deny decision. Used by the admin Tools-detail
// endpoint so operators can see WHY a persona allows or denies a tool.
type AccessSource string

const (
	// AccessSourceAllow — an explicit allow pattern matched.
	AccessSourceAllow AccessSource = "allow"
	// AccessSourceDeny — an explicit deny pattern matched (takes precedence over allow).
	AccessSourceDeny AccessSource = "deny"
	// AccessSourceDefault — no allow pattern matched; falls through to fail-closed default.
	AccessSourceDefault AccessSource = "default"
)

// AccessDecision is the per-tool decision a persona produces for a
// specific tool name, with the matching pattern and source recorded
// so the admin UI can render "why".
type AccessDecision struct {
	Allowed        bool         `json:"allowed"`
	MatchedPattern string       `json:"matched_pattern"`
	Source         AccessSource `json:"source"`
	// Persona is the persona the decision came from, for a person holding
	// several (#2882): the one that allowed it, else empty.
	Persona string `json:"persona,omitempty"`
}

// WhyAllowed returns the access decision for a tool name with the
// matched pattern and source recorded. Mirrors IsAllowed's logic
// (deny first, allow second, default deny last) but surfaces which
// clause produced the decision so callers can explain it to operators.
func (*ToolFilter) WhyAllowed(persona *Persona, toolName string) AccessDecision {
	for _, m := range persona.Held() {
		allowed, pattern, source := evaluateToolAccess(m, toolName)
		if allowed || !persona.Combined() {
			d := AccessDecision{Allowed: allowed, MatchedPattern: pattern, Source: source}
			if persona.Combined() {
				d.Persona = m.Name
			}
			return d
		}
	}
	return AccessDecision{Source: AccessSourceDefault}
}

// evaluateToolAccess is the shared core of IsAllowed and WhyAllowed.
func evaluateToolAccess(persona *Persona, toolName string) (allowed bool, pattern string, source AccessSource) {
	if persona.Combined() {
		// A person holding several personas holds a tool when one of them
		// allows it under its own rules (#2882).
		for _, m := range persona.Held() {
			if ok, pat, src := evaluateToolAccess(m, toolName); ok {
				return true, pat, src
			}
		}
		return false, "", AccessSourceDefault
	}
	if persona == nil {
		// DENY if no persona — fail closed.
		return false, "", AccessSourceDefault
	}
	if persona.External {
		// An external persona calls no tool, whatever its rules say (#2092).
		return false, "", AccessSourceDefault
	}

	// Check deny rules first (they take precedence).
	for _, p := range persona.Tools.Deny {
		if matchPattern(p, toolName) {
			return false, p, AccessSourceDeny
		}
	}

	// Check allow rules.
	for _, p := range persona.Tools.Allow {
		if matchPattern(p, toolName) {
			return true, p, AccessSourceAllow
		}
	}

	// Default deny if no allow rules match.
	return false, "", AccessSourceDefault
}

// IsConnectionAllowed checks if a connection is allowed for a persona.
// Connections are deny-by-default: a persona must carry an explicit
// ConnectionRules.Allow pattern that matches the connection name. An empty
// Allow list grants no connections. Deny rules take precedence over allow.
// Empty connection names are platform-level (always allowed). A nil persona
// is denied (fail-closed).
//
// This mirrors the tool axis (evaluateToolAccess), which also defaults to
// deny. There is no "empty Allow means all connections" shortcut and no
// special-cased connection category — the operator grants exactly the
// connections each persona should reach.
func (f *ToolFilter) IsConnectionAllowed(persona *Persona, connectionName string) bool {
	return f.WhyConnectionAllowed(persona, connectionName).Allowed
}

// WhyConnectionAllowed returns IsConnectionAllowed's verdict with the pattern
// that decided it, so the persona editor can say which rule governs a
// connection (#2257). A platform-level (empty) connection is allowed with no
// pattern; a connection no rule matches is denied by default.
func (f *ToolFilter) WhyConnectionAllowed(persona *Persona, connectionName string) AccessDecision {
	if persona.Combined() {
		for _, m := range persona.Held() {
			if d := f.WhyConnectionAllowed(m, connectionName); d.Allowed {
				d.Persona = m.Name
				return d
			}
		}
		return AccessDecision{Source: AccessSourceDefault}
	}
	if persona == nil {
		return AccessDecision{Source: AccessSourceDefault}
	}

	// Empty connection name = platform-level tools (always allowed).
	if connectionName == "" {
		return AccessDecision{Allowed: true, Source: AccessSourceDefault}
	}

	// Check deny rules first (they take precedence).
	for _, pattern := range persona.Connections.Deny {
		if matchPattern(pattern, connectionName) {
			return AccessDecision{MatchedPattern: pattern, Source: AccessSourceDeny}
		}
	}

	// Deny-by-default: require an explicit allow match.
	for _, pattern := range persona.Connections.Allow {
		if matchPattern(pattern, connectionName) {
			return AccessDecision{Allowed: true, MatchedPattern: pattern, Source: AccessSourceAllow}
		}
	}
	return AccessDecision{Source: AccessSourceDefault}
}

// RouteQuery is one (connection, method, path) an APIRoutes rule set is
// evaluated against.
//
// Path and Template are two forms of the same request and both are
// matched, because the surfaces that consult a rule reach it in
// different forms. api_discover and endpoint search hold the
// operation the catalog declares, whose path is a template
// ("/v1/orders/{id}"); api_invoke_endpoint holds the path the call
// actually reaches, with the parameters substituted
// ("/v1/orders/42"). A rule naming one form has to govern both, or a
// rule that hides an operation from the listing would permit the call
// it hides.
type RouteQuery struct {
	// Connection is the connection name the rules' Connection globs are
	// matched against.
	Connection string
	// Method is the HTTP method, uppercase.
	Method string
	// Path is the concrete request path, with the query the caller wrote
	// after it when there is one. Rules are matched on the path without the
	// query; a deny rule is matched on the text with it too (#3728).
	Path string
	// Template is the catalog path template Path resolved from. Empty
	// when the connection's catalog declares no matching operation, and
	// equal to Path for an operation whose path carries no placeholder.
	Template string
}

// paths returns the path forms a rule's Paths globs are matched against. An
// allow rule is never matched on the query: "/v1/*/public" must not admit
// "/v1/secret?x=/public", which asks for /v1/secret.
func (q RouteQuery) paths() []string {
	path := pathtemplate.ReadAddress(q.Path).Path
	if q.Template == "" || q.Template == path {
		return []string{path}
	}
	return []string{path, q.Template}
}

// deniedBy reports whether a deny rule refuses the call. It is matched against
// the forms an allow rule is, against the text as the caller wrote it when that
// carries a query, and against the other paths a server may take this one for:
// "/v1/items%2F42%2Fkeys" is "/v1/items/42/keys" to many. The rule's own
// escapes are read the same way.
func (q RouteQuery) deniedBy(rule APIRouteRule) bool {
	if !matchAny(rule.Methods, q.Method) {
		return false
	}
	if len(rule.Paths) == 0 {
		return true
	}
	paths := q.paths()
	readings := pathtemplate.Readings(paths[0])
	forms := slices.Concat(paths, []string{q.Path}, readings)
	return slices.ContainsFunc(rule.Paths, func(pattern string) bool {
		return matchAnyPath(pathtemplate.RuleSpellings(pattern), forms) ||
			slices.ContainsFunc(readings, func(path string) bool { return q.isOperation(path, pattern) })
	})
}

// isOperation reports whether path, another reading of the call's own, is a call
// of the operation that a rule names by its template. No operation was looked up
// for a reading. One that still fits the call's own template is that operation,
// as the call is, unless the rule's says more of the path:
// "/v1/orders/summary/" is "/v1/orders/summary" too, and not "/v1/orders/{id}".
func (q RouteQuery) isOperation(path, template string) bool {
	if !pathtemplate.IsTemplated(template) || !pathtemplate.Match(path, template) {
		return false
	}
	return q.Template == "" || !pathtemplate.Match(path, q.Template) || !pathtemplate.Narrower(q.Template, template)
}

// RouteDecision is the verdict a persona's APIRoutes rules produce for
// one RouteQuery, with the rule that produced it recorded so an
// operator can be shown why.
type RouteDecision struct {
	Allowed bool `json:"allowed"`
	// Source is "deny" when a deny rule refused the query and "allow" when
	// an allow rule admitted it. "default" means no rule decided, and
	// Allowed says which of its two cases this is: true when no rule named
	// the connection at all, which leaves the connection-level gate as the
	// sole one, and false when rules named it and none of them admitted
	// this query — a denial the rule set produced rather than any one rule.
	Source AccessSource `json:"source"`
	// MatchedRule is the rule the decision came from. Nil for
	// AccessSourceDefault, and nil when rules touch the connection but
	// none matched the query, which is a denial no single rule produced.
	MatchedRule *APIRouteRule `json:"matched_rule,omitempty"`
	// Persona is the persona that allowed the query, for a person holding
	// several (#2882).
	Persona string `json:"persona,omitempty"`
}

// IsAPIRouteAllowed reports whether the persona may invoke the query's
// method and path on its connection through the HTTP API gateway.
// Layered on top of IsConnectionAllowed: callers MUST also pass the
// connection-level gate; this function adds per-(method, path)
// granularity for kind=api connections.
//
// Semantics (also documented on APIRouteRule):
//   - If no APIRoutes entry's Connection glob matches the connection, the
//     check is a no-op (returns true) — the existing connection-level
//     check is the sole gate, preserving backward-compat for personas
//     written before APIRoutes existed.
//   - If at least one APIRoutes entry matches the connection, the call
//     must pass: no matching deny rule, AND at least one matching allow
//     rule.
//   - A nil persona always denies (fail-closed).
func (f *ToolFilter) IsAPIRouteAllowed(persona *Persona, q RouteQuery) bool {
	return f.WhyAPIRouteAllowed(persona, q).Allowed
}

// WhyAPIRouteAllowed returns the same verdict IsAPIRouteAllowed returns
// with the deciding rule recorded, so the admin test-access route and
// the persona editor can render which rule governs an operation rather
// than only whether it is reachable.
func (f *ToolFilter) WhyAPIRouteAllowed(persona *Persona, q RouteQuery) RouteDecision {
	if persona.Combined() {
		return f.whyCombinedRouteAllowed(persona, q)
	}
	if persona == nil {
		return RouteDecision{Source: AccessSourceDefault}
	}
	relevant := matchingRouteRules(persona.APIRoutes, q.Connection)
	if len(relevant) == 0 {
		// No rule touches this connection — the route check is a no-op
		// and the existing connection-level gate decides.
		return RouteDecision{Allowed: true, Source: AccessSourceDefault}
	}
	allowed := q.paths()
	for i, rule := range relevant {
		if rule.Action == ActionDeny && q.deniedBy(rule) {
			return RouteDecision{Source: AccessSourceDeny, MatchedRule: &relevant[i]}
		}
	}
	for i, rule := range relevant {
		if rule.Action != ActionDeny && routeRuleMatches(rule, q.Method, allowed) {
			return RouteDecision{Allowed: true, Source: AccessSourceAllow, MatchedRule: &relevant[i]}
		}
	}
	return RouteDecision{Source: AccessSourceDefault}
}

// whyCombinedRouteAllowed is WhyAPIRouteAllowed for a person holding more
// than one persona. Each persona's route rules govern only the connections
// that persona allows: a route is allowed when a persona that reaches the
// connection allows it (#2882).
func (f *ToolFilter) whyCombinedRouteAllowed(persona *Persona, q RouteQuery) RouteDecision {
	for _, m := range persona.Held() {
		if !f.IsConnectionAllowed(m, q.Connection) {
			continue
		}
		if d := f.WhyAPIRouteAllowed(m, q); d.Allowed {
			d.Persona = m.Name
			return d
		}
	}
	return RouteDecision{Source: AccessSourceDefault}
}

// matchingRouteRules returns the subset of rules whose Connection glob
// matches the given connection name. Extracted so callers can pre-filter
// the rule set once instead of re-scanning per check.
func matchingRouteRules(rules []APIRouteRule, connection string) []APIRouteRule {
	var out []APIRouteRule
	for _, r := range rules {
		if r.Connection != "" && matchPattern(r.Connection, connection) {
			out = append(out, r)
		}
	}
	return out
}

// routeRuleMatches reports whether a rule's Methods glob matches the
// method and its Paths globs match any of the query's path forms. Empty
// Methods or Paths means "any value" for that dimension.
func routeRuleMatches(rule APIRouteRule, method string, paths []string) bool {
	return matchAny(rule.Methods, method) && matchAnyPath(rule.Paths, paths)
}

// matchAnyPath returns true if patterns is empty (treated as "any") or if
// any pattern matches any of the path forms the query carries.
func matchAnyPath(patterns, paths []string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range paths {
		if matchAny(patterns, p) {
			return true
		}
	}
	return false
}

// matchAny returns true if patterns is empty (treated as "any") or if
// any pattern in the slice matches the value.
func matchAny(patterns []string, value string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if matchPattern(p, value) {
			return true
		}
	}
	return false
}

// FilterTools filters a list of tools based on persona rules.
func (f *ToolFilter) FilterTools(persona *Persona, tools []string) []string {
	if persona == nil {
		return nil // DENY ALL if no persona - fail closed
	}

	var allowed []string
	for _, tool := range tools {
		if f.IsAllowed(persona, tool) {
			allowed = append(allowed, tool)
		}
	}
	return allowed
}

// matchPattern checks if a name matches a glob pattern.
// Supports glob-style patterns with * wildcard.
func matchPattern(pattern, name string) bool {
	matched, err := filepath.Match(pattern, name)
	if err != nil {
		return false
	}
	return matched
}

// Authorizer implements middleware.Authorizer using personas.
type Authorizer struct {
	registry   *Registry
	roleMapper RoleMapper
	filter     *ToolFilter
}

// NewAuthorizer creates a new persona-based authorizer.
func NewAuthorizer(registry *Registry, mapper RoleMapper) *Authorizer {
	return &Authorizer{
		registry:   registry,
		roleMapper: mapper,
		filter:     NewToolFilter(registry),
	}
}

// IsAuthorized checks if the user is authorized for the tool on the given connection.
// Both the tool and the connection must be allowed by the persona's rules.
// Returns the resolved persona name for audit logging.
func (a *Authorizer) IsAuthorized(ctx context.Context, _ string, roles []string, toolName, connectionName string) (allowed bool, personaName, reason string) {
	// Get persona for roles
	persona, err := a.roleMapper.MapToPersona(ctx, roles)
	if err != nil {
		return false, "", "failed to determine persona"
	}

	if persona != nil {
		personaName = persona.Name
	}
	if persona.Combined() {
		return a.authorizeCombined(persona, toolName, connectionName)
	}

	// Check if tool is allowed
	if !a.filter.IsAllowed(persona, toolName) {
		return false, personaName, "tool not allowed for persona: " + personaName
	}

	// Check if connection is allowed
	if !a.filter.IsConnectionAllowed(persona, connectionName) {
		return false, personaName, "connection not allowed for persona: " + personaName
	}

	return true, personaName, ""
}

// authorizeCombined allows a call when one of the personas a person holds
// allows both the tool and the connection (#2882). A tool one persona grants
// and a connection another grants are not combined into a call neither
// persona allows. The refusal names every persona held.
func (a *Authorizer) authorizeCombined(p *Persona, toolName, connectionName string) (allowed bool, personaName, reason string) {
	toolHeld := false
	for _, m := range p.Held() {
		if !a.filter.IsAllowed(m, toolName) {
			continue
		}
		toolHeld = true
		if a.filter.IsConnectionAllowed(m, connectionName) {
			return true, p.Name, ""
		}
	}
	held := strings.Join(Names(p.Name), ", ")
	if !toolHeld {
		return false, p.Name, "tool not allowed for any of the personas held: " + held
	}
	return false, p.Name, "no persona held allows this tool on this connection: " + held
}

// AllowedByName is AllowedBy for a resolved persona name, as the tool-call
// middleware holds it; empty for a name the registry cannot resolve.
func (a *Authorizer) AllowedByName(personaName, toolName, connectionName string) string {
	p, ok := a.registry.Get(personaName)
	if !ok {
		return ""
	}
	return a.AllowedBy(p, toolName, connectionName)
}

// AllowedBy names the persona that allows a call for a person holding
// several (#2882), or the persona itself; empty when none does.
func (a *Authorizer) AllowedBy(p *Persona, toolName, connectionName string) string {
	for _, m := range p.Held() {
		if a.filter.IsAllowed(m, toolName) && a.filter.IsConnectionAllowed(m, connectionName) {
			return m.Name
		}
	}
	return ""
}

// IsConnectionAuthorized authorizes a connection, with no tool, for the user
// with the given roles: what a script run's statement on an application
// database is checked against (#2428), since it reaches the connection through
// the script host rather than a tool. Returns the resolved persona name and a
// reason on denial.
func (a *Authorizer) IsConnectionAuthorized(ctx context.Context, roles []string, connectionName string) (allowed bool, personaName, reason string) {
	per, err := a.roleMapper.MapToPersona(ctx, roles)
	if err != nil {
		return false, "", "failed to determine persona"
	}
	if per != nil {
		personaName = per.Name
	}
	if !a.filter.IsConnectionAllowed(per, connectionName) {
		return false, personaName, "connection " + connectionName + " not allowed for persona: " + personaName
	}
	return true, personaName, ""
}

// IsAPIRouteAllowed authorizes the query's method and path on its HTTP
// API gateway connection for the user with the given roles. Layered on
// top of IsAuthorized: the caller (the api gateway toolkit) is
// expected to have already passed the tool/connection-level gate via
// the standard MCP middleware, and this method adds per-route
// granularity. Returns the resolved persona name (for audit) and a
// reason on denial, which leaves out the path's query: that may hold a secret.
func (a *Authorizer) IsAPIRouteAllowed(ctx context.Context, roles []string, q RouteQuery) (allowed bool, personaName, reason string) {
	per, err := a.roleMapper.MapToPersona(ctx, roles)
	if err != nil {
		return false, "", "failed to determine persona"
	}
	if per != nil {
		personaName = per.Name
	}
	if !a.filter.IsAPIRouteAllowed(per, q) {
		return false, personaName, "persona " + personaName + " disallows " + q.Method + " " + pathtemplate.ReadAddress(q.Path).Path + " on connection " + q.Connection
	}
	return true, personaName, ""
}

// Verify interface compliance.
var _ middleware.Authorizer = (*Authorizer)(nil)

// ValidPattern reports whether a pattern can fit a name at all: one that is
// not well formed fits none, and a rule with it does nothing.
func ValidPattern(pattern string) bool {
	_, err := filepath.Match(pattern, "")
	return err == nil
}
