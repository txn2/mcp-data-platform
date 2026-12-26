// Package catalogscanapi is the admin REST surface for the platform catalog's
// scan (#1918): its settings (how often every connection is scanned, and what
// each connection keeps out of the catalog), each connection's last scan, a
// request to scan now, and the schema documents the scan keeps.
package catalogscanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogscan"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// The routes.
const (
	settingsPath  = "/api/v1/admin/catalog/settings"
	scansPath     = "/api/v1/admin/catalog/scans"
	documentsPath = "/api/v1/admin/catalog/documents"

	// What the lists are filtered and sorted by, and the addresses name.
	fieldResult     = "result"
	fieldKind       = "kind"
	fieldConnection = "connection"

	float64Bits = 64
)

// maxBodyBytes bounds a settings body.
const maxBodyBytes = 256 << 10

// Store reads and saves the settings and reads the last scans.
// catalogscan.Store satisfies it.
type Store interface {
	Get(ctx context.Context) (catalogscan.Settings, error)
	Set(ctx context.Context, s catalogscan.Settings, author string) error
	Outcomes(ctx context.Context) ([]catalogscan.Outcome, error)
	State(ctx context.Context, interval time.Duration) (catalogscan.State, error)
	Kept(ctx context.Context, of []catalogscan.ConnectionName) (map[catalogscan.ConnectionName]int, error)
	Parts(ctx context.Context, c catalogscan.ConnectionName, words []string) ([]catalogscan.Part, int, error)
}

// Scanner records a request for a scan without waiting for it.
// catalogscan.Loop satisfies it.
type Scanner interface {
	ScanNow(ctx context.Context, by string) error
	ScanOne(ctx context.Context, c catalogscan.ConnectionName, by string) error
	// Connections are the connections that can be scanned.
	Connections() []catalogscan.ConnectionName
}

// Documents reads the schema documents the scan keeps.
// catalogstore.Store satisfies it.
type Documents interface {
	ListDocuments(ctx context.Context) ([]catalog.SchemaDocument, error)
	GetDocument(ctx context.Context, ref catalog.Ref) (*catalog.SchemaDocument, error)
}

// Config carries the store, the scanner and the parent-owned helpers.
type Config struct {
	// Store holds the settings. nil mounts nothing.
	Store Store
	// Scanner runs a requested scan. nil leaves the request route unmounted.
	Scanner Scanner
	// Documents reads the kept schema documents. nil leaves their routes
	// unmounted.
	Documents Documents
	// Known lists every connection there is, one that cannot be scanned at the
	// moment too.
	Known func(ctx context.Context) ([]catalogscan.ConnectionName, error)
	// Author resolves the acting admin.
	Author func(*http.Request) string
}

// SettingsView is the settings and what they mean for the next scan.
type SettingsView struct {
	catalogscan.Settings
	// NextAt is when the next scan of everything is due.
	NextAt time.Time `json:"next_at"`
	// Deleted are the connections of an exclusion that no longer exist.
	Deleted []catalogscan.ConnectionName `json:"deleted_connections"`
}

// ScanList is the last scan of every connection.
type ScanList struct {
	Scans []catalogscan.Outcome `json:"scans"`
}

// DocumentList is every schema document the scan keeps, without content.
type DocumentList struct {
	Documents []catalog.SchemaDocument `json:"documents"`
}

// ScanRequested acknowledges a scan request.
type ScanRequested struct {
	Status string `json:"status"`
}

type handler struct{ cfg Config }

// Register mounts the routes, each behind wrap, the admin API's
// authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Store == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+settingsPath, wrap(http.HandlerFunc(h.getSettings)))
	mux.Handle("PUT "+settingsPath, wrap(http.HandlerFunc(h.putSettings)))
	mux.Handle("GET "+scansPath, wrap(http.HandlerFunc(h.listScans)))
	if cfg.Scanner != nil {
		mux.Handle("POST "+scansPath, wrap(http.HandlerFunc(h.requestScan)))
		mux.Handle("GET "+scansPath+"/list", wrap(http.HandlerFunc(h.listScanRows)))
		mux.Handle("GET "+scansPath+"/list/export", wrap(http.HandlerFunc(h.exportScanRows)))
		mux.Handle("GET "+scansPath+"/parts", wrap(http.HandlerFunc(h.listParts)))
	}
	if cfg.Documents != nil {
		mux.Handle("GET "+documentsPath+"/list", wrap(http.HandlerFunc(h.listDocumentRows)))
		mux.Handle("GET "+documentsPath, wrap(http.HandlerFunc(h.listDocuments)))
		mux.Handle("GET "+documentsPath+"/{kind}/{connection}/{filename}", wrap(http.HandlerFunc(h.getDocument)))
	}
}

// getSettings handles GET /api/v1/admin/catalog/settings.
//
// @Summary      Get catalog settings
// @Description  Returns how often every connection is scanned into the catalog and the dotted catalog, schema or operation prefixes each connection keeps out of it, with the version a save sends back in If-Match, who saved them last, when the next scan is due, and which connections of an exclusion were deleted. A deployment that never saved settings reads the defaults.
// @Tags         Catalog
// @Produce      json
// @Success      200  {object}  SettingsView
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/settings [get]
func (h *handler) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.cfg.Store.Get(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading catalog settings failed")
		return
	}
	h.writeSettings(w, r, s)
}

