// Package apicatalogapi serves the administrators' pages of API catalogs and
// their descriptions (#3457, #3458). The routes beside it in catalogapi stay as
// they are for agents and scripts.
package apicatalogapi

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/undo"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const (
	base     = "/api/v1/admin/api-catalogs"
	one      = base + "/{id}"
	specs    = one + "/specs"
	oneSpec  = specs + "/{spec}"
	pathID   = "id"
	pathSpec = "spec"

	maxBody = 64 << 10
	// maxTextBody holds a text of 10 MB as JSON writes it.
	maxTextBody = 2*apicatalogs.MaxText + maxBody

	toolRead    = "api_description_read"
	toolAdd     = "api_catalog_add"
	toolChange  = "api_catalog_change"
	toolCopy    = "api_catalog_copy"
	toolMove    = "api_catalog_move_connections"
	toolAddSpec = "api_description_add"
	toolSetSpec = "api_description_change"
	toolReplace = "api_description_replace"
)

// Config wires the routes.
type Config struct {
	Service *apicatalogs.Service
	Author  func(*http.Request) string
	Trail   adminchange.Trail
	// Mutable is false when the configuration is read from a file alone.
	Mutable bool
}

type handler struct {
	cfg Config
	mux *http.ServeMux
}

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	h := &handler{cfg: cfg, mux: mux}
	mux.Handle("GET "+base+"/list", wrap(http.HandlerFunc(h.list)))
	mux.Handle("GET "+base+"/name-available", wrap(http.HandlerFunc(h.names)))
	mux.Handle("GET "+one+"/detail", wrap(http.HandlerFunc(h.detail)))
	mux.Handle("GET "+one+"/missing-in/{other}", wrap(http.HandlerFunc(h.missing)))
	mux.Handle("GET "+oneSpec+"/used-by", wrap(http.HandlerFunc(h.usedBy)))
	if !cfg.Mutable {
		return
	}
	cfg.Service.Steps.Register(apicatalogs.ReplacedKind, undo.Behind(wrap), undo.TheirOwn, cfg.Service.PutBack)
	mux.Handle("POST "+base+"/read-description", wrap(http.HandlerFunc(h.read)))
	mux.Handle("POST "+base+"/add", wrap(http.HandlerFunc(h.add)))
	mux.Handle("PATCH "+one, wrap(http.HandlerFunc(h.edit)))
	mux.Handle("POST "+one+"/copy", wrap(http.HandlerFunc(h.copy)))
	mux.Handle("POST "+one+"/move-connections", wrap(http.HandlerFunc(h.move)))
	mux.Handle("POST "+specs, wrap(http.HandlerFunc(h.addSpec)))
	mux.Handle("PATCH "+oneSpec, wrap(http.HandlerFunc(h.setSpec)))
	mux.Handle("POST "+oneSpec+"/replace", wrap(http.HandlerFunc(h.replace)))
}

// failed answers a change or a read that was not done.
func failed(w http.ResponseWriter, r *http.Request, what string, err error) {
	var no *apicatalogs.RefusedError
	switch {
	case basedon.Write(w, err):
	case errors.As(err, &no) && no.Field != "":
		httpjson.WriteErrorCode(w, no.Status, no.Field, no.Text)
	case errors.As(err, &no):
		httpjson.WriteError(w, no.Status, no.Text)
	default:
		listanswer.Failed(w, r, what, err)
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any, most int64) bool {
	err := httpjson.DecodeBody(w, r, dst, most)
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, "The text is larger than 10 MB.")
	case err != nil:
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
	}
	return err == nil
}

