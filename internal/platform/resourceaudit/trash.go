package resourceaudit

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// toolNameCleanup is the tool_name of the daily cleanup of Trash, and
// cleanupUser who its rows are by.
const (
	toolNameCleanup = "trash_cleanup"
	cleanupUser     = "platform"
)

// Item is an asset or a collection that was in Trash.
type Item struct {
	// Kind is asset or collection.
	Kind, ID, Name, Owner string
}

// RecordItemPurge audits an asset or a collection in Trash removed for good by
// a person: asset_purge or collection_purge, with its id, name and owner.
func (r *Recorder) RecordItemPurge(ctx context.Context, item Item, by resource.Claims) {
	ev := middleware.AuditEvent{
		ToolName: item.Kind + "_purge", UserID: by.Sub, UserEmail: resource.PersonAddress(by),
		Parameters: map[string]any{item.Kind + "_id": item.ID, "name": item.Name, "owner": item.Owner},
	}
	applyPlatformContext(ctx, &ev)
	r.recordRemoval(ctx, ev)
}

// RecordCleanup audits a pass of the daily cleanup of Trash: how many items of
// each kind it removed. A pass that removed nothing writes nothing.
func (r *Recorder) RecordCleanup(ctx context.Context, removed map[string]int) {
	params := map[string]any{}
	for kind, n := range removed {
		if n > 0 {
			params[kind] = n
		}
	}
	if len(params) > 0 {
		r.recordRemoval(ctx, middleware.AuditEvent{ToolName: toolNameCleanup, UserID: cleanupUser, Parameters: params})
	}
}

func (r *Recorder) recordRemoval(ctx context.Context, ev middleware.AuditEvent) {
	if r == nil {
		return
	}
	ev.Timestamp, ev.Success, ev.Authorized, ev.EventKind = r.now(), true, true, string(audit.EventTypeResourceDelete)
	if ev.Source == "" {
		ev.Source = middleware.SourceAdmin
	}
	if err := r.logger.Log(ctx, ev); err != nil {
		slog.WarnContext(ctx, "trash audit: write failed", logKeyError, logsan.SanitizeForLog(err.Error()), "act", ev.ToolName)
	}
}
