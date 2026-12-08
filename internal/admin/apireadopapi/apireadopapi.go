// Package apireadopapi is the admin REST surface for the operations of an api
// connection marked as only reading (#2921). Administrators only; every change
// is audited.
package apireadopapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	route   = "/api/v1/admin/connection-instances/api/{name}/read-operations"
	maxBody = 8 << 10
)

// The tool names a change is audited under.
const (
	toolAdd    = "api_read_operation_add"
	toolRemove = "api_read_operation_remove"
)

// Marks is the stored marks (*apireadop.Store).
type Marks interface {
	List(ctx context.Context, connection string) ([]apireadop.Operation, error)
	Add(ctx context.Context, connection, method, path, by string) error
	Remove(ctx context.Context, connection, method, path string) (bool, error)
}

// Config is what the routes read and write. Mutable false registers the read
// alone.
type Config struct {
	Marks   Marks
	Author  func(*http.Request) string
	Audit   middleware.AuditLogger
	Mutable bool
}

// Listing is a connection's marked operations.
type Listing struct {
	Operations []apireadop.Operation `json:"operations"`
}

// Mark names an operation to mark.
type Mark struct {
	Method string `json:"method" example:"POST"`
	Path   string `json:"path" example:"/reports/search"`
}

type handler struct{ cfg Config }

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Marks == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+route, wrap(http.HandlerFunc(h.list)))
	if cfg.Mutable {
		mux.Handle("POST "+route, wrap(http.HandlerFunc(h.add)))
		mux.Handle("DELETE "+route, wrap(http.HandlerFunc(h.remove)))
	}
}

// list handles GET /api/v1/admin/connection-instances/api/{name}/read-operations.
//
// @Summary      List the operations of an API connection that only read
// @Description  Returns the operations an administrator marked as only reading. A script's draft run makes these without allow_writes.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Connection name"
// @Success      200  {object}  Listing
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/api/{name}/read-operations [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, http.StatusOK)
}

// add handles POST /api/v1/admin/connection-instances/api/{name}/read-operations.
//
// @Summary      Mark an operation of an API connection as only reading
// @Description  A script's draft run makes a marked operation without allow_writes. Mark only an operation that changes nothing. path is the operation's path, with {placeholders} where the API has them.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string  true  "Connection name"
// @Param        body  body  Mark    true  "The operation"
// @Success      201  {object}  Listing
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/api/{name}/read-operations [post]
func (h *handler) add(w http.ResponseWriter, r *http.Request) {
	var in Mark
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "send the operation's method and path")
		return
	}
	method, path, err := apireadop.Clean(in.Method, in.Path)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := r.PathValue(pathName)
	err = h.cfg.Marks.Add(r.Context(), name, method, path, h.author(r))
	h.record(r, toolAdd, method, path, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.answer(w, r, http.StatusCreated)
}

// remove handles DELETE /api/v1/admin/connection-instances/api/{name}/read-operations.
//
// @Summary      Take the only-reads mark off an operation of an API connection
// @Tags         Connections
// @Produce      json
// @Param        name    path   string  true  "Connection name"
// @Param        method  query  string  true  "The operation's method"
// @Param        path    query  string  true  "The operation's path, as it is listed"
// @Success      200  {object}  Listing
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/api/{name}/read-operations [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	method, path := r.URL.Query().Get("method"), r.URL.Query().Get("path")
	removed, err := h.cfg.Marks.Remove(r.Context(), r.PathValue(pathName), method, path)
	if err == nil && !removed {
		httpjson.WriteError(w, http.StatusNotFound, "no such operation is marked on this connection")
		return
	}
	h.record(r, toolRemove, method, path, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.answer(w, r, http.StatusOK)
}

func (h *handler) answer(w http.ResponseWriter, r *http.Request, status int) {
	ops, err := h.cfg.Marks.List(r.Context(), r.PathValue(pathName))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, status, Listing{Operations: ops})
}

// pathName is the route's connection.
const pathName = "name"

func (*handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.Failed(r, "connections: the operations that only read", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "the operations could not be read or changed")
}

func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r)
}

func (h *handler) record(r *http.Request, tool, method, path string, opErr error) {
	if h.cfg.Audit == nil {
		return
	}
	actor, name := h.author(r), r.PathValue(pathName)
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: tool, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin), Connection: name,
		Authorized: true, Success: opErr == nil, UserID: actor, UserEmail: actor,
		Parameters: map[string]any{"connection": name, "method": method, "path": path},
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := h.cfg.Audit.Log(r.Context(), ev); err != nil {
		slog.WarnContext(r.Context(), "connections: audit failed", "tool", tool, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
	}
}
