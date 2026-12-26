// Package vendortemplates is the portal's surface for the automations an API
// catalog's vendor publishes (#2880): the templates a person may copy, one
// template with what it touches drawn and a call outside its catalog flagged,
// copying one into an automation of the person's own through the save gate,
// and what an automation's vendor libraries say (a newer version, a catalog
// no longer trusted). A person sees a catalog's templates only while their
// persona reaches a trusted connection of it.
package vendortemplates //nolint:revive // max-public-structs: the exported types are the request and answer bodies of one portal surface (a template's summary and detail, its use and what it made, an automation's vendor libraries, and the caller and adoption the wiring is given), not a heap of unrelated types.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The routes.
const (
	listPath      = "/api/v1/portal/vendor-templates"
	templatePath  = "/api/v1/portal/vendor-templates/{catalog}/{name}"
	usePath       = templatePath + "/use"
	librariesPath = "/api/v1/portal/scripts/{id}/vendor-libraries"
	maxBody       = 16 << 10
)

// Caller is the signed-in person.
type Caller struct {
	Email string
	Roles []string
}

// UseRequest is a copy of a template into an automation of the person's own.
type UseRequest struct {
	// DisplayName is the name people read. Name is the name in code and links,
	// made from the display name when it is left out.
	DisplayName string `json:"display_name,omitempty" example:"Embed support tickets"`

	Name       string `json:"name" example:"embed_support_tickets"`
	Connection string `json:"connection" example:"vectorline-prod"`
}

// Adoption is one copy the wiring makes: the template, the person, the name,
// and the catalog connection the copy offers, narrowed to the ones they reach.
type Adoption struct {
	Template    apiknowledge.VendorAutomation
	Caller      Caller
	Name        string
	DisplayName string
	Connection  string
	Connections []string
}

// Config is what the routes read.
type Config struct {
	Caller func(*http.Request) (Caller, bool)
	// Visible is the catalogs whose knowledge the person sees.
	Visible func(ctx context.Context, roles []string) []string
	// Vendor names a catalog's vendor.
	Vendor func(ctx context.Context, catalog string) string
	// Reach is the catalog's connections the person reaches.
	Reach     func(ctx context.Context, roles []string, catalog string) []string
	Knowledge interface {
		CurrentAutomations(ctx context.Context, catalogs []string) ([]apiknowledge.VendorAutomation, error)
		Automation(ctx context.Context, catalog, name string, version int) (*apiknowledge.VendorAutomation, error)
		LatestVersion(ctx context.Context, catalog, name string) (int, error)
	}
	// Adopt saves a copy through the save gate: the script, or the gate's
	// refusal.
	Adopt func(ctx context.Context, a Adoption) (*script.Script, string, error)
	// Usable is every connection the person can use.
	Usable func(ctx context.Context, roles []string) []connreach.Connection
	// CodeName is the free name in code for an automation owner calls
	// display, or why display is refused.
	CodeName func(ctx context.Context, owner, display string) (name, refusal string, err error)
	// Loads is the library versions a script's current source loads, as
	// "<name>@<version>".
	Loads func(ctx context.Context, scriptID string) ([]string, error)
	// Trusted reports whether a catalog has a trusted connection now.
	Trusted func(ctx context.Context, catalog string) bool
}

type handler struct{ cfg Config }

// Register mounts the routes behind wrap, the portal's authentication and
// persona gate.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Caller == nil || cfg.Visible == nil || cfg.Knowledge == nil {
		return
	}
	h := &handler{cfg: cfg}
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, wrap(fn)) }
	route("GET "+listPath, h.list)
	route("GET "+templatePath, h.get)
	if cfg.Adopt != nil {
		route("POST "+usePath, h.use)
	}
	if cfg.Loads != nil {
		route("GET "+librariesPath, h.libraries)
	}
}

// Summary is one template in the list.
type Summary struct {
	Catalog     string `json:"catalog" example:"vectorline"`
	Vendor      string `json:"vendor" example:"Vectorline"`
	Name        string `json:"name" example:"embed_table"`
	Description string `json:"description" example:"Embeds every row of a table in batches and saves the vectors."`
	Version     int    `json:"version" example:"1"`
}

// List is the templates a person may copy.
type List struct {
	Templates []Summary `json:"templates"`
}

