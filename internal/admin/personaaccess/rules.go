package personaaccess

import (
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Rules is what each rule of the persona does today, each list in the order
// the persona has them.
type Rules struct {
	AllowTools       []RuleUse `json:"allow_tools"`
	DenyTools        []RuleUse `json:"deny_tools"`
	AllowConnections []RuleUse `json:"allow_connections"`
	DenyConnections  []RuleUse `json:"deny_connections"`
	APIRoutes        []RuleUse `json:"api_routes"`
}

// RuleUse is what one rule fits and what it adds. A rule that fits something
// and decides nothing has no effect: a rule that denies, or CoveredBy, decides.
type RuleUse struct {
	Pattern string `json:"pattern,omitempty" example:"trino_*"`
	// Fits are the names the rule fits, at most the first 5; Count is how
	// many there are.
	Fits    []string `json:"fits"`
	Count   int      `json:"count" example:"8"`
	Decides int      `json:"decides" example:"6"`
	// CoveredBy is a wider pattern of the same list.
	CoveredBy string `json:"covered_by,omitempty" example:"trino_*"`
	// SingleCalls counts the operations an API rule fits by naming one call
	// of them, such as /orders/10482 for /orders/{id}.
	SingleCalls int `json:"single_calls,omitempty"`
	// Connections counts the connections the persona reaches that an API
	// rule is about.
	Connections int `json:"connections,omitempty"`
}

const fitsShown = 5

func (u *RuleUse) fit(name string) {
	u.Count++
	if len(u.Fits) < fitsShown {
		u.Fits = append(u.Fits, name)
	}
}

// evaluateRules asks the function that decides a call about each rule alone,
// and about all of them together.
func evaluateRules(f *persona.ToolFilter, p *persona.Persona, inv Inventory) Rules {
	tools, conns := make([]string, 0, len(inv.Tools)), make([]string, 0, len(inv.Connections))
	for _, t := range inv.Tools {
		tools = append(tools, t.Name)
	}
	for _, c := range inv.Connections {
		conns = append(conns, c.Name)
	}
	toolOf := func(name string) persona.AccessDecision { return f.WhyAllowed(p, name) }
	connOf := func(name string) persona.AccessDecision { return f.WhyConnectionAllowed(p, name) }
	return Rules{
		AllowTools:       patternUse(f, p.Tools.Allow, tools, toolOf, persona.AccessSourceAllow),
		DenyTools:        patternUse(f, p.Tools.Deny, tools, toolOf, persona.AccessSourceDeny),
		AllowConnections: patternUse(f, p.Connections.Allow, conns, connOf, persona.AccessSourceAllow),
		DenyConnections:  patternUse(f, p.Connections.Deny, conns, connOf, persona.AccessSourceDeny),
		APIRoutes:        routeUse(f, p, inv),
	}
}

func patternUse(f *persona.ToolFilter, patterns, names []string, why func(string) persona.AccessDecision, list persona.AccessSource) []RuleUse {
	out := make([]RuleUse, 0, len(patterns))
	for i, pattern := range patterns {
		use := RuleUse{Pattern: pattern, Fits: []string{}, CoveredBy: coveredBy(f, patterns, i)}
		for _, name := range names {
			if !fits(f, pattern, name) {
				continue
			}
			use.fit(name)
			if why(name).Source == list {
				use.Decides++
			}
		}
		out = append(out, use)
	}
	return out
}

// fits reports whether a pattern fits a name, by the rule that decides a call.
func fits(f *persona.ToolFilter, pattern, name string) bool {
	return f.IsAllowed(&persona.Persona{Tools: persona.ToolRules{Allow: []string{pattern}}}, name)
}

// coveredBy is a pattern of the list that fits every name pattern i fits, now
// and later. Only patterns made of * are compared: one * stands for another.
func coveredBy(f *persona.ToolFilter, patterns []string, i int) string {
	if strings.ContainsAny(patterns[i], `?[\`) {
		return ""
	}
	for j, wide := range patterns {
		if j == i || !strings.Contains(wide, "*") || !fits(f, wide, patterns[i]) {
			continue
		}
		if !fits(f, patterns[i], wide) || j < i {
			return wide
		}
	}
	return ""
}

func routeUse(f *persona.ToolFilter, p *persona.Persona, inv Inventory) []RuleUse {
	out := make([]RuleUse, 0, len(p.APIRoutes))
	reached := map[string]bool{}
	for _, c := range inv.Connections {
		reached[c.Name] = !p.External && f.IsConnectionAllowed(p, c.Name)
	}
	decided := make([]int, len(p.APIRoutes))
	for _, op := range inv.Operations {
		if d := f.WhyAPIRouteAllowed(p, op.query()); d.MatchedRule != nil && reached[op.Connection] {
			decided[ruleIndex(p.APIRoutes, *d.MatchedRule)]++
		}
	}
	for i, rule := range p.APIRoutes {
		use := oneRoute(f, rule, inv, reached)
		use.Decides = decided[i]
		out = append(out, use)
	}
	return out
}

// oneRoute is what one API rule is about, on the connections that are reached.
func oneRoute(f *persona.ToolFilter, rule persona.APIRouteRule, inv Inventory, reached map[string]bool) RuleUse {
	use := RuleUse{Fits: []string{}}
	for _, c := range inv.Connections {
		if reached[c.Name] && (c.Kind == kindAPI || c.Kind == kindGraphQL) && fits(f, rule.Connection, c.Name) {
			use.Connections++
		}
	}
	// The rule alone, allowing: what it admits is what it fits.
	rule.Action = persona.ActionAllow
	alone := &persona.Persona{APIRoutes: []persona.APIRouteRule{rule}}
	for _, op := range inv.Operations {
		if !reached[op.Connection] {
			continue
		}
		switch {
		case f.WhyAPIRouteAllowed(alone, op.query()).Source == persona.AccessSourceAllow:
			use.fit(op.Method + " " + op.Path)
		case namesOneCall(f, rule, op):
			use.SingleCalls++
		}
	}
	return use
}

// namesOneCall reports whether a path of the rule is one call of the
// operation: a call to it is what the rule decides.
func namesOneCall(f *persona.ToolFilter, rule persona.APIRouteRule, op Operation) bool {
	for _, path := range rule.Paths {
		if strings.ContainsAny(path, "*?[{") || !pathtemplate.Match(path, op.Path) {
			continue
		}
		q := op.query()
		q.Path = path
		if f.WhyAPIRouteAllowed(&persona.Persona{APIRoutes: []persona.APIRouteRule{rule}}, q).Source == persona.AccessSourceAllow {
			return true
		}
	}
	return false
}

func (op Operation) query() persona.RouteQuery {
	return persona.RouteQuery{Connection: op.Connection, Method: op.Method, Path: op.Path, Template: op.Path}
}
