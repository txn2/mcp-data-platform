package apireference

import (
	"errors"
	"net/http"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const route = "/api/v1/portal/api-reference"

// Mount registers the routes of the page. The document is read when the first
// person opens it, and once: it is part of the server and does not change.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, document func() string) {
	h := handler{sync.OnceValues(func() (*Reference, error) { return Read(document()) })}
	mux.Handle("GET "+route+"/list", wrap(h.with(list)))
	mux.Handle("GET "+route+"/operations/{name}", wrap(h.with(detail)))
	mux.Handle("GET "+route+"/operations/{name}/shapes/{shape}", wrap(h.with(shapes)))
}

type handler struct {
	read func() (*Reference, error)
}

func (h handler) with(fn func(http.ResponseWriter, *http.Request, *Reference)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ref, err := h.read()
		if err != nil {
			reqlog.Failed(r, "api reference: the document cannot be read", err)
			httpjson.WriteError(w, http.StatusInternalServerError, "The operations could not be loaded.")
			return
		}
		fn(w, r, ref)
	})
}

// list handles GET /api/v1/portal/api-reference/list.
//
// @Summary      List the operations of this portal
// @Description  The operations of the portal's own REST API, in pages, each under its topic and for whom it is (#3460). All words of the search have to be in its summary, description, path or topic. A path or a whole address in the search finds the operation that answers it, values in the places for them included, and that one comes first with its topic. groups has the topics with the number that fits; f.group with one of their values lists that topic.
// @Tags         APIs
// @Produce      json
// @Param        q         query  string  false  "Words, a path or an address"
// @Param        f.do      query  string  false  "read or change"
// @Param        f.for     query  string  false  "everyone, link or administrators"
// @Param        f.group   query  string  false  "The value of a group"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Operations on a page"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/api-reference/list [get]
func list(w http.ResponseWriter, r *http.Request, ref *Reference) {
	req, err := listquery.Read(r, operations.Fields())
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The operations could not be loaded.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ref.List(req))
}

const gone = "This operation is not in this version of the portal."

// detail handles GET /api/v1/portal/api-reference/operations/{name}.
//
// @Summary      One operation of this portal
// @Description  For whom it is, what it takes and what it returns (#3460). A schema refers to a named shape with "#/shapes/<name>"; shapes holds the nearest 100, and the others are read by name.
// @Tags         APIs
// @Produce      json
// @Param        name  path  string  true  "Name of the operation, as the list gives it"
// @Success      200  {object}  Detail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/api-reference/operations/{name} [get]
func detail(w http.ResponseWriter, r *http.Request, ref *Reference) {
	op := ref.find(r.PathValue("name"))
	if op == nil {
		httpjson.WriteError(w, http.StatusNotFound, gone)
		return
	}
	d := apibrowse.OfREST(op.source)
	httpjson.WriteJSON(w, http.StatusOK, Detail{
		Operation: *op, Description: d.Description, Parameters: d.Parameters, Body: d.Body, Responses: d.Responses, Shapes: d.Shapes,
	})
}

// shapes handles GET /api/v1/portal/api-reference/operations/{name}/shapes/{shape}.
//
// @Summary      The shape of a group of values in an operation of this portal
// @Tags         APIs
// @Produce      json
// @Param        name   path  string  true  "Name of the operation"
// @Param        shape  path  string  true  "Name of the shape, percent-encoded"
// @Success      200  {object}  apibrowse.ShapeList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/api-reference/operations/{name}/shapes/{shape} [get]
func shapes(w http.ResponseWriter, r *http.Request, ref *Reference) {
	op := ref.find(r.PathValue("name"))
	if op == nil {
		httpjson.WriteError(w, http.StatusNotFound, gone)
		return
	}
	found := apibrowse.ShapesOf(op.source.Document, r.PathValue("shape"))
	if found == nil {
		httpjson.WriteError(w, http.StatusNotFound, "This operation has no group of values with this name.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, apibrowse.ShapeList{Shapes: found})
}
