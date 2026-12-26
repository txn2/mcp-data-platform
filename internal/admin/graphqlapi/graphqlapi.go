// Package graphqlapi serves the admin surface for a GraphQL connection's
// schema: reading what the platform holds, re-reading it from the
// endpoint, and — for an endpoint that disables introspection —
// accepting one an operator supplies.
//
// It is a decomposition seam of pkg/admin, which sits near its package
// size budget; the parent mounts it on the admin mux and hands it the
// live toolkit registry.
package graphqlapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// maxSchemaUploadBytes bounds an uploaded schema. The largest published
// GraphQL schemas are a few megabytes of SDL and rather more as an
// introspection result; 16 MiB is past both without letting an upload
// become a memory exhaustion.
const maxSchemaUploadBytes = 16 << 20

// pathKeyName is the {name} path placeholder on these routes.
const pathKeyName = "name"

// Config carries what the routes need from the parent.
type Config struct {
	// Toolkits enumerates the live toolkits, so a connection added
	// through the admin API after startup is reachable here without a
	// restart. nil disables every route in this package.
	Toolkits func() []registry.Toolkit
	// Mutable reports a portal with a database, which keeps the schema. False
	// leaves out the route that reads it again: there is nowhere to put it.
	Mutable bool
	// SchemaStored is told the connection kind and name whose stored
	// schema state this replica just changed, by an upload, a re-read, or
	// a re-read the endpoint refused beside a stored schema, so the parent
	// can announce it to peer replicas. Nil announces nothing.
	SchemaStored func(kind, name string)
	// Uses is what uses operations of a connection here, by the operation's
	// id; nil names nothing.
	Uses func(ctx context.Context, connection string, ops []gqlschema.Operation) (map[string][]apichange.Caller, error)
	// Uploads keeps who uploaded a schema; nil on a portal without a database.
	Uploads interface {
		UploadedBy(ctx context.Context, connection string) (string, error)
		SetUploadedBy(ctx context.Context, connection, hash, by string) error
	}
	// Author names the administrator who asks, and Trail records what they
	// change.
	Author func(context.Context) string
	Trail  adminchange.Trail
}

const (
	noConnection = "This connection does not exist any more."
	toolSchema   = "graphql_schema_change"
)

// handler binds the routes to their dependencies.
type handler struct {
	cfg Config
}

// Register mounts the schema routes on the admin mux.
func Register(mux *http.ServeMux, cfg Config) {
	if cfg.Toolkits == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.HandleFunc("GET /api/v1/admin/connection-instances/graphql/{name}/schema", h.getSchema)
	mux.HandleFunc("GET /api/v1/admin/connection-instances/graphql/{name}/used-by", h.usedBy)
	mux.HandleFunc("POST /api/v1/admin/connection-instances/graphql/{name}/schema/check", h.checkSchema)
	if cfg.Mutable {
		mux.HandleFunc("POST /api/v1/admin/connection-instances/graphql/{name}/refresh-schema", h.refreshSchema)
	}
}

// getSchema handles GET /api/v1/admin/connection-instances/graphql/{name}/schema.
//
// @Summary      Read a GraphQL connection's schema state
// @Description  Reports which schema version the platform holds for this connection, where it came from, when it was read, how many operations it exposes, who uploaded it, how many operations read and change data, and, when the last read failed, why.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "GraphQL connection name"
// @Success      200  {object}  SchemaView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/graphql/{name}/schema [get]
func (h *handler) getSchema(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	tk := h.toolkitFor(r.Context(), name)
	if tk == nil {
		httpjson.WriteError(w, http.StatusNotFound, "no graphql connection named "+name)
		return
	}
	info, err := tk.CurrentSchemaInfo(r.Context(), name)
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, h.view(r.Context(), tk, info))
}

// refreshSchema handles POST /api/v1/admin/connection-instances/graphql/{name}/refresh-schema.
//
// One route serves both ways a schema arrives, because they are one
// operator action — "make the platform's schema current" — reached from
// one button. An empty body re-reads the endpoint by introspection; a
// body is taken as the schema itself, in SDL or as an introspection
// result, which is the path for an endpoint that disables
// introspection.
//
// @Summary      Re-read or supply a GraphQL connection's schema
// @Description  With an empty body, reads the connection's schema from its endpoint by introspection. With a body, takes the body as the schema: SDL, or a saved introspection result in either the full GraphQL response shape or the __schema object alone. Either way the schema is stored, the operation index is rebuilt on every replica, and the response reports the new state. A re-read the endpoint refuses is state too: the schema the connection holds stays in place, the refusal is recorded beside it on every replica, and the response is the same 200 with `error` filled. A body that does not parse is the caller's input and answers 400. difference says what the new schema changed and what uses it here (#3465).
// @Tags         Connections
// @Accept       plain
// @Produce      json
// @Param        name  path   string  true   "GraphQL connection name"
// @Param        held  query  string  false  "Hash of the schema an upload was compared with: another one in use meanwhile answers 409"
// @Success      200  {object}  SchemaView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/graphql/{name}/refresh-schema [post]
func (h *handler) refreshSchema(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	tk, payload, ok := h.upload(w, r)
	if !ok {
		return
	}
	held, ok := h.before(w, r, tk, payload)
	if !ok {
		return
	}
	applyErr := h.apply(r.Context(), tk, name, payload)
	h.record(r, name, payload, applyErr)
	if applyErr != nil && !isReread(payload) {
		httpjson.WriteError(w, http.StatusBadRequest, uploadRefusal(payload, applyErr))
		return
	}
	// A connection removed while the request ran answers 404 here.
	info, err := tk.SchemaInfo(name)
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	h.uploaded(r, name, info, payload)
	// A refused re-read changed the stored state only when there was a
	// stored schema to record the refusal beside; a connection holding
	// none has nothing a peer could load.
	if h.cfg.SchemaStored != nil && (applyErr == nil || info.Hash != "") {
		h.cfg.SchemaStored(graphqlkit.Kind, name)
	}
	out := h.view(r.Context(), tk, info)
	if applyErr == nil {
		h.compare(r.Context(), tk, name, held, &out)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// before is the schema the connection holds, having answered an upload that
// was compared with another one.
func (h *handler) before(w http.ResponseWriter, r *http.Request, tk *graphqlkit.Toolkit, payload []byte) (gqlschema.Snapshot, bool) {
	held, err := tk.Held(r.Context(), r.PathValue(pathKeyName))
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, noConnection)
		return held, false
	}
	return held, !h.replaced(w, r, held, payload)
}

