package connscope

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// TestCatalogReach holds a tool call and a portal request to the persona each
// is made under, and lets everything through for an administrator, for the
// platform's own work and where there are no personas.
func TestCatalogReach(t *testing.T) {
	const reached, other = "mcp:dataset:(trino,warehouse-a,a.b.c)", "mcp:dataset:(trino,payroll,a.b.c)"
	personas := registryWith(t)
	none := func() []registry.Toolkit { return nil }
	reach := CatalogReach(func() *persona.Registry { return personas }, none, "admin")

	tool := func(pc middleware.PlatformContext) context.Context {
		return middleware.WithPlatformContext(context.Background(), &pc)
	}
	portal := func(role string) context.Context {
		return access.ContextWithUser(context.Background(), &access.User{UserID: "u", Roles: []string{role}})
	}
	for name, ctx := range map[string]context.Context{"tool": tool(middleware.PlatformContext{PersonaName: "analyst"}), "portal": portal("analyst")} {
		assert.True(t, reach(ctx, reached), name)
		assert.False(t, reach(ctx, other), name)
		assert.True(t, reach(ctx, "mcp:tag:pii"), name)
	}
	assert.True(t, reach(tool(middleware.PlatformContext{PersonaName: "analyst", IsAdmin: true}), other))
	assert.True(t, reach(portal("admin"), other))
	assert.False(t, reach(portal("nobody"), reached), "roles that resolve to no persona reach nothing")
	assert.True(t, reach(context.Background(), other), "the platform's own work")
	assert.True(t, CatalogReach(func() *persona.Registry { return nil }, none, "")(portal("nobody"), other))
}

// TestLiveToolkits reads the registry at each call, which is how a provider
// built before there is one sees the toolkits registered later.
func TestLiveToolkits(t *testing.T) {
	var reg *registry.Registry
	list := LiveToolkits(func() *registry.Registry { return reg })
	assert.Empty(t, list())
	reg = registry.NewRegistry()
	assert.Empty(t, list())
	kit, err := knowledgekit.New("platform", nil)
	assert.NoError(t, err)
	assert.NoError(t, reg.Register(kit))
	assert.Len(t, list(), 1)
}