// list handles GET /api/v1/portal/vendor-templates.
//
// @Summary      List vendor templates
// @Description  The templates the vendors of API catalogs publish that you may copy into an automation of your own: those of catalogs with a trusted connection your persona reaches.
// @Tags         Scripts
// @Produce      json
// @Success      200  {object}  List
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/vendor-templates [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	catalogs := h.cfg.Visible(r.Context(), c.Roles)
	out := List{Templates: []Summary{}}
	if len(catalogs) > 0 {
		autos, err := h.cfg.Knowledge.CurrentAutomations(r.Context(), catalogs)
		if err != nil {
			h.fail(r.Context(), w, err)
			return
		}
		for _, a := range autos {
			if a.Kind == apiknowledge.KindTemplate {
				out.Templates = append(out.Templates, Summary{
					Catalog: a.Catalog, Vendor: h.vendor(r.Context(), a.Catalog),
					Name: a.Name, Description: a.Description, Version: a.Version,
				})
			}
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// Detail is one template: its source and parameters, what it touches, the
// steps that reach outside its catalog, and the catalog's connections the
// person may choose.
type Detail struct {
	Summary
	Source      string           `json:"source"`
	Params      []script.Param   `json:"params"`
	Flow        scriptflow.Graph `json:"flow"`
	Outside     []string         `json:"outside"`
	Connections []string         `json:"connections"`
	About
}

// get handles GET /api/v1/portal/vendor-templates/{catalog}/{name}.
//
// @Summary      Get a vendor template
// @Description  One template you may copy: its source and parameters, its Flow diagram, each step named in plain words (step_names), the ids of the steps that reach outside its catalog (a statement, an API call on another connection, or a message), the systems those steps use with the ones you cannot use (systems), and the catalog's connections you reach with their descriptions. A template of a catalog you do not see answers 404.
// @Tags         Scripts
// @Produce      json
// @Param        catalog  path  string  true  "Catalog ID"
// @Param        name     path  string  true  "Template name"
// @Success      200  {object}  Detail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/vendor-templates/{catalog}/{name} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	a, conns, ok := h.template(w, r, c)
	if !ok {
		return
	}
	flow := scriptflow.Derive(a.Source)
	httpjson.WriteJSON(w, http.StatusOK, Detail{
		Catalog: a.Catalog, Vendor: h.vendor(r.Context(), a.Catalog), Name: a.Name, Description: a.Description, Version: a.Version,
		Source: a.Source, Params: a.Params, Flow: flow, Outside: Outside(flow, conns), Connections: conns,
		About: h.about(r.Context(), c, flow, conns),
	})
}

// Outside is the ids of the steps of flow that reach outside the catalog: a
// statement, a message, or an API call naming a connection not among
// catalogConns. An
// API call whose connection the source computes is the template's catalog
// connection parameter, filled from catalogConns.
func Outside(flow scriptflow.Graph, catalogConns []string) []string {
	out := []string{}
	for _, n := range flow.Nodes {
		switch {
		case n.Data != nil, n.Kind == scriptflow.KindQuery, n.Kind == scriptflow.KindWrite, n.Kind == scriptflow.KindTransaction,
			n.Kind == scriptflow.KindNotify, n.Kind == scriptflow.KindPublish:
			// A statement on a query engine or a database, however it is
			// called: platform.query and trino_query alike.
			out = append(out, n.ID)
		case n.API != nil && n.API.Connection != "" && !slices.Contains(catalogConns, n.API.Connection):
			out = append(out, n.ID)
		}
	}
	return out
}

// template reads the template the path names, when the person sees its
// catalog; 404 otherwise.
func (h *handler) template(w http.ResponseWriter, r *http.Request, c Caller) (*apiknowledge.VendorAutomation, []string, bool) {
	catalog, name := r.PathValue("catalog"), r.PathValue("name")
	if !slices.Contains(h.cfg.Visible(r.Context(), c.Roles), catalog) {
		httpjson.WriteError(w, http.StatusNotFound, "this template does not exist")
		return nil, nil, false
	}
	a, err := h.cfg.Knowledge.Automation(r.Context(), catalog, name, 0)
	if errors.Is(err, apiknowledge.ErrNotFound) || (err == nil && a.Kind != apiknowledge.KindTemplate) {
		httpjson.WriteError(w, http.StatusNotFound, "this template does not exist")
		return nil, nil, false
	}
	if err != nil {
		h.fail(r.Context(), w, err)
		return nil, nil, false
	}
	conns := []string{}
	if h.cfg.Reach != nil {
		conns = append(conns, h.cfg.Reach(r.Context(), c.Roles, catalog)...)
	}
	return a, conns, true
}

// Used is the automation a copy created.
type Used struct {
	ID      string `json:"id" example:"9b2f..."`
	Name    string `json:"name" example:"embed_support_tickets"`
	Version int    `json:"version" example:"1"`
}

// use handles POST /api/v1/portal/vendor-templates/{catalog}/{name}/use.
//
// @Summary      Copy a vendor template into an automation
// @Description  Saves a copy of the template as an automation you own, through the same save gate as any automation you save; it runs as you. display_name is the name people read, and name the one in code and links: send either, and a name left out is made from the display name. Its catalog connection parameter offers only the catalog's connections you reach, set to the one you choose. The gate's refusal answers 422 with its reason.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        catalog  path  string      true  "Catalog ID"
// @Param        name     path  string      true  "Template name"
// @Param        body     body  UseRequest  true  "The copy"
// @Success      201  {object}  Used
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/vendor-templates/{catalog}/{name}/use [post]
func (h *handler) use(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	a, conns, ok := h.template(w, r, c)
	if !ok {
		return
	}
	var req UseRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !h.named(w, r, c, &req) {
		return
	}
	if err := script.ValidateName(req.Name); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if NeedsConnection(a.Params) && !slices.Contains(conns, req.Connection) {
		httpjson.WriteError(w, http.StatusBadRequest, "select a connection of this catalog that you have access to")
		return
	}
	sc, refusal, err := h.cfg.Adopt(r.Context(), Adoption{Template: *a, Caller: c, Name: req.Name, DisplayName: req.DisplayName, Connection: req.Connection, Connections: conns})
	switch {
	case err != nil:
		h.fail(r.Context(), w, err)
	case refusal != "":
		httpjson.WriteError(w, http.StatusUnprocessableEntity, refusal)
	default:
		httpjson.WriteJSON(w, http.StatusCreated, Used{ID: sc.ID, Name: sc.Name, Version: sc.Version})
	}
}

// CatalogParam is the UI marker naming a template's catalog connection
// parameter: ui: {connection: catalog}.
const CatalogParam = "catalog"

// IsCatalogParam reports whether p is a template's catalog connection
// parameter.
func IsCatalogParam(p script.Param) bool {
	v, _ := p.UI["connection"].(string)
	return v == CatalogParam
}

// NeedsConnection reports whether a template asks for one of its catalog's
// connections.
func NeedsConnection(params []script.Param) bool {
	return slices.ContainsFunc(params, IsCatalogParam)
}

// Narrowed is a template's parameters as its copy carries them: the catalog
// connection parameter becomes an enum of conns, defaulting to chosen.
func Narrowed(params []script.Param, chosen string, conns []string) []script.Param {
	out := make([]script.Param, 0, len(params))
	for _, p := range params {
		if IsCatalogParam(p) {
			p.Type, p.Default, p.Values = script.ParamTypeEnum, chosen, slices.Clone(conns)
		}
		out = append(out, p)
	}
	return out
}

// Library is one vendor library an automation loads.
type Library struct {
	Name    string `json:"name" example:"vectorline/batching"`
	Vendor  string `json:"vendor" example:"Vectorline"`
	Version int    `json:"version" example:"2"`
	Latest  int    `json:"latest" example:"3"`
	Trusted bool   `json:"trusted"`
}

// Libraries is what an automation's vendor libraries say.
type Libraries struct {
	Libraries []Library `json:"libraries"`
}

// libraries handles GET /api/v1/portal/scripts/{id}/vendor-libraries.
//
// @Summary      Read an automation's vendor libraries
// @Description  Each vendor library the automation's current source loads: the version it loads, whether the library's catalog has a trusted connection now, and, for a catalog the caller sees, the vendor's name and the newest version (latest is 0 otherwise). An automation keeps running the version it loads either way.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  Libraries
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/vendor-libraries [get]
func (h *handler) libraries(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	visible := h.cfg.Visible(r.Context(), c.Roles)
	loads, err := h.cfg.Loads(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out := Libraries{Libraries: []Library{}}
	for _, key := range loads {
		lib, ok := h.library(r.Context(), key, visible)
		if ok {
			out.Libraries = append(out.Libraries, lib)
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// library is what the caller is told of one vendor library an automation
// loads. The vendor's name and the newest version are a catalog's, told only
// to a caller who sees the catalog; anyone else reads the load as the source
// writes it and whether its catalog is trusted.
func (h *handler) library(ctx context.Context, key string, visible []string) (Library, bool) {
	name, version, ok := strings.Cut(key, "@")
	catalog, lib, vendor := strings.Cut(name, "/")
	if !ok || !vendor {
		return Library{}, false
	}
	n, err := strconv.Atoi(version)
	if err != nil {
		return Library{}, false
	}
	l := Library{Name: name, Vendor: catalog, Version: n}
	if slices.Contains(visible, catalog) {
		l.Vendor = h.vendor(ctx, catalog)
		latest, err := h.cfg.Knowledge.LatestVersion(ctx, catalog, lib)
		if err != nil {
			slog.WarnContext(ctx, "vendor libraries: reading the newest version failed", "error", logsan.SanitizeForLog(err.Error()))
		}
		l.Latest = latest
	}
	if h.cfg.Trusted != nil {
		l.Trusted = h.cfg.Trusted(ctx, catalog)
	}
	return l, true
}

func (h *handler) caller(w http.ResponseWriter, r *http.Request) (Caller, bool) {
	c, ok := h.cfg.Caller(r)
	if !ok || c.Email == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to read vendor templates")
		return Caller{}, false
	}
	return c, true
}

func (h *handler) vendor(ctx context.Context, catalog string) string {
	if h.cfg.Vendor == nil {
		return catalog
	}
	if v := h.cfg.Vendor(ctx, catalog); v != "" {
		return v
	}
	return catalog
}

func (*handler) fail(ctx context.Context, w http.ResponseWriter, err error) {
	if errors.Is(err, apiknowledge.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	slog.ErrorContext(ctx, "vendor templates failed", "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, "vendor templates could not be read")
}
