// Package appaudit records what a person did to an application on the portal,
// as a manage_application call from there.
package appaudit

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apptool"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// sourcePortal is the audit source of a portal write.
const sourcePortal = "portal"

// Act is one thing a person did to an application, for the audit log.
type Act struct {
	Request *http.Request
	Actor   application.Actor
	Command string
	Params  map[string]any
	Err     error
}

// Record writes an act to log; nil records nothing.
func Record(log middleware.AuditLogger, a Act) {
	if log == nil {
		return
	}
	r, actor, command, params, opErr := a.Request, a.Actor, a.Command, a.Params, a.Err
	if params == nil {
		params = map[string]any{}
	}
	params["command"] = command
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: apptool.ToolName,
		Source: sourcePortal, Transport: "http", Authorized: true, Success: opErr == nil, Parameters: params,
		UserID: actor.Email, UserEmail: actor.Email,
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := log.Log(r.Context(), ev); err != nil {
		slog.Warn("application action audit failed", "command", command, "error", logsan.SanitizeForLog(err.Error()))
	}
}
