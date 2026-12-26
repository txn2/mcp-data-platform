// Package buckethttp lists the connections, buckets and folders a site can be
// published from (#3383), as far as the caller's persona may read them.
package buckethttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Buckets is bucketsource.Access.
type Buckets interface {
	Connections(ctx context.Context) []bucketsource.Connection
	Buckets(ctx context.Context, connection string) ([]string, error)
	Folders(ctx context.Context, src bucketsource.Source, starts string) (*bucketsource.Folders, error)
}

// Deps is what the routes read.
type Deps struct {
	sitereq.Deps
	Buckets Buckets
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/sources/connections", d.connections)
	mux.HandleFunc("GET "+base+"/sources/buckets", d.buckets)
	mux.HandleFunc("GET "+base+"/sources/folders", d.folders)
}

// Connections are the connections to choose from.
type Connections struct {
	Items []bucketsource.Connection `json:"items"`
}

// Names are the buckets to choose from.
type Names struct {
	Items []string `json:"items" example:"company-websites"`
}

func (d Deps) refuse(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, bucketsource.ErrRefused) {
		err = &sitesvc.RefusedError{Msg: err.Error()}
	}
	d.Refuse(w, r, err)
}

// connections handles GET /api/v1/portal/sites/{site}/sources/connections.
//
// @Summary      The connections a site can be published from
// @Description  The connections to object storage that the caller's persona may read, for someone who manages the site. Empty when there is none.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  Connections
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/sources/connections [get]
func (d Deps) connections(w http.ResponseWriter, r *http.Request) {
	if _, r, ok := d.Managed(w, r); ok {
		sitereq.WriteJSON(w, http.StatusOK, Connections{Items: d.Buckets.Connections(r.Context())})
	}
}

// buckets handles GET /api/v1/portal/sites/{site}/sources/buckets.
//
// @Summary      The buckets of a connection
// @Description  The names of the buckets the caller's persona may read on a connection, inside the connection's bucket_prefix and without the platform's own.
// @Tags         Sites
// @Produce      json
// @Param        site        path   string  true  "Site name or id"
// @Param        connection  query  string  true  "The connection"
// @Success      200  {object}  Names
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/sources/buckets [get]
func (d Deps) buckets(w http.ResponseWriter, r *http.Request) {
	_, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	names, err := d.Buckets.Buckets(r.Context(), r.URL.Query().Get("connection"))
	if err != nil {
		d.refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, Names{Items: append([]string{}, names...)})
}

// folders handles GET /api/v1/portal/sites/{site}/sources/folders.
//
// @Summary      The folders of a bucket
// @Description  The folders directly under a prefix, at most 1,000, whose names start with the letters in starts. Without a prefix, those at the top of the bucket.
// @Tags         Sites
// @Produce      json
// @Param        site        path   string  true   "Site name or id"
// @Param        connection  query  string  true   "The connection"
// @Param        bucket      query  string  true   "The bucket"
// @Param        prefix      query  string  false  "A folder of the bucket"
// @Param        starts      query  string  false  "The first letters of the names"
// @Success      200  {object}  bucketsource.Folders
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/sources/folders [get]
func (d Deps) folders(w http.ResponseWriter, r *http.Request) {
	_, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	got, err := d.Buckets.Folders(r.Context(), bucketsource.Source{Connection: q.Get("connection"), Bucket: q.Get("bucket"), Prefix: q.Get("prefix")}, q.Get("starts"))
	if err != nil {
		d.refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, got)
}
