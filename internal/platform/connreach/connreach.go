// Package connreach answers, in the deployment's own terms, which connections
// one caller's authority reaches.
//
// It is the enumeration a picker is filled from and the enumeration an automatic
// approval is checked against, and it is one implementation because those two
// have to agree: a form offering a connection the run then refuses, or an
// approval refusing a connection the picker offered, are the same defect read
// from opposite ends.
//
// The persona predicate is connscope's, which delegates to the same
// persona.ToolFilter rule the authorizer applies to a tool call, so nothing here
// re-derives what a persona may reach.
package connreach

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/platform/connscope"
	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// Connection is one connection a caller reaches: the value a call binds, and
// what a person needs to pick it by.
type Connection struct {
	// Name is the name a persona's rules match and a tool call's connection
	// argument carries — not always the name the enumeration leads with, since a
	// single-connection toolkit's entry carries its INSTANCE name.
	Name        string
	Kind        string
	Description string
	// ReadOnly says that the connection refuses to change anything. It is
	// false too for a kind that knows no such setting.
	ReadOnly bool
}

// Deps are the live registries a listing reads. They are held rather than
// snapshotted, so a connection added or a persona edited through the admin API
// takes effect on the next call.
type Deps struct {
	// Toolkits is the live toolkit registry. Nil yields a nil Lister, which
	// answers nothing rather than answering "reaches no connection".
	Toolkits *registry.Registry
	// Personas resolves a persona's connection rules. Nil denies every named
	// connection, matching the fail-closed action path.
	Personas *persona.Registry
	// Stored is the connection store, which is what says a connection exists:
	// a picker filled from this process alone offers a different set depending
	// on which replica rendered it (#1757). Nil lists what this process serves.
	Stored connview.StoreLister
}

// Lister enumerates connections for one caller at a time.
type Lister struct {
	toolkits *registry.Registry
	personas *persona.Registry
	scope    *connscope.Scope
	stored   connview.StoreLister
}

// New builds a Lister, or nil when there is no toolkit registry to read.
//
// Nil is meaningful: a deployment that cannot enumerate its connections should
// serve no set at all rather than an empty one, which a form renders as "this
// reaches nothing" and an approval would read as a refusal.
func New(deps Deps) *Lister {
	if deps.Toolkits == nil {
		return nil
	}
	return &Lister{
		toolkits: deps.Toolkits,
		personas: deps.Personas,
		scope:    connscope.New(connscope.Deps{Registry: deps.Personas}),
		stored:   deps.Stored,
	}
}

// ForRoles lists what somebody with roles reaches: every connection for an
// administrator, none for roles no persona has.
func (l *Lister) ForRoles(ctx context.Context, roles []string, adminPersona string) []Connection {
	if l == nil || l.personas == nil {
		return nil
	}
	if l.personas.AdminRule(adminPersona)(roles) {
		return l.ForPersona(ctx, "", true)
	}
	found, ok := l.personas.GetForRoles(roles)
	if !ok {
		return nil
	}
	return l.ForPersona(ctx, found.Name, false)
}

// ForPersona lists what one resolved persona reaches. unrestricted lifts the
// persona boundary for an administrator, whose reach is unrestricted by design.
func (l *Lister) ForPersona(ctx context.Context, personaName string, unrestricted bool) []Connection {
	if l == nil {
		return nil
	}
	var permit connview.Permit
	if !unrestricted {
		permit = func(_, name string) bool { return l.scope.AllowConnection(personaName, name) }
	}
	// The knowledge-page enrichment is deliberately not asked for: a picker needs
	// a name and a sentence, and one reverse lookup per connection is a cost the
	// list_connections tool pays for a different purpose.
	out := connview.Build(ctx, l.toolkits.All(), connview.Deps{Permit: permit, Stored: l.stored})
	conns := make([]Connection, 0, len(out.Connections))
	for _, c := range out.Connections {
		conns = append(conns, Connection{Name: value(c), Kind: c.Kind, Description: c.Description, ReadOnly: c.ReadOnly != nil && *c.ReadOnly})
	}
	// A picker lists what it is given in order, so the order is a person's:
	// by name, whatever order the toolkits were registered in (#2389).
	slices.SortStableFunc(conns, func(a, b Connection) int { return namesort.Compare(a.Name, b.Name) })
	return conns
}

// value is the name a call actually binds, which is not always the name the
// enumeration leads with: a single-connection toolkit's entry carries its
// INSTANCE name in Name and its connection name in Connection, and the
// connection name is what a persona's rules match and what a script's grant
// lists. Offering the instance name would produce a picker whose every value the
// run then refuses.
func value(entry connview.Entry) string {
	if entry.Connection != "" {
		return entry.Connection
	}
	return entry.Name
}
