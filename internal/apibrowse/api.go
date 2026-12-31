package apibrowse

import (
	"cmp"
	"context"
	"errors"
	"net/http"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

const (
	apis     = "/api/v1/apis"
	catalogs = "/api/v1/admin/api-catalogs/{id}/operations"

	// maxTry bounds what a call from the portal sends.
	maxTry = 4 << 20
	// atOnce is how many connections are read at once for the list.
	atOnce = 8
)

// Connection is a service the caller reaches.
type Connection struct {
	Name        string `json:"name" example:"shop"`
	Kind        string `json:"kind" enums:"api,graphql" example:"api"`
	Description string `json:"description,omitempty" example:"Orders, returns, customers and stores of the web shop"`
	URL         string `json:"url,omitempty" example:"https://api.shop.example"`
	// Listed is false when nobody added a description of the service, so its
	// operations are not known.
	Listed bool `json:"listed"`
	// Operations is how many the caller may use.
	Operations int `json:"operations" example:"17"`
}

// API serves the pages.
type API struct {
	// Reach lists the services the caller of r reaches, with the context the
	// rules of their persona are read from; false when nobody is signed in.
	Reach func(r *http.Request) (context.Context, []Connection, bool)
	// Fill adds what the connection itself knows, false when it is not served.
	Fill func(ctx context.Context, c *Connection) bool
	// Open reads one of them.
	Open     func(ctx context.Context, c Connection) (Reader, bool)
	Runner   Runner
	Catalogs *Catalogs
	// Whole reads all operations of a connection for an administrator, and
	// fills what the connection knows of itself. The context is the one to
	// read with.
	Whole func(ctx context.Context, c *Connection) (context.Context, Reader, bool)
}

// Mount registers the routes, those of the administration behind adminWrap.
func (a *API) Mount(mux *http.ServeMux, wrap, adminWrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+apis+"/list", wrap(http.HandlerFunc(a.connections)))
	mux.Handle("GET "+apis+"/{connection}/operation-list", wrap(a.ofConnection(a.list)))
	mux.Handle("GET "+apis+"/{connection}/topics", wrap(a.ofConnection(topicsOf)))
	mux.Handle("GET "+apis+"/{connection}/operations/{operationId}/detail", wrap(a.ofConnection(detail)))
	mux.Handle("GET "+apis+"/{connection}/operations/{operationId}/shapes/{shape}", wrap(a.ofConnection(shapes)))
	mux.Handle("POST "+apis+"/{connection}/operations/{operationId}/try", wrap(a.ofConnection(a.try)))
	if adminWrap != nil && a.Whole != nil {
		a.mountWhole(mux, adminWrap)
	}
	if adminWrap == nil || a.Catalogs == nil {
		return
	}
	mux.Handle("GET "+catalogs+"/list", adminWrap(a.ofCatalog(a.catalogList)))
	mux.Handle("GET "+catalogs+"/topics", adminWrap(a.ofCatalog(catalogTopics)))
	mux.Handle("GET "+catalogs+"/{operationId}/detail", adminWrap(a.ofCatalog(catalogDetail)))
	mux.Handle("GET "+catalogs+"/{operationId}/shapes/{shape}", adminWrap(a.ofCatalog(catalogShapes)))
}

// opened is a service that a request may read.
type opened struct {
	Reader
	conn Connection
}

type handler func(w http.ResponseWriter, r *http.Request, s opened)

// ofConnection opens the connection of the path. One the caller does not reach
// answers as one that does not exist.
func (a *API) ofConnection(fn handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, conns, ok := a.Reach(r)
		if !ok {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		for _, c := range conns {
			if c.Name != r.PathValue("connection") {
				continue
			}
			if reader, ok := a.Open(ctx, c); ok {
				a.Fill(ctx, &c)
				fn(w, r.WithContext(ctx), opened{reader, c})
				return
			}
		}
		httpjson.WriteError(w, http.StatusNotFound, "This service does not exist, or you may not use it.")
	})
}

func (a *API) ofCatalog(fn handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reader, err := a.Catalogs.Open(r.Context(), r.PathValue("id"))
		if errors.Is(err, ErrNotThere) {
			httpjson.WriteError(w, http.StatusNotFound, "This API catalog no longer exists.")
			return
		}
		if err != nil {
			fail(w, r, err, "The operations could not be loaded.")
			return
		}
		fn(w, r, opened{Reader: reader})
	})
}

func fail(w http.ResponseWriter, r *http.Request, err error, failure string) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if errors.Is(err, ErrNotThere) {
		httpjson.WriteError(w, http.StatusNotFound, "This operation no longer exists.")
		return
	}
	if errors.Is(err, apigateway.ErrAmbiguousOperation) {
		httpjson.WriteError(w, http.StatusConflict, "Several parts of this API have an operation with this name. Say which part.")
		return
	}
	reqlog.Failed(r, "api operations: "+failure, err)
	httpjson.WriteError(w, http.StatusInternalServerError, failure+" Try again.")
}

// ConnectionList is a page of the services the caller reaches.
type ConnectionList struct {
	Items []Connection `json:"items"`
	listquery.Counts
}

