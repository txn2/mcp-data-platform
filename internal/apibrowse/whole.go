package apibrowse

import (
	"context"
	"log/slog"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

const ofOne = "/api/v1/admin/connections/{kind}/{name}/operations"

// OfSchema reads every operation of a GraphQL schema, whoever asks.
func OfSchema(held gqlschema.Snapshot) Reader {
	return described{{schema: held.Schema, ops: held.Operations}}
}

// mountWhole registers a connection's operations for administrators, who
// choose among all of them what a handler works on (#3463, #3465).
func (a *API) mountWhole(mux *http.ServeMux, adminWrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+ofOne+"/list", adminWrap(a.ofWhole(a.wholeList)))
	mux.Handle("GET "+ofOne+"/topics", adminWrap(a.ofWhole(wholeTopics)))
	mux.Handle("GET "+ofOne+"/{operationId}/detail", adminWrap(a.ofWhole(wholeDetail)))
	mux.Handle("GET "+ofOne+"/{operationId}/shapes/{shape}", adminWrap(a.ofWhole(wholeShapes)))
}

func (a *API) ofWhole(fn handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := Connection{Name: r.PathValue("name"), Kind: r.PathValue("kind")}
		ctx, reader, ok := a.Whole(r.Context(), &c)
		if !ok {
			httpjson.WriteError(w, http.StatusNotFound, "This connection does not exist, or it has no operations of its own.")
			return
		}
		if all, err := reader.Service(ctx); err == nil {
			c.Operations = len(all.Ops)
		}
		fn(w, r.WithContext(ctx), opened{reader, c})
	})
}

// wholeList handles GET /api/v1/admin/connections/{kind}/{name}/operations/list.
//
// @Summary      List all operations of a connection
// @Description  For administrators: every operation of an API or a GraphQL connection, whatever a persona may use, with the search and the filters of GET /apis/{connection}/operation-list. listed is false for a connection whose operations are not known.
// @Tags         Connections
// @Produce      json
// @Param        kind      path   string  true   "api or graphql"
// @Param        name      path   string  true   "Name of the connection"
// @Param        q         query  string  false  "Words of the name, the path, the summary or the topic"
// @Param        f.group   query  string  false  "Part and topic, as groups gives them"
// @Param        f.topic   query  string  false  "A topic"
// @Param        f.do      query  string  false  "read or change"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Operations on a page"
// @Success      200  {object}  OperationList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/operations/list [get]
func (a *API) wholeList(w http.ResponseWriter, r *http.Request, s opened) { a.list(w, r, s) }

// wholeTopics handles GET /api/v1/admin/connections/{kind}/{name}/operations/topics.
//
// @Summary      List the topics of a connection's operations
// @Tags         Connections
// @Produce      json
// @Param        kind  path  string  true  "api or graphql"
// @Param        name  path  string  true  "Name of the connection"
// @Success      200  {object}  TopicList
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/operations/topics [get]
func wholeTopics(w http.ResponseWriter, r *http.Request, s opened) { topicsOf(w, r, s) }

// wholeDetail handles GET /api/v1/admin/connections/{kind}/{name}/operations/{operationId}/detail.
//
// @Summary      Read what an operation of a connection takes and returns
// @Tags         Connections
// @Produce      json
// @Param        kind         path   string  true   "api or graphql"
// @Param        name         path   string  true   "Name of the connection"
// @Param        operationId  path   string  true   "Operation, percent-encoded"
// @Param        spec         query  string  false  "Description that has it"
// @Success      200  {object}  Detail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/operations/{operationId}/detail [get]
func wholeDetail(w http.ResponseWriter, r *http.Request, s opened) { detail(w, r, s) }

// wholeShapes handles GET /api/v1/admin/connections/{kind}/{name}/operations/{operationId}/shapes/{shape}.
//
// @Summary      Read one more shape of an operation of a connection
// @Tags         Connections
// @Produce      json
// @Param        kind         path   string  true   "api or graphql"
// @Param        name         path   string  true   "Name of the connection"
// @Param        operationId  path   string  true   "Operation, percent-encoded"
// @Param        shape        path   string  true   "Name of the shape, percent-encoded"
// @Param        spec         query  string  false  "Description that has it"
// @Success      200  {object}  ShapeList
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/operations/{operationId}/shapes/{shape} [get]
func wholeShapes(w http.ResponseWriter, r *http.Request, s opened) { shapes(w, r, s) }

// None is a connection whose operations are not known.
type None struct{}

// Service implements Reader.
func (None) Service(context.Context) (Service, error) { return Service{Ops: []Op{}}, nil }

// Detail implements Reader.
func (None) Detail(context.Context, string, string) (*Detail, error) { return nil, ErrNotThere }

// Shapes implements Reader.
func (None) Shapes(context.Context, string, string, string) (Shapes, error) { return nil, ErrNotThere }

// Described is an operation of the connection of an API, for the caller of r:
// among those they may use, or for an administrator, with whole, among all.
// False when nothing describes it, or several parts of the API have one of
// that name.
func (a *API) Described(r *http.Request, connection, id string, whole bool) (found Op, ok bool) {
	ctx, reader, ok := a.readerOf(r, connection, whole)
	if !ok {
		return found, false
	}
	all, err := reader.Service(ctx)
	if err != nil {
		slog.WarnContext(r.Context(), "api operations: reading the one a call used failed", "error", logsan.SanitizeForLog(err.Error()))
		return found, false
	}
	n := 0
	for _, op := range all.Ops {
		if op.ID == id {
			found, n = op, n+1
		}
	}
	return found, n == 1
}

func (a *API) readerOf(r *http.Request, connection string, whole bool) (context.Context, Reader, bool) {
	if whole {
		if a.Whole == nil {
			return nil, nil, false
		}
		return a.Whole(r.Context(), &Connection{Name: connection, Kind: apigateway.Kind})
	}
	if a.Reach == nil {
		return nil, nil, false
	}
	ctx, conns, _ := a.Reach(r)
	i := slices.IndexFunc(conns, func(c Connection) bool { return c.Name == connection && c.Kind == apigateway.Kind })
	if i < 0 {
		return nil, nil, false
	}
	reader, ok := a.Open(ctx, conns[i])
	return ctx, reader, ok
}
