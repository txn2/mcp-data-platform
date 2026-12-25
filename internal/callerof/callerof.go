// Package callerof answers who is making a tool call, and whether they are
// among the people a setting names.
package callerof

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// AdminOr reports whether the caller is an administrator or holds one of
// personas. A call that names nobody is neither.
func AdminOr(ctx context.Context, personas []string) bool {
	if caller, ok := mcpcontext.GetCaller(ctx); ok && caller.IsAdmin {
		return true
	}
	return personaname.HoldsAny(mcpcontext.GetPersona(ctx), personas)
}

// Name is the caller as a record names them: the email address, or the user
// id of one without; empty when the call names nobody.
func Name(ctx context.Context) string {
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok {
		return ""
	}
	if caller.Email != "" {
		return caller.Email
	}
	return caller.UserID
}