// list handles GET /api/v1/admin/api-catalogs/list.
//
// @Summary      List API catalogs as the page shows them
// @Description  Every API catalog with its state, operations, formats and the connections that use it, those of the configuration file and of the portal itself too (#3457). q looks through the name, the version, the ID, the description, the state, the connections and the names of the API descriptions. Filters: state (search_failed, change_waits, not_checked, no_description, no_operations, search_waiting, search_preparing, ready), format (openapi, swagger, wsdl, graphql), used (yes, no). Sorts: state, name, version, operations, connections, added; the default is what needs an administrator first and then the name.
// @Tags         API Catalogs
// @Produce      json
// @Param        q         query  string  false  "Words to look for"
// @Param        sort      query  string  false  "state, name, version, operations, connections or added; with a minus for the other direction"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Catalogs on a page, 50 by default and 200 at most"
// @Success      200  {object}  apicatalogs.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/list [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, h.cfg.Service.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the catalogs", err)
		return
	}
	page, err := h.cfg.Service.List(r.Context(), req)
	if err != nil {
		failed(w, r, "the catalogs", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

// detail handles GET /api/v1/admin/api-catalogs/{id}/detail.
//
// @Summary      Get an API catalog with all its page shows
// @Description  One API catalog with its API descriptions, the state of each, the connections that use it and its other versions (#3457, #3458). It takes the search, filters and sort of the list and answers where the catalog stands there.
// @Tags         API Catalogs
// @Produce      json
// @Param        id    path   string  true   "Catalog ID"
// @Param        q     query  string  false  "The search of the list"
// @Param        sort  query  string  false  "The sort of the list"
// @Success      200  {object}  apicatalogs.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/detail [get]
func (h *handler) detail(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, h.cfg.Service.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the catalog", err)
		return
	}
	h.answer(w, r, req, http.StatusOK, r.PathValue(pathID))
}

// answer is the catalog as it is now, so that the page can change it again.
func (h *handler) answer(w http.ResponseWriter, r *http.Request, req listquery.Request, status int, id string) {
	d, err := h.cfg.Service.Detail(r.Context(), id, req)
	if err != nil {
		failed(w, r, "the catalog", err)
		return
	}
	httpjson.WriteJSON(w, status, d)
}

var wholeList = listquery.Request{Page: 1, PerPage: 1}

// change is a change of a catalog that was tried.
type change struct {
	tool, id string
	// params are what the audit log keeps beside the catalog.
	params map[string]any
	// status is the answer's when the change was made.
	status int
	err    error
}

// changed records a change and answers the catalog, or why it was not made.
func (h *handler) changed(w http.ResponseWriter, r *http.Request, c change) {
	c.params["catalog"] = c.id
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), c.tool, c.params, c.err)
	if c.err != nil {
		failed(w, r, "the catalog", c.err)
		return
	}
	h.answer(w, r, wholeList, c.status, c.id)
}

