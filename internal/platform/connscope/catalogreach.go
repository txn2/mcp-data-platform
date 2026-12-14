package connscope

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// CatalogReach is the connection boundary catalog reads and apply_knowledge's
// catalog writes respect: the persona the call is authorized under must reach
// the connection a dataset or column reference names, the rule the portal's
// catalog routes apply to their caller. A portal request has no platform
// context and is held to the persona its user's roles resolve to. An
// administrator, the platform's own work, which no caller makes, and a
// reference naming no connection pass.
//
// The registries are read at each call: the semantic provider is built before
// they are filled, and a persona or connection changed through the admin API
// applies to the next one. With no persona registry there is no boundary.
func CatalogReach(personas func() *persona.Registry, toolkits func() []registry.Toolkit, adminPersona string) func(ctx context.Context, reference string) bool {
	return func(ctx context.Context, reference string) bool {
		reg := personas()
		if reg == nil {
			return true
		}
		name, unrestricted := catalogCaller(ctx, reg, adminPersona)
		if unrestricted {
			return true
		}
		names := RefConnections(toolkits(), reference)
		if len(names) == 0 {
			return true
		}
		scope := New(Deps{Registry: reg})
		return slices.ContainsFunc(names, func(n string) bool { return scope.AllowConnection(name, n) })
	}
}

// catalogCaller is the persona the caller on ctx is held to: a tool call's, or
// a portal request's. unrestricted is an administrator, or no caller at all.
func catalogCaller(ctx context.Context, reg *persona.Registry, adminPersona string) (personaName string, unrestricted bool) {
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		return pc.PersonaName, pc.IsAdmin
	}
	u := access.GetUser(ctx)
	if u == nil || reg.AdminRule(adminPersona)(u.Roles) {
		return "", true
	}
	held, ok := reg.GetForRoles(u.Roles)
	if !ok {
		return "", false // resolves to nothing: no connection is allowed
	}
	return held.Name, false
}

// LiveToolkits lists the toolkits of the registry reg answers, read at each
// call, none while there is no registry.
func LiveToolkits(reg func() *registry.Registry) func() []registry.Toolkit {
	return func() []registry.Toolkit {
		if r := reg(); r != nil {
			return r.All()
		}
		return nil
	}
}
