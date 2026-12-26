package admin

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/admin/enrichapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

const (
	pathKeyName = "name"
	pathKeyID   = "id"
)

// EnrichmentStore holds the enrichment rules.
type EnrichmentStore = enrichment.Store

// registerEnrichmentRoutes registers the enrichment rule routes, implemented
// in the enrichapi subpackage. Without a rule store (no database), or where
// the configuration is a file, they stay off.
func (h *Handler) registerEnrichmentRoutes() {
	if h.deps.EnrichmentStore == nil || !h.isMutable() {
		return
	}
	cfg := enrichapi.Config{Rules: h.deps.EnrichmentStore, Tools: h.gatewayTools, Decode: decodeStrict, Author: authorEmailOrID, Trail: adminchange.Trail{Audit: h.deps.AuditLogger}}
	if h.deps.EnrichmentEngine != nil {
		cfg.Sources = h.deps.EnrichmentEngine.Sources()
	}
	enrichapi.Register(h.mux, cfg)
}

// gatewayTools names the tools of an MCP server connection.
func (h *Handler) gatewayTools(connection string) (tools []string, live bool) {
	if h.deps.ToolkitRegistry == nil {
		return nil, false
	}
	for _, tk := range h.deps.ToolkitRegistry.All() {
		if gw, ok := tk.(*gatewaykit.Toolkit); ok && gw.HasConnection(connection) {
			return gw.ToolsOf(connection)
		}
	}
	return nil, false
}

// authorEmailOrID returns the current user's email or user id, whichever is
// populated, for audit attribution on writes.
func authorEmailOrID(ctx context.Context) string {
	u := GetUser(ctx)
	if u == nil {
		return ""
	}
	if u.Email != "" {
		return u.Email
	}
	return u.UserID
}
