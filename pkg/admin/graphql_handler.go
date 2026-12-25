package admin

import (
	"github.com/txn2/mcp-data-platform/internal/admin/graphqlapi"
	"github.com/txn2/mcp-data-platform/internal/admin/migrationsapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/gqluse"
	"github.com/txn2/mcp-data-platform/internal/platform/graphqlstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// registerGraphQLRoutes mounts the GraphQL connection schema surface,
// implemented in the graphqlapi subpackage: reading the schema state,
// re-reading it from the endpoint, and accepting one an operator
// supplies for an endpoint that disables introspection.
func (h *Handler) registerGraphQLRoutes() {
	cfg := graphqlapi.Config{
		Toolkits: h.liveToolkits,
		// The schema of a connection from the configuration file is kept in
		// the database too, so that it can be read again there (#3465).
		Mutable:      h.isMutable() || h.deps.PlatformDB != nil,
		SchemaStored: h.publishSchemaReload,
		Uses:         gqluse.Reader{DB: h.deps.PlatformDB}.Of,
		Author:       authorEmailOrID,
		Trail:        adminchange.Trail{Audit: h.deps.AuditLogger},
	}
	if h.deps.PlatformDB != nil {
		cfg.Uploads = graphqlstore.New(h.deps.PlatformDB)
	}
	graphqlapi.Register(h.mux, cfg)
}

// registerMigrationRoutes mounts an application database's migrations
// (#2404), implemented in the migrationsapi subpackage: the portal's
// connection page reads them and plans the pending ones.
func (h *Handler) registerMigrationRoutes() {
	migrationsapi.Register(h.mux, migrationsapi.Config{Toolkits: h.liveToolkits, CatchUp: h.deps.ConnectionCatchUp})
}

// publishSchemaReload announces a replaced stored schema to peer replicas,
// which install it from the store (#1676). Nil-safe on a deployment with no
// reload bus.
func (h *Handler) publishSchemaReload(kind, name string) {
	if h.deps.ReloadNotifier != nil {
		h.deps.ReloadNotifier.PublishConnectionReload(kind, name, platform.ReloadSchema)
	}
}

// liveToolkits returns the registered toolkits, or nil when no registry
// was wired. The seam takes a function rather than a snapshot so a
// connection added after startup is reachable without a restart.
func (h *Handler) liveToolkits() []registry.Toolkit {
	if h.deps.ToolkitRegistry == nil {
		return nil
	}
	return h.deps.ToolkitRegistry.All()
}
