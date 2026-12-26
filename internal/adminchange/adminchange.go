// Package adminchange is what every change an administrator makes leaves
// behind: an entry in the audit log, refused or made, and for a few minutes
// what is needed to take it back.
package adminchange

import (
	"context"
	"log/slog"
	"maps"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Trail keeps what changes leave behind.
type Trail struct {
	// Audit is nil when the platform keeps no audit log.
	Audit middleware.AuditLogger
	Steps *undo.Steps
	// DB holds the steps.
	DB undo.Execer
}

// Record writes the audit entry of a change made by by. params never hold a
// secret: they are stored as they are.
func (t Trail) Record(ctx context.Context, by, tool string, params map[string]any, changeErr error) {
	undo.Recorded(ctx)
	if t.Audit == nil {
		return
	}
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: tool, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: changeErr == nil, UserID: by, UserEmail: by, Parameters: maps.Clone(params),
	}
	if changeErr != nil {
		ev.ErrorMessage = changeErr.Error()
	}
	if err := t.Audit.Log(ctx, ev); err != nil {
		slog.WarnContext(ctx, "recording an administrator's change failed", "tool", tool, "error", logsan.SanitizeForLog(err.Error()))
	}
}

// Undone writes the audit entry of a change that somebody took back, or was
// refused. who is their id and persona. What a restore records itself is not
// recorded again.
func (t Trail) Undone(who func(ctx context.Context) (id, persona string)) undo.Record {
	return func(ctx context.Context, u undo.Taken) {
		if t.Audit == nil {
			return
		}
		id, persona := who(ctx)
		ev := middleware.AuditEvent{
			ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: "undo", ToolkitKind: "portal",
			Source: "portal", Transport: "http", Authorized: true, Success: u.Err == nil,
			UserID: id, UserEmail: u.By, Persona: persona, Parameters: map[string]any{"kind": u.Kind, "subject": u.Subject},
		}
		if u.Admin {
			ev.Source, ev.ToolkitKind, ev.EventKind = middleware.SourceAdmin, middleware.SourceAdmin, string(audit.EventTypeAdmin)
		}
		if u.Left > 0 {
			ev.Parameters["not_restored"] = u.Left
		}
		if u.Err != nil {
			ev.ErrorMessage = u.Err.Error()
		}
		if err := t.Audit.Log(ctx, ev); err != nil {
			slog.WarnContext(ctx, "recording an undo failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// Undo keeps how to take a change back. The change stands without it, so one
// that cannot be kept is logged and nothing is offered.
func (t Trail) Undo(ctx context.Context, step undo.Step) *undo.Ticket {
	ticket, err := t.Steps.Keep(ctx, t.DB, step)
	if err != nil {
		slog.WarnContext(ctx, "keeping how to undo a change failed", "kind", step.Kind, "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return ticket
}