// names handles GET /api/v1/admin/api-catalogs/name-available.
//
// @Summary      Check the name, version and ID of an API catalog
// @Description  Whether a catalog can have a name and version, and an ID when one is given, by the rules of a save, with the ID to propose and how many catalogs with that name there are (#3457).
// @Tags         API Catalogs
// @Produce      json
// @Param        name     query  string  true   "Name"
// @Param        version  query  string  false  "Version"
// @Param        id       query  string  false  "ID a person typed"
// @Param        except   query  string  false  "ID of the catalog that is changed"
// @Success      200  {object}  apicatalogs.Names
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/name-available [get]
func (h *handler) names(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := h.cfg.Service.Names(r.Context(), q.Get("name"), q.Get("version"), q.Get(pathID), q.Get("except"))
	if err != nil {
		failed(w, r, "the names", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// add handles POST /api/v1/admin/api-catalogs/add.
//
// @Summary      Add an API catalog with its description
// @Description  Adds a catalog, with its first API description when there is one, or nothing at all when either is refused (#3457). Without an ID one is made of the name and the version. A description from a web address is looked at every day and a change waits for an administrator, unless every_seconds or ask_first says otherwise.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        body  body  apicatalogs.New  true  "The catalog"
// @Success      201  {object}  apicatalogs.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/add [post]
func (h *handler) add(w http.ResponseWriter, r *http.Request) {
	var in apicatalogs.New
	if !decode(w, r, &in, maxTextBody) {
		return
	}
	id, err := h.cfg.Service.Add(r.Context(), in, h.cfg.Author(r))
	h.changed(w, r, change{tool: toolAdd, id: id, params: map[string]any{"name": in.Name, "version": in.Version}, status: http.StatusCreated, err: err})
}

// edit handles PATCH /api/v1/admin/api-catalogs/{id}.
//
// @Summary      Change the name, version or description of an API catalog
// @Description  Changes the fields the body has (#3457). With If-Match a catalog somebody changed since is not changed: 409 names who and when. To take a change back, send the values from before.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id        path    string            true   "Catalog ID"
// @Param        If-Match  header  string            false  "The revision this began from"
// @Param        body      body    apicatalogs.Edit  true   "The fields to change"
// @Success      200  {object}  apicatalogs.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id} [patch]
func (h *handler) edit(w http.ResponseWriter, r *http.Request) {
	var in apicatalogs.Edit
	if !decode(w, r, &in, maxBody) {
		return
	}
	id := r.PathValue(pathID)
	err := h.cfg.Service.Edit(r.Context(), id, in, h.cfg.Author(r))
	h.changed(w, r, change{tool: toolChange, id: id, params: map[string]any{}, status: http.StatusOK, err: err})
}

// copy handles POST /api/v1/admin/api-catalogs/{id}/copy.
//
// @Summary      Copy an API catalog to a new version
// @Description  Adds a catalog with the same name and API descriptions and another version (#3457). A change that waits, the knowledge about the API and how the portal looks for changes are not copied, and connections stay where they are. To take it back, delete the copy.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id    path  string            true  "Catalog ID"
// @Param        body  body  apicatalogs.Copy  true  "The new version"
// @Success      201  {object}  apicatalogs.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/copy [post]
func (h *handler) copy(w http.ResponseWriter, r *http.Request) {
	var in apicatalogs.Copy
	if !decode(w, r, &in, maxBody) {
		return
	}
	id, err := h.cfg.Service.Copy(r.Context(), r.PathValue(pathID), in, h.cfg.Author(r))
	h.changed(w, r, change{
		tool: toolCopy, id: id, params: map[string]any{"from": r.PathValue(pathID), "version": in.Version}, status: http.StatusCreated, err: err,
	})
}

// missing handles GET /api/v1/admin/api-catalogs/{id}/missing-in/{other}.
//
// @Summary      List the operations another API catalog does not have
// @Description  The operations connections of a catalog lose when they move to another one, with the automations, endpoints and prompts that use them (#3457).
// @Tags         API Catalogs
// @Produce      json
// @Param        id     path  string  true  "Catalog ID"
// @Param        other  path  string  true  "ID of the catalog to move to"
// @Success      200  {object}  apicatalogs.Missing
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/missing-in/{other} [get]
func (h *handler) missing(w http.ResponseWriter, r *http.Request) {
	out, err := h.cfg.Service.MissingIn(r.Context(), r.PathValue(pathID), r.PathValue("other"))
	if err != nil {
		failed(w, r, "the operations", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// Move is connections to move to another catalog.
type Move struct {
	To string `json:"to" example:"shop-3" validate:"required"`
	// Connections are kind/name.
	Connections []string `json:"connections" example:"api/shop" validate:"required"`
}

// move handles POST /api/v1/admin/api-catalogs/{id}/move-connections.
//
// @Summary      Move connections to another API catalog
// @Description  Gives each connection the other catalog through the route that saves a connection, and answers which were moved and why another was not (#3457). A connection of the configuration file is not moved, and neither is one that does not use this catalog any more. To take it back, move the connections back.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Catalog ID"
// @Param        body  body  Move    true  "The connections and the catalog"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/move-connections [post]
func (h *handler) move(w http.ResponseWriter, r *http.Request) {
	var in Move
	if !decode(w, r, &in, maxBody) {
		return
	}
	if in.To == "" || len(in.Connections) == 0 || len(in.Connections) > bulkroute.MaxItems {
		httpjson.WriteError(w, http.StatusBadRequest, "Choose the connections and the version to move them to.")
		return
	}
	id := r.PathValue(pathID)
	all, err := h.cfg.Service.Connections(r.Context())
	if err != nil {
		failed(w, r, "the connections", err)
		return
	}
	out := bulkroute.Result{Action: "move", Requested: len(in.Connections), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	var calls []bulkroute.Call
	var asked []string
	for _, conn := range slices.Compact(slices.Sorted(slices.Values(in.Connections))) {
		if why := notMoved(all[id], conn); why != "" {
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: conn, Reason: why})
			continue
		}
		kind, name, _ := strings.Cut(conn, "/")
		asked = append(asked, conn)
		calls = append(calls, bulkroute.Call{
			Method: http.MethodPut, Path: "/api/v1/admin/connection-instances/" + url.PathEscape(kind) + "/" + url.PathEscape(name) + "/catalog",
			Body: map[string]string{"catalog_id": in.To},
		})
	}
	for i, reason := range bulkroute.Run(r, h.mux, calls) {
		if reason == "" {
			out.Applied = append(out.Applied, asked[i])
			continue
		}
		out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: asked[i], Reason: reason})
	}
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), toolMove, map[string]any{"catalog": id, "to": in.To, "moved": out.Applied}, nil)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// notMoved is why a connection is left where it is, "" when it is not.
func notMoved(users []apicatalog.UsingConnection, conn string) string {
	for _, u := range users {
		if u.Kind+"/"+u.Name != conn {
			continue
		}
		if u.File {
			return "It is set in the configuration file of the server."
		}
		return ""
	}
	return "It does not use this catalog any more."
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
