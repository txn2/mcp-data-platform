package toolsapi

import (
	"cmp"
	"slices"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Access is whether the people of a persona may use a tool, and why.
type Access struct {
	Persona string `json:"persona" example:"analyst"`
	Name    string `json:"name" example:"Analyst"`
	May     bool   `json:"may"`
	// Rule is the rule for tools that decided, empty when none fits: then the
	// tool is not allowed.
	Rule string `json:"rule,omitempty" example:"trino_*"`
	// Forbidden is a rule that forbids the tool.
	Forbidden bool `json:"forbidden"`
	// NoConnection is a tool the persona's rule for tools allows, but whose
	// connection, or every connection it could use, the persona may not use.
	NoConnection bool `json:"no_connection"`
	// People is how many have it, missing where the server knows no people.
	People *int `json:"people,omitempty" example:"24"`
}

// access is what a call of the tool by somebody with the persona would be
// answered with, before it reaches a connection.
func access(p *persona.Persona, t *Tool, toolkit string, connections []Connection) Access {
	filter := persona.NewToolFilter(nil)
	d := filter.WhyAllowed(p, t.Name)
	out := Access{Persona: p.Name, Name: cmp.Or(p.DisplayName, p.Name), Rule: d.MatchedPattern, Forbidden: d.Source == persona.AccessSourceDeny}
	if !d.Allowed {
		return out
	}
	switch {
	case t.Connection != "":
		out.NoConnection = !filter.IsConnectionAllowed(p, t.Connection)
	case t.Chosen:
		out.NoConnection = noneOf(connections, toolkit, func(name string) bool { return filter.IsConnectionAllowed(p, name) })
	}
	out.May = !out.NoConnection
	return out
}

// noneOf reports that there are connections of a kind and none is allowed.
func noneOf(connections []Connection, kind string, allowed func(string) bool) bool {
	ofKind := func(c Connection) bool { return c.Kind == kind }
	return slices.ContainsFunc(connections, ofKind) &&
		!slices.ContainsFunc(connections, func(c Connection) bool { return ofKind(c) && allowed(c.Name) })
}
