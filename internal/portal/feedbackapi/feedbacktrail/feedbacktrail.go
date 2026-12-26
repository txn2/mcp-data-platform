// Package feedbacktrail records in the audit log what people do to feedback in
// the portal: a message edited or deleted (#2514), a status changed and
// changed back (#2532).
package feedbacktrail

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	toolName     = "manage_feedback"
	sourcePortal = "portal"
	keyAction    = "action"
)

// Logger is the audit log.
type Logger interface {
	Log(ctx context.Context, ev middleware.AuditEvent) error
}

// Trail writes to the audit log; one without a log records nothing.
type Trail struct {
	Audit Logger
	// PersonaName is the persona of a person with these roles; nil names none.
	PersonaName func(roles []string) string
}

// Record records what user did as the manage_feedback call an agent would
// make. The parameters name the thread and the message, never text. A change
// an agent made through a tool call (manage_feedback, or the platform-admin
// connection) is served in process and already audited as that call, so it is
// not recorded twice.
func (t Trail) Record(r *http.Request, user *access.User, action string, params map[string]any, opErr error) {
	if t.Audit == nil || selfcall.ByTool(r.Context()) {
		return
	}
	params[keyAction] = action
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: toolName,
		Source: sourcePortal, Transport: "http", Authorized: true, Success: opErr == nil,
		UserID: user.UserID, UserEmail: user.Email, Parameters: params,
	}
	if t.PersonaName != nil {
		ev.Persona = t.PersonaName(user.Roles)
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := t.Audit.Log(r.Context(), ev); err != nil {
		slog.Warn("feedback audit failed", keyAction, action, // #nosec G706 -- structured slog call; error sanitized
			"error", logsan.SanitizeForLog(err.Error()))
	}
}