// writeSettings answers the settings with what they mean.
func (h *handler) writeSettings(w http.ResponseWriter, r *http.Request, s catalogscan.Settings) {
	out := SettingsView{Settings: s, Deleted: []catalogscan.ConnectionName{}}
	state, err := h.cfg.Store.State(r.Context(), s.Interval())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the last scan failed")
		return
	}
	out.NextAt = state.NextAt
	known, err := h.cfg.Known(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the connections failed")
		return
	}
	for _, x := range s.Exclusions {
		c := catalogscan.ConnectionName{Kind: x.ConnectionKind, Name: x.Connection}
		if !slices.Contains(known, c) && !slices.Contains(out.Deleted, c) {
			out.Deleted = append(out.Deleted, c)
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// putSettings handles PUT /api/v1/admin/catalog/settings.
//
// @Summary      Save catalog settings
// @Description  Replaces the catalog settings. scan_interval is a duration such as 6h, from 5m to 720h, which is 30 days. Each exclusion names a connection by kind and name and lists dotted prefixes: a Trino catalog, catalog.schema, or catalog.schema.table; an operation id; a GraphQL query or mutation path. The next scan leaves excluded datasets out and marks any it cataloged before as removed. With If-Match, settings somebody else saved since are not replaced: 409 says who saved them and when.
// @Tags         Catalog
// @Accept       json
// @Produce      json
// @Param        If-Match  header    string                false  "The version the change began from"
// @Param        body      body      catalogscan.Settings  true   "The settings"
// @Success      200   {object}  SettingsView
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  basedon.Conflict
// @Failure      500   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/settings [put]
func (h *handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in catalogscan.Settings
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("the body is not valid catalog settings: %v", err))
		return
	}
	if in.Exclusions == nil {
		in.Exclusions = make([]catalogscan.Exclusion, 0)
	}
	err := h.cfg.Store.Set(r.Context(), in, h.author(r))
	if invalid := (*catalogscan.InvalidError)(nil); errors.As(err, &invalid) {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		if basedon.Write(w, err) {
			return
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "saving catalog settings failed")
		return
	}
	saved, err := h.cfg.Store.Get(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading catalog settings failed")
		return
	}
	h.writeSettings(w, r, saved)
}

// listScans handles GET /api/v1/admin/catalog/scans.
//
// @Summary      List catalog scans
// @Description  Returns the last scan of every connection: when it ran, how many datasets it wrote, how many it marked removed, and why it stopped when it failed. A failed scan marks nothing removed.
// @Tags         Catalog
// @Produce      json
// @Success      200  {object}  ScanList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/scans [get]
func (h *handler) listScans(w http.ResponseWriter, r *http.Request) {
	scans, err := h.cfg.Store.Outcomes(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading catalog scans failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ScanList{Scans: scans})
}

// requestScan handles POST /api/v1/admin/catalog/scans.
//
// @Summary      Scan now
// @Description  Records a request to scan every connection, or the one the body names, without waiting for the interval, and returns before the scan runs. The other connections to the engine of a Trino connection are scanned with it. Whichever replica next takes the scan lock runs it, so a request made while another replica is scanning is kept. Read its outcome from GET /admin/catalog/scans/list.
// @Tags         Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      catalogscan.ConnectionName  false  "The connection to scan; empty for every one"
// @Success      202  {object}  ScanRequested
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/scans [post]
func (h *handler) requestScan(w http.ResponseWriter, r *http.Request) {
	var one catalogscan.ConnectionName
	if err := httpjson.DecodeBody(w, r, &one, maxBodyBytes); err != nil && !errors.Is(err, io.EOF) {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("the body names no connection: %v", err))
		return
	}
	var err error
	if one == (catalogscan.ConnectionName{}) {
		err = h.cfg.Scanner.ScanNow(r.Context(), h.author(r))
	} else {
		err = h.cfg.Scanner.ScanOne(r.Context(), one, h.author(r))
	}
	if errors.Is(err, catalogscan.ErrNoConnection) {
		httpjson.WriteError(w, http.StatusNotFound, "This connection cannot be scanned. It was deleted or could not be started.")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "requesting a scan failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusAccepted, ScanRequested{Status: "requested"})
}

// listDocuments handles GET /api/v1/admin/catalog/documents.
//
// @Summary      List schema documents
// @Description  Returns every schema document the catalog scan keeps, one per API connection's OpenAPI spec and GraphQL connection's SDL, without its content: the connection, the filename, the media type, the size, and the version, which moves only when a scan reads different content. A document is read through fetch by its mcp:schema_document reference under the same connection boundary as the connection's datasets.
// @Tags         Catalog
// @Produce      json
// @Success      200  {object}  DocumentList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/documents [get]
func (h *handler) listDocuments(w http.ResponseWriter, r *http.Request) {
	docs, err := h.cfg.Documents.ListDocuments(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading schema documents failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, DocumentList{Documents: docs})
}

// getDocument handles GET /api/v1/admin/catalog/documents/{kind}/{connection}/{filename}.
//
// @Summary      Download a schema document
// @Description  Returns one schema document's content as the scan last read it, as a download in its own media type.
// @Tags         Catalog
// @Produce      octet-stream
// @Param        kind        path      string  true  "Connection kind: api or graphql"
// @Param        connection  path      string  true  "Connection name"
// @Param        filename    path      string  true  "Document filename"
// @Success      200  {file}    file
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/documents/{kind}/{connection}/{filename} [get]
func (h *handler) getDocument(w http.ResponseWriter, r *http.Request) {
	ref := catalog.SchemaDocumentRef(r.PathValue(fieldKind), r.PathValue(fieldConnection), r.PathValue("filename"))
	doc, err := h.cfg.Documents.GetDocument(r.Context(), ref)
	if errors.Is(err, catalog.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "no such schema document")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the schema document failed")
		return
	}
	blobserve.Serve(w, r, blobserve.Options{
		Name: doc.Filename, ContentType: doc.MIMEType, ModTime: doc.UpdatedAt, Data: doc.Content, ForceAttachment: true,
	})
}

// author names the acting admin, or nothing when no resolver is wired.
func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r)
}