var connectionList = listquery.Memory[Connection]{
	Text:    func(c Connection) []string { return []string{c.Name, c.Description, c.URL} },
	Name:    func(c Connection) []string { return []string{c.Name} },
	Sorts:   map[string]func(a, b Connection) int{"operations": func(a, b Connection) int { return cmp.Compare(a.Operations, b.Operations) }},
	Default: func(a, b Connection) int { return cmp.Compare(a.Name, b.Name) },
}

// connections handles GET /api/v1/apis/list.
//
// @Summary      List the services the caller reaches
// @Description  REST, SOAP and GraphQL connections with the number of operations the caller may use (#3424). listed is false when nobody added a description of the service.
// @Tags         APIs
// @Produce      json
// @Param        q         query  string  false  "Words of the name, the description or the address"
// @Param        sort      query  string  false  "operations; by name without it"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Services on a page"
// @Success      200  {object}  ConnectionList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /apis/list [get]
func (a *API) connections(w http.ResponseWriter, r *http.Request) {
	ctx, conns, ok := a.Reach(r)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	req, err := listquery.Read(r, connectionList.Fields())
	if err != nil {
		fail(w, r, err, "The services could not be loaded.")
		return
	}
	served := make([]bool, len(conns))
	var g errgroup.Group
	g.SetLimit(atOnce)
	for i := range conns {
		g.Go(func() error { served[i] = a.Fill(ctx, &conns[i]); return nil })
	}
	_ = g.Wait()
	there := make([]Connection, 0, len(conns))
	for i, c := range conns {
		if served[i] {
			there = append(there, c)
		}
	}
	out := ConnectionList{}
	out.Items, out.Counts = connectionList.Of(there, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// OperationList is a page of the operations of a service.
type OperationList struct {
	// Connection is missing for a catalog.
	Connection *Connection `json:"connection,omitempty"`
	List
}

// list handles GET /api/v1/apis/{connection}/operation-list.
//
// @Summary      List the operations of a service
// @Description  The operations the caller may use, in pages, each under its first topic (#3424). All words of the search have to be in its name, path, topics, part or description. groups has the topics with the number that fits; f.group with one of their values lists that topic. more_not_allowed says that the service has operations the caller may not use, never how many. unread names the parts whose description could not be read.
// @Tags         APIs
// @Produce      json
// @Param        connection  path   string  true   "Connection"
// @Param        q           query  string  false  "Words"
// @Param        f.do        query  string  false  "read or change"
// @Param        f.group     query  string  false  "The value of a group"
// @Param        f.topic     query  string  false  "A topic, also when it is not the first of the operation"
// @Param        page        query  int     false  "Page, from 1"
// @Param        per_page    query  int     false  "Operations on a page"
// @Success      200  {object}  OperationList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /apis/{connection}/operation-list [get]
func (*API) list(w http.ResponseWriter, r *http.Request, s opened) {
	writeList(w, r, s, &s.conn)
}

func writeList(w http.ResponseWriter, r *http.Request, s opened, conn *Connection) {
	const failure = "The operations could not be loaded."
	req, err := listquery.Read(r, operations.Fields())
	if err != nil {
		fail(w, r, err, failure)
		return
	}
	all, err := s.Service(r.Context())
	if err != nil {
		fail(w, r, err, failure)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, OperationList{Connection: conn, List: all.List(req)})
}

// TopicList is the topics of a service.
type TopicList struct {
	Topics []Topic `json:"topics"`
}

// topicsOf handles GET /api/v1/apis/{connection}/topics.
//
// @Summary      List the topics of a service
// @Description  Every topic with the number of its operations and the first three, for the page before one is chosen (#3424).
// @Tags         APIs
// @Produce      json
// @Param        connection  path  string  true  "Connection"
// @Success      200  {object}  TopicList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /apis/{connection}/topics [get]
func topicsOf(w http.ResponseWriter, r *http.Request, s opened) {
	all, err := s.Service(r.Context())
	if err != nil {
		fail(w, r, err, "The topics could not be loaded.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, TopicList{Topics: all.Topics()})
}

func operationOf(r *http.Request) (id, spec string) {
	return r.PathValue("operationId"), r.URL.Query().Get("spec")
}

// detail handles GET /api/v1/apis/{connection}/operations/{operationId}/detail.
//
// @Summary      One operation
// @Description  What an operation takes and returns (#3425). A schema refers to a named shape with "#/shapes/<name>"; shapes holds the nearest 100, and the others are read by name. saved are calls that worked, with the values they sent and without their credentials. An operation the caller may not use answers 404.
// @Tags         APIs
// @Produce      json
// @Param        connection   path   string  true   "Connection"
// @Param        operationId  path   string  true   "Operation, percent-encoded"
// @Param        spec         query  string  false  "Part of the API, when several have an operation with this name"
// @Success      200  {object}  Detail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /apis/{connection}/operations/{operationId}/detail [get]
func detail(w http.ResponseWriter, r *http.Request, s opened) {
	id, spec := operationOf(r)
	out, err := s.Detail(r.Context(), id, spec)
	if err != nil {
		fail(w, r, err, "The operation could not be loaded.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// ShapeList is the shapes from one on.
type ShapeList struct {
	Shapes Shapes `json:"shapes" swaggertype:"object"`
}

// shapes handles GET /api/v1/apis/{connection}/operations/{operationId}/shapes/{shape}.
//
// @Summary      The shape of a group of values, to any depth
// @Description  A named shape an operation refers to, with the shapes it refers to in turn, up to 100 (#3425).
// @Tags         APIs
// @Produce      json
// @Param        connection   path   string  true   "Connection"
// @Param        operationId  path   string  true   "Operation, percent-encoded"
// @Param        shape        path   string  true   "Name of the shape, percent-encoded"
// @Param        spec         query  string  false  "Part of the API"
// @Success      200  {object}  ShapeList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /apis/{connection}/operations/{operationId}/shapes/{shape} [get]
func shapes(w http.ResponseWriter, r *http.Request, s opened) {
	id, spec := operationOf(r)
	out, err := s.Shapes(r.Context(), id, spec, r.PathValue("shape"))
	if err != nil {
		fail(w, r, err, "The shape could not be loaded.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ShapeList{Shapes: out})
}

// try handles POST /api/v1/apis/{connection}/operations/{operationId}/try.
//
// @Summary      Call an operation
// @Description  Sends a real call as the person who asks, through the tool an assistant would use: the rules of their persona, approvals, limits and the audit log apply as for any call (#3425). The answer holds nothing of the request and none of the headers of the service.
// @Tags         APIs
// @Accept       json
// @Produce      json
// @Param        connection   path   string      true   "Connection"
// @Param        operationId  path   string      true   "Operation, percent-encoded"
// @Param        spec         query  string      false  "Part of the API"
// @Param        body         body   TryRequest  true   "The values"
// @Success      200  {object}  TryAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /apis/{connection}/operations/{operationId}/try [post]
func (a *API) try(w http.ResponseWriter, r *http.Request, s opened) {
	var in TryRequest
	if err := httpjson.DecodeBody(w, r, &in, maxTry); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The values are not valid JSON.")
		return
	}
	id, spec := operationOf(r)
	op, err := s.Detail(r.Context(), id, spec)
	if err != nil {
		fail(w, r, err, "The operation could not be loaded.")
		return
	}
	tool, args := op.call(s.conn.Name, in)
	out, err := a.Runner.try(r, tool, args)
	if err != nil {
		fail(w, r, err, "The call was not made.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// catalogList handles GET /api/v1/admin/api-catalogs/{id}/operations/list.
//
// @Summary      List the operations an API catalog describes
// @Description  The operations of all its descriptions in one list, with the search, filters and topics of a connection's (#3424). unread says why a description could not be read.
// @Tags         API Catalogs
// @Produce      json
// @Param        id        path   string  true   "Catalog"
// @Param        q         query  string  false  "Words"
// @Param        f.do      query  string  false  "read or change"
// @Param        f.group   query  string  false  "The value of a group"
// @Param        f.topic   query  string  false  "A topic"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Operations on a page"
// @Success      200  {object}  OperationList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/operations/list [get]
func (*API) catalogList(w http.ResponseWriter, r *http.Request, s opened) { writeList(w, r, s, nil) }

// catalogTopics handles GET /api/v1/admin/api-catalogs/{id}/operations/topics.
//
// @Summary      List the topics of an API catalog
// @Tags         API Catalogs
// @Produce      json
// @Param        id  path  string  true  "Catalog"
// @Success      200  {object}  TopicList
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/operations/topics [get]
func catalogTopics(w http.ResponseWriter, r *http.Request, s opened) { topicsOf(w, r, s) }

// catalogDetail handles GET /api/v1/admin/api-catalogs/{id}/operations/{operationId}/detail.
//
// @Summary      One operation of an API catalog
// @Description  As the page of an operation of a connection, without saved calls (#3425).
// @Tags         API Catalogs
// @Produce      json
// @Param        id           path   string  true   "Catalog"
// @Param        operationId  path   string  true   "Operation, percent-encoded"
// @Param        spec         query  string  false  "Description that has it"
// @Success      200  {object}  Detail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/operations/{operationId}/detail [get]
func catalogDetail(w http.ResponseWriter, r *http.Request, s opened) { detail(w, r, s) }

// catalogShapes handles GET /api/v1/admin/api-catalogs/{id}/operations/{operationId}/shapes/{shape}.
//
// @Summary      The shape of a group of values in an API catalog
// @Tags         API Catalogs
// @Produce      json
// @Param        id           path   string  true   "Catalog"
// @Param        operationId  path   string  true   "Operation, percent-encoded"
// @Param        shape        path   string  true   "Name of the shape, percent-encoded"
// @Param        spec         query  string  false  "Description that has it"
// @Success      200  {object}  ShapeList
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/operations/{operationId}/shapes/{shape} [get]
func catalogShapes(w http.ResponseWriter, r *http.Request, s opened) { shapes(w, r, s) }
