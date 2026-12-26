package sources

import (
	"context"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

// Caller is the person a tool call belongs to, as an enrichment rule sees them.
func Caller(ctx context.Context) enrichment.UserSnapshot {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return enrichment.UserSnapshot{}
	}
	return enrichment.UserSnapshot{ID: pc.UserID, Email: pc.UserEmail}
}
