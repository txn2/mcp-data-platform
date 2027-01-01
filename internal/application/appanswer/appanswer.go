// Package appanswer answers an application request that failed: the status of
// every error the application service and its stores return, in one place for
// the routes that share them.
package appanswer

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Error writes err: what changed since the caller looked (#3584), or the
// status and the words of any other.
func Error(w http.ResponseWriter, err error) {
	if basedon.Write(w, err) {
		return
	}
	code, msg := Status(err), err.Error()
	if code == http.StatusInternalServerError {
		slog.Warn("application request failed", "error", logsan.SanitizeForLog(msg))
	}
	if _, left := errors.AsType[*application.SiteLeftError](err); left {
		httpjson.WriteErrorCode(w, code, application.SiteNotMoved, msg)
		return
	}
	httpjson.WriteError(w, code, msg)
}

// Status is the HTTP status an error answers with.
func Status(err error) int {
	var refused *application.RefusedError
	switch {
	case errors.Is(err, application.ErrNotFound), errors.Is(err, application.ErrNoRelease), errors.Is(err, application.ErrNoPart):
		return http.StatusNotFound
	case errors.Is(err, application.ErrNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, application.ErrNameTaken), errors.Is(err, application.ErrSchemaHeld),
		errors.Is(err, application.ErrPartTaken), errors.Is(err, application.ErrStale),
		errors.Is(err, application.ErrMoving), errors.Is(err, application.ErrMoveLost),
		errors.Is(err, application.ErrApprovalRequired):
		return http.StatusConflict
	case errors.As(err, &refused):
		return http.StatusUnprocessableEntity
	}
	if _, waits := errors.AsType[*apprename.WaitingError](err); waits {
		return http.StatusConflict
	}
	if postgreskit.MigrationFailureOf(err) != nil {
		return http.StatusUnprocessableEntity
	}
	if out, ok := errors.AsType[*postgreskit.RefusedError](err); ok && out.Code == postgreskit.CodeOutsideSchema {
		return http.StatusUnprocessableEntity
	}
	return identity(err)
}

// identity is the status an identity provider error answers with.
func identity(err error) int {
	var refused *appidentity.RefusedError
	switch {
	case errors.Is(err, appidentity.ErrNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, appidentity.ErrNotFound):
		return http.StatusNotFound
	case errors.As(err, &refused):
		return http.StatusUnprocessableEntity
	}
	if _, ok := errors.AsType[*approval.RefusedError](err); ok {
		return http.StatusUnprocessableEntity
	}
	return http.StatusInternalServerError
}