// compare says what the schema in use now changed against the one held before.
func (h *handler) compare(ctx context.Context, tk *graphqlkit.Toolkit, name string, held gqlschema.Snapshot, out *SchemaView) {
	if now, err := tk.Held(ctx, name); err == nil {
		out.Difference = h.difference(ctx, name, held, now)
	}
}

// upload reads the connection and the body of a request that brings a schema,
// having answered a request without either.
func (h *handler) upload(w http.ResponseWriter, r *http.Request) (tk *graphqlkit.Toolkit, payload []byte, ok bool) {
	name := r.PathValue(pathKeyName)
	if tk = h.toolkitFor(r.Context(), name); tk == nil {
		httpjson.WriteError(w, http.StatusNotFound, "no graphql connection named "+name)
		return nil, nil, false
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSchemaUploadBytes))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, "The schema is larger than 16 MB.")
		return nil, nil, false
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The schema did not arrive whole. Send it again.")
		return nil, nil, false
	}
	return tk, payload, true
}

// replaced answers an upload that was compared with a schema the connection
// does not use any more.
func (h *handler) replaced(w http.ResponseWriter, r *http.Request, held gqlschema.Snapshot, payload []byte) bool {
	based := r.URL.Query().Get("held")
	if based == "" || isReread(payload) || (held.Schema != nil && held.Schema.Hash() == based) {
		return false
	}
	who := "Somebody"
	if h.cfg.Uploads != nil {
		if by, err := h.cfg.Uploads.UploadedBy(r.Context(), r.PathValue(pathKeyName)); err == nil && by != "" {
			who = by
		}
	}
	httpjson.WriteError(w, http.StatusConflict, who+" changed the schema meanwhile. Check yours again to compare it with that one.")
	return true
}

func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r.Context())
}

func (h *handler) record(r *http.Request, name string, payload []byte, err error) {
	how := "read"
	if !isReread(payload) {
		how = "upload"
	}
	h.cfg.Trail.Record(r.Context(), h.author(r), toolSchema, map[string]any{"connection": name, "how": how}, err)
}

// uploaded keeps who uploaded the schema now in use.
func (h *handler) uploaded(r *http.Request, name string, info graphqlkit.SchemaInfo, payload []byte) {
	if h.cfg.Uploads == nil || isReread(payload) {
		return
	}
	if err := h.cfg.Uploads.SetUploadedBy(r.Context(), name, info.Hash, h.author(r)); err != nil {
		slog.WarnContext(r.Context(), "graphql: recording who uploaded a schema failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// uploadRefusal says what is wrong with an uploaded schema. A description of a
// REST API is the mistake it names itself.
func uploadRefusal(payload []byte, err error) string {
	head := strings.ToLower(string(payload[:min(len(payload), headRead)]))
	if strings.Contains(head, "openapi") || strings.Contains(head, "swagger") {
		return "This is a description of a REST API (OpenAPI), not a GraphQL schema. Add it to an API catalog instead."
	}
	return err.Error()
}

// headRead is how much of a file says what it is.
const headRead = 512

// apply installs the schema: from the body when there is one, from the
// endpoint when there is not.
func (*handler) apply(ctx context.Context, tk *graphqlkit.Toolkit, name string, payload []byte) error {
	if isReread(payload) {
		return tk.RefreshSchema(ctx, name)
	}
	return tk.SetSchema(ctx, name, payload)
}

// isReread reports a request that asks the platform to read the schema
// from the endpoint rather than supplying one. Its failure is the
// upstream's answer, recorded on the connection and reported as state
// with a 200: a 5xx here was replaced by the CDN in front of a
// deployment, and the browser that pressed Re-read got a status code
// with no sentence (#1704). A supplied schema that does not parse is the
// caller's input, recorded nowhere, and stays a 400.
func isReread(payload []byte) bool {
	return strings.TrimSpace(string(payload)) == ""
}

// toolkitFor finds the live graphql toolkit serving a connection, including
// one another replica saved whose announcement this replica has not applied
// yet (#1714).
func (h *handler) toolkitFor(ctx context.Context, name string) *graphqlkit.Toolkit {
	if name == "" {
		return nil
	}
	for _, tk := range h.cfg.Toolkits() {
		gql, ok := tk.(*graphqlkit.Toolkit)
		if ok && gql.ServesConnection(ctx, name) {
			return gql
		}
	}
	return nil
}
