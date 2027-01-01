// Package apphttp serves applications on the portal (#2411, #2412): the
// listing, an application's parts, releases and what each changed, and the
// actions the manage_application tool takes, through the same service and
// under the same rules. Everyone signed in reads; an application's owner and
// administrators edit it; administrators release, roll back, export and
// import, and the owner has the first environment of two or more (#3753).
// Every write is audited as a manage_application call from the
// portal.
package apphttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appanswer"
	"github.com/txn2/mcp-data-platform/internal/application/appaudit"
	"github.com/txn2/mcp-data-platform/internal/application/appbundle"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/apptool"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epaddr"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/pgmigration"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Prefix opens every route.
const Prefix = "/api/v1/portal/applications"

// pathApp is the application path parameter, and keyApplication the audit
// parameter naming it.
const (
	pathApp        = "app"
	keyApplication = "application"
)

// maxBody bounds a request body.
const maxBody = 1 << 20

// Config is what the routes use.
type Config struct {
	Service *appsvc.Service
	// Bundles exports and imports; nil refuses both. The portal downloads a
	// bundle and uploads one, where the tool writes and reads a managed
	// resource.
	Bundles Bundles
	// Actor is who made a request, nil for none.
	Actor func(r *http.Request) *application.Actor
	Audit middleware.AuditLogger
	// Databases lists the application database connections a request's
	// caller reaches and their schemas (#2491); nil leaves the route
	// unmounted.
	Databases func(r *http.Request, actor application.Actor) []DatabaseChoice
	// ViewAsset reports whether a request's caller opens an asset, which an
	// asset part's name is told only to (#2527); nil tells it to no one but
	// administrators.
	ViewAsset appsvc.AssetViewer
	// Endpoints is, by environment, the endpoints each environment of an
	// application serves and every URL each answers at (#2822); nil answers
	// every environment with none.
	Endpoints func(ctx context.Context, a *application.Application) map[string][]epaddr.Endpoint
	// Renamer renames applications (#2875); nil refuses a rename and leaves
	// its preview unmounted.
	Renamer *apprename.Renamer
	// Secrets is the Secrets panel (#3116); nil leaves it unmounted.
	Secrets Secrets
}

// DatabasesPath is the route the New application dialog fills its
// connection and schema choices from. It is beside Prefix, not under it, so
// no application's name is shadowed by it.
const DatabasesPath = "/api/v1/portal/application-databases"

// DatabaseChoice is one application database connection the caller reaches,
// with the schemas it holds.
type DatabaseChoice struct {
	Connection  string         `json:"connection" example:"orders"`
	Description string         `json:"description,omitempty"`
	Schemas     []SchemaChoice `json:"schemas"`
	// Problem says the schemas could not be read, empty when they were. It
	// never repeats the database's error, which can name its address.
	Problem string `json:"problem,omitempty"`
}

// SchemaChoice is one schema of a connection, and the application holding
// it, if any: a schema is held by one application.
type SchemaChoice struct {
	Name   string `json:"name" example:"shop"`
	HeldBy string `json:"held_by,omitempty" example:"shop"`
}

// databasesResponse is the dialog's choices.
type databasesResponse struct {
	Connections []DatabaseChoice `json:"connections"`
}

// Bundles assembles a release's bundle and imports one.
type Bundles interface {
	Bundle(ctx context.Context, actor application.Actor, ref string, release int) (*appbundle.Bundle, error)
	ImportBundle(ctx context.Context, actor application.Actor, bundle *appbundle.Bundle, mapping map[string]string) (*appbundle.Imported, error)
}

type handler struct{ cfg Config }

// Register mounts the routes behind wrap, the portal's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Service == nil || cfg.Actor == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+Prefix, wrap(http.HandlerFunc(h.list)))
	mux.Handle("POST "+Prefix, wrap(http.HandlerFunc(h.create)))
	mux.Handle("POST "+Prefix+"/import", wrap(http.HandlerFunc(h.importBundle)))
	mux.Handle("GET "+Prefix+"/{app}", wrap(http.HandlerFunc(h.get)))
	mux.Handle("PATCH "+Prefix+"/{app}", wrap(http.HandlerFunc(h.update)))
	mux.Handle("DELETE "+Prefix+"/{app}", wrap(http.HandlerFunc(h.remove)))
	mux.Handle("POST "+Prefix+"/{app}/parts", wrap(http.HandlerFunc(h.addPart)))
	mux.Handle("GET "+Prefix+"/{app}/candidates", wrap(http.HandlerFunc(h.candidates)))
	mux.Handle("DELETE "+Prefix+"/{app}/parts/{kind}/{id}", wrap(http.HandlerFunc(h.removePart)))
	mux.Handle("PATCH "+Prefix+"/{app}/parts/site/{id}", wrap(http.HandlerFunc(h.setPartMode)))
	mux.Handle("POST "+Prefix+"/{app}/release", wrap(http.HandlerFunc(h.release)))
	mux.Handle("POST "+Prefix+"/{app}/rollback", wrap(http.HandlerFunc(h.rollback)))
	mux.Handle("GET "+Prefix+"/{app}/export", wrap(http.HandlerFunc(h.export)))
	mux.Handle("GET "+Prefix+"/{app}/diagram", wrap(http.HandlerFunc(h.diagram)))
	h.mountEnvironments(mux, wrap)
	h.mountIdentity(mux, wrap)
	h.mountRename(mux, wrap)
	h.mountSecrets(mux, wrap)
	if cfg.Databases != nil {
		mux.Handle("GET "+DatabasesPath, wrap(http.HandlerFunc(h.databases)))
	}
}

// importRequest is an uploaded bundle and the names it is mapped with.
type importRequest struct {
	Bundle *appbundle.Bundle `json:"bundle"`
	Map    map[string]string `json:"map"`
}

func (h *handler) actor(w http.ResponseWriter, r *http.Request) (application.Actor, bool) {
	return ActorOf(w, r, h.cfg.Actor)
}

// ActorOf is who makes a request, answered 401 for no one.
func ActorOf(w http.ResponseWriter, r *http.Request, who func(*http.Request) *application.Actor) (application.Actor, bool) {
	a := who(r)
	if a == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to use applications")
		return application.Actor{}, false
	}
	actor := *a
	// A request a tool call made to the platform's own API is an agent's
	// (#2706): its promote and rollback wait on a person like the tool's.
	actor.Agent, actor.Run = selfcall.ByTool(r.Context()), selfcall.ByRun(r.Context())
	return actor, true
}

func decode[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var req T
	if r.Body == nil || r.ContentLength == 0 {
		return req, true
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	return req, true
}

// migrationProblem is a release, promotion, rollback or import refused for a
// migration the database refuses, with what the database said of it.
type migrationProblem struct {
	httpjson.ProblemDetail
	Failure *pgmigration.Failure `json:"failure,omitempty"`
	// StaysApplied are the versions applied before the failure that could not
	// be reverted, [] for none; absent when the migrations were being
	// reverted.
	StaysApplied *[]int `json:"stays_applied,omitempty"`
}

// migrationRefused is err as a migrationProblem, false when no migration
// failed. Its words are for the person making the request: the audit row and
// the log read err.Error(), which holds none of them (#3180).
func migrationRefused(err error) (migrationProblem, bool) {
	f := postgreskit.MigrationFailureOf(err)
	if f == nil {
		return migrationProblem{}, false
	}
	p := migrationProblem{ProblemDetail: httpjson.Problem(appanswer.Status(err), err.Error()), Failure: f}
	if applying, ok := errors.AsType[*appschema.FailedError](err); ok {
		left := append([]int{}, applying.Left...)
		p.StaysApplied = &left
	}
	return p, true
}

// releaseProblem is a release refused: for a migration, for its sites, or for
// anything else, which has only the sentence.
type releaseProblem struct {
	migrationProblem
	// CanForce is whether the same request with force releases anyway. It and
	// Sites are there when type ends in site-contract or site-not-ready.
	CanForce *bool                     `json:"can_force,omitempty"`
	Sites    []application.RefusedSite `json:"sites,omitempty"`
}

func siteRefused(code int, e *application.SiteRefusedError) releaseProblem {
	detail := httpjson.Problem(code, e.Msg)
	detail.Type = httpjson.ProblemTypePrefix + e.Code
	return releaseProblem{ProblemDetail: detail, CanForce: &e.CanForce, Sites: e.Sites}
}

func (*handler) answer(w http.ResponseWriter, v any, err error) { Answer(w, v, err) }

// Answer writes v, or err with the status and the words every application
// route answers it with.
func Answer(w http.ResponseWriter, v any, err error) {
	if err != nil {
		code := appanswer.Status(err)
		if p, ok := migrationRefused(err); ok {
			httpjson.WriteProblem(w, code, p)
			return
		}
		if site, ok := errors.AsType[*application.SiteRefusedError](err); ok {
			httpjson.WriteProblem(w, code, siteRefused(code, site))
			return
		}
		appanswer.Error(w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, v)
}

// record audits one write as a manage_application call from the portal.
// Best-effort: a failed write is warned and the request stands.
func (h *handler) record(r *http.Request, actor application.Actor, command string, params map[string]any, opErr error) {
	appaudit.Record(h.cfg.Audit, appaudit.Act{Request: r, Actor: actor, Command: command, Params: params, Err: opErr})
}

// Paging of the list: how many applications a page holds when the request
// does not say, and the most it may ask for.
const (
	defaultPage = 100
	maxPage     = 500
)

// errPaging is a paging parameter the list cannot read, named.
func errPaging(name, value string, least int) error {
	return fmt.Errorf("query parameter %s is %q: it must be a whole number, %d or more", name, value, least)
}

// wholeParam is a whole-number query parameter, def when the request does not
// carry it. One that is not a whole number of at least least is refused by
// name, so a page never silently starts somewhere the caller did not ask.
func wholeParam(q url.Values, name string, def, least int) (int, error) {
	if !q.Has(name) {
		return def, nil
	}
	v := q.Get(name)
	n, err := strconv.Atoi(v)
	if err != nil || n < least {
		return 0, errPaging(name, v, least)
	}
	return n, nil
}

// paging is the page a list request asks for.
func paging(q url.Values) (limit, offset int, err error) {
	if limit, err = wholeParam(q, "limit", defaultPage, 1); err != nil {
		return 0, 0, err
	}
	if offset, err = wholeParam(q, "offset", 0, 0); err != nil {
		return 0, 0, err
	}
	return min(limit, maxPage), offset, nil
}

// list answers one page of the applications.
//
// @Summary      List applications
// @Description  The applications on the deployment, by name, a page at a time. total is how many there are in all; ask again with offset advanced by the number returned until offset reaches it. Each carries part_count, how many parts it has, and not the parts themselves, which GET /portal/applications/{app} returns, and counts of what its status reports: problems, findings that would refuse a release, parts with unreleased changes and pending migrations per environment. counts.known is false when they could not be read in time. Readable by everyone signed in.
// @Param        limit   query  integer  false  "How many applications to return, at most 500"  default(100)  minimum(1)
// @Param        offset  query  integer  false  "How many applications to skip, by name"        default(0)    minimum(0)
// @Failure      400  {object}  httpjson.ProblemDetail  "limit or offset is not a whole number, or is negative"
// @Success      200  {object}  listResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.actor(w, r); !ok {
		return
	}
	limit, offset, err := paging(r.URL.Query())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	apps, total, err := h.cfg.Service.Page(r.Context(), limit, offset)
	h.answer(w, listResponse{Applications: apps, Total: total}, err)
}

// create makes an application owned by the caller.
//
// @Summary      Create an application
// @Description  Creates an application owned by the caller. connection and schema name the application database schema whose migrations a release applies; both or neither.
// @Accept       json
// @Param        body  body  createRequest  true  "The application"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications [post]
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[createRequest](w, r)
	if !ok || !ok2 {
		return
	}
	a, err := h.cfg.Service.Create(r.Context(), actor, application.Application{
		Name: req.Name, Description: req.Description, Connection: req.Connection, Schema: req.Schema,
		Environments: environmentsNamed(req.Environments),
	})
	h.record(r, actor, apptool.CmdCreate, map[string]any{"name": req.Name}, err)
	h.answer(w, a, err)
}

// databases answers the connection and schema choices of a new application.
//
// @Summary      List the databases an application may hold a schema of
// @Description  The application database connections (kind appdb) the caller's persona reaches, each with its schemas and the application holding each, if any. The New application dialog chooses from it; a schema another application holds cannot be chosen.
// @Success      200  {object}  databasesResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/application-databases [get]
func (h *handler) databases(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	choices := h.cfg.Databases(r, actor)
	if choices == nil {
		choices = []DatabaseChoice{}
	}
	httpjson.WriteJSON(w, http.StatusOK, databasesResponse{Connections: choices})
}

// listResponse is one page of the applications.
type listResponse struct {
	Applications []applisting.Listed `json:"applications"`
	// Total is how many applications there are in all.
	Total int `json:"total" example:"30"`
}

// createRequest, updateRequest, partRequest, releaseRequest and
// keyPartID is the audit parameter naming a part.
const keyPartID = "part_id"

// rollbackRequest are the documented forms of request.
type (
	createRequest struct {
		Name        string `json:"name" example:"shop" validate:"required"`
		Description string `json:"description" example:"The storefront, its API and its orders"`
		Connection  string `json:"connection" example:"orders"`
		Schema      string `json:"schema" example:"shop"`
		// Environments are the application's environments in promotion
		// order (#2696); one, prod, when omitted.
		Environments []string `json:"environments,omitempty" example:"dev,prod"`
	}
	updateRequest struct {
		// Description is the application's description; omitted leaves it.
		Description *string `json:"description,omitempty"`
		OwnerEmail  string  `json:"owner_email"`
		// RenameTo renames the application (#2875); omitted keeps its name.
		RenameTo string `json:"rename_to,omitempty" example:"orders-portal"`
		// ContractVersion sets the contract the application declares
		// (#2679); omitted leaves it.
		ContractVersion *int `json:"contract_version,omitempty" example:"3"`
	}
	partRequest struct {
		Kind string `json:"kind" example:"script"`
		ID   string `json:"id" example:"5b0c2f3e-0000-0000-0000-000000000000"`
		// ReleaseMode is a site part's, linked (the default) or coupled
		// (#2679).
		ReleaseMode string `json:"release_mode,omitempty" example:"linked"`
	}
	partModeRequest struct {
		ReleaseMode string `json:"release_mode" example:"coupled"`
	}
	releaseRequest struct {
		Note string `json:"note"`
		// MoveSites are site parts this release moves besides the coupled
		// ones (#2679).
		MoveSites []string `json:"move_sites,omitempty" example:"store-web/prod"`
		// Contract is the contract version the release declares.
		Contract *int `json:"contract,omitempty" example:"4"`
		// Force releases over a site part that does not accept the contract.
		Force bool `json:"force,omitempty"`
	}
	rollbackRequest struct {
		ToRelease int `json:"to_release" example:"2"`
		// Running is the release that ran when it was looked at. When another
		// one runs now, nothing is rolled back.
		Running int `json:"running,omitempty" example:"3"`
		// Reverts is the migrations the preview showed. When another one would
		// be taken back, nothing is rolled back. Without it none is compared.
		Reverts []int `json:"reverts,omitempty" example:"7"`
	}
)

func (r rollbackRequest) back() application.Back {
	return application.Back{To: r.ToRelease, Running: r.Running, Reverts: r.Reverts}
}

// detail is an application's page: where it stands, each part as the
// caller reads it, and its releases.
type detail struct {
	*appsvc.Status
	// Parts is each part with its name and the facts its row describes,
	// in the order application.parts lists them (#2527).
	Parts    []appsvc.PartView     `json:"parts"`
	Releases []application.Release `json:"releases"`
	// Endpoints is, by environment name, the endpoints that environment
	// serves and every URL each answers at (#2822): every environment is
	// present, with an empty list when the application holds no endpoint.
	Endpoints map[string][]epaddr.Endpoint `json:"endpoints"`
}

// get answers an application's page.
//
// @Summary      Read an application
// @Description  An application by name or id: its parts (parts names each one, the facts its row is described with, its newest version and its state: ok, deleted, or not_visible for an asset the caller cannot open, whose name is not told), the endpoints each environment serves (endpoints, by environment name: each endpoint's name, script, methods, auth mode, path template and every URL it answers at there, the platform host, the application's page origin and domains for the last environment, and each site environment part of the environment's name; an empty list for an environment when the application holds no endpoint), its current release, what a release now would change (pending), its schema part (schema: its migration version, the version the current release recorded, the pending migrations, and the role its scripts log in as), the parts a release would refuse (problems), and its releases newest first with what each changed.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  detail
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	st, err := h.cfg.Service.StatusOf(r.Context(), r.PathValue(pathApp))
	if err != nil {
		h.answer(w, nil, err)
		return
	}
	parts := h.cfg.Service.MarkWaiting(r.Context(), st.Application, h.cfg.Service.Describe(r.Context(), actor, st.Application.Parts, h.cfg.ViewAsset))
	rels, err := h.cfg.Service.Store.Releases(r.Context(), st.Application.ID)
	h.answer(w, detail{Status: st, Parts: parts, Releases: rels, Endpoints: h.endpoints(r.Context(), st.Application)}, err)
}

// endpoints is what an application's environments serve, every environment
// present.
func (h *handler) endpoints(ctx context.Context, a *application.Application) map[string][]epaddr.Endpoint {
	if h.cfg.Endpoints != nil {
		return h.cfg.Endpoints(ctx, a)
	}
	return epaddr.ForApplication(ctx, epaddr.Source{}, a)
}

// candidates answers the parts the caller may add to an application.
//
// @Summary      Search parts to add to an application
// @Description  The scripts and site environments the caller owns (every one for an administrator) and, for an administrator, the webhook sources, whose name contains q, at most 50 of each kind. A part already in this application is left out; one in another application carries that application, and adding it is refused. kind (script, site, source) narrows the list; counts are for every kind. For the application's owner and administrators.
// @Param        app   path   string  true   "Application name or id"
// @Param        q     query  string  false  "Text the name contains"
// @Param        kind  query  string  false  "script, site or source"
// @Success      200  {object}  appcandidates.Candidates
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/candidates [get]
func (h *handler) candidates(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && !application.ValidKind(kind) {
		h.answer(w, nil, &appsvc.RefusedError{Msg: "kind: one of script, asset, source"})
		return
	}
	out, err := h.cfg.Service.FindCandidates(r.Context(), actor, r.PathValue(pathApp), r.URL.Query().Get("q"), kind)
	h.answer(w, out, err)
}

// update writes the description and, for an administrator, the owner, and
// renames the application.
//
// @Summary      Update an application
// @Description  Writes the description (omitted leaves it). owner_email moves the application to another owner and is for administrators. rename_to renames it (#2875), for the owner and administrators: its id, parts, releases, environments, variables, schema and data stay, no release is made, and GET /portal/applications/{app}/rename?to= says first what moves with the name. A rename made through an agent of an application with an environment only people release into answers 409 APPROVAL_REQUIRED.
// @Accept       json
// @Param        app   path  string         true  "Application name or id"
// @Param        body  body  updateRequest  true  "What to change"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app} [patch]
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[updateRequest](w, r)
	if !ok || !ok2 {
		return
	}
	ref := r.PathValue(pathApp)
	if req.RenameTo != "" {
		renamed, err := h.rename(r, actor, ref, req.RenameTo)
		if err != nil {
			h.answer(w, nil, err)
			return
		}
		ref = renamed
	}
	a, err := h.cfg.Service.Update(r.Context(), actor, ref, req.Description, req.OwnerEmail)
	if err == nil && req.ContractVersion != nil {
		a, err = h.cfg.Service.SetContract(application.NextWrite(r.Context()), actor, ref, *req.ContractVersion)
	}
	h.record(r, actor, apptool.CmdUpdate, map[string]any{keyApplication: r.PathValue(pathApp), "contract_version": req.ContractVersion}, err)
	h.answer(w, a, err)
}

// remove deletes an application.
//
// @Summary      Delete an application
// @Description  Deletes the application and its releases. Its parts stay, and run and serve their newest versions again. For the owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  map[string]string
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app} [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	err := h.cfg.Service.Delete(r.Context(), actor, r.PathValue(pathApp))
	h.record(r, actor, apptool.CmdDelete, map[string]any{keyApplication: r.PathValue(pathApp)}, err)
	h.answer(w, map[string]any{"deleted": r.PathValue(pathApp)}, err)
}

// addPart adds a part.
//
// @Summary      Add a part to an application
// @Description  Adds a script (by id), a webhook source (by name), a site environment (kind site, by "<site>/<environment>"), or the application database schema (kind schema, by "<connection>/<schema>", or the schema alone when the caller reaches one application database connection). A part belongs to at most one application; the caller must own the part (a webhook source is added by an administrator). An asset can no longer be added; one that is a part already stays one. A schema is on an existing application database connection the caller's persona reaches; an application holds one schema, and adding it creates the database role the application's scripts log in as, which needs CREATEROLE on the connection's user. A script that reads or writes a schema another application holds is refused.
// @Accept       json
// @Param        app   path  string       true  "Application name or id"
// @Param        body  body  partRequest  true  "The part"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/parts [post]
func (h *handler) addPart(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[partRequest](w, r)
	if !ok || !ok2 {
		return
	}
	a, err := h.cfg.Service.AddPartMode(r.Context(), actor, r.PathValue(pathApp), application.Part{Kind: req.Kind, ID: req.ID, ReleaseMode: req.ReleaseMode})
	h.record(r, actor, apptool.CmdAddPart, map[string]any{keyApplication: r.PathValue(pathApp), "kind": req.Kind, keyPartID: req.ID, "release_mode": req.ReleaseMode}, err)
	h.answer(w, a, err)
}

// setPartMode changes a site part's release mode.
//
// @Summary      Set a site part's release mode
// @Description  Linked serves the site environment as a front end of the application and leaves it to the site's own promote and rollback; coupled also moves it one step with every release and returns it with every rollback (#2679). Moves nothing now. For the owner and administrators.
// @Accept       json
// @Param        app   path  string           true  "Application name or id"
// @Param        id    path  string           true  "The site part, \"<site>/<environment>\" escaped"
// @Param        body  body  partModeRequest  true  "The mode"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/parts/site/{id} [patch]
func (h *handler) setPartMode(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[partModeRequest](w, r)
	if !ok || !ok2 {
		return
	}
	id := r.PathValue("id")
	a, err := h.cfg.Service.SetPartMode(r.Context(), actor, r.PathValue(pathApp), id, req.ReleaseMode)
	h.record(r, actor, apptool.CmdSetPart, map[string]any{keyApplication: r.PathValue(pathApp), keyPartID: id, "release_mode": req.ReleaseMode}, err)
	h.answer(w, a, err)
}

// removePart removes a part.
//
// @Summary      Remove a part from an application
// @Description  Removes the part; it runs or serves its newest version again. Removing the schema drops the database role the application's scripts log in as and leaves the schema and its data; on a released application it is for administrators.
// @Param        app   path  string  true  "Application name or id"
// @Param        kind  path  string  true  "script, asset, source or schema"
// @Param        id    path  string  true  "The part's id, a webhook source's name, or the schema (\"<connection>/<schema>\" escaped, or the schema alone)"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/parts/{kind}/{id} [delete]
func (h *handler) removePart(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("id")
	a, err := h.cfg.Service.RemovePart(r.Context(), actor, r.PathValue(pathApp), kind, id)
	h.record(r, actor, apptool.CmdRemovePart, map[string]any{keyApplication: r.PathValue(pathApp), "kind": kind, keyPartID: id}, err)
	h.answer(w, a, err)
}

// release releases an application.
//
// @Summary      Release an application
// @Description  Applies the pending migrations and pins each script's and asset's newest version; from then on endpoints, schedules, events and runs execute the pinned script version and the portal serves the pinned asset version. A coupled site part moves one step; a linked one only when move_sites names it. A release whose contract a site part's release does not accept is refused naming it unless force is set, which the release records (#2679): the problem's type ends in site-contract, sites names each and can_force is true. A site with no release to move to is refused with a type ending in site-not-ready and can_force false, since there is nothing to pin. A part that cannot be pinned or a migration that fails refuses the release and changes nothing. For administrators, and for the owner of an application with two or more environments, without force (#3753): their migrations may change and read nothing outside the schema of the first environment, a site moves only when they manage it, and the release is refused while that environment shares its schema.
// @Accept       json
// @Param        app   path  string          true   "Application name or id"
// @Param        body  body  releaseRequest  false  "A note on the release"
// @Success      200  {object}  application.Release
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  releaseProblem
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/release [post]
func (h *handler) release(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[releaseRequest](w, r)
	if !ok || !ok2 {
		return
	}
	rel, err := h.cfg.Service.ReleaseWith(r.Context(), actor, r.PathValue(pathApp), appsvc.ReleaseOptions{
		Note: req.Note, MoveSites: req.MoveSites, Contract: req.Contract, Force: req.Force,
	})
	h.record(r, actor, apptool.CmdRelease, map[string]any{
		keyApplication: r.PathValue(pathApp), "move_sites": req.MoveSites, "contract": req.Contract, "force": req.Force,
	}, err)
	h.answer(w, rel, err)
}

// rollback restores an earlier release's pins.
//
// @Summary      Roll an application back
// @Description  Restores the pins of to_release, or of the release before the current one, and reverts the migrations the releases since applied when each has a down migration; the rollback records which it reverted or why it reverted none. A migration applied beside the releases is never taken back: 422 names it. With running and reverts, what was looked at, nothing is rolled back when another release runs now (409) or another migration would be taken back (422). While another move of the application runs: 409, and nothing is changed. It is the rollback of the last environment, for administrators; an agent's waits for a person where only people release (409 APPROVAL_REQUIRED).
// @Accept       json
// @Param        app   path  string           true   "Application name or id"
// @Param        body  body  rollbackRequest  false  "The release to restore"
// @Success      200  {object}  application.Release
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  migrationProblem
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/rollback [post]
func (h *handler) rollback(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[rollbackRequest](w, r)
	if !ok || !ok2 {
		return
	}
	rel, err := h.cfg.Service.RollbackShown(r.Context(), actor, r.PathValue(pathApp), "", req.back())
	h.record(r, actor, apptool.CmdRollback, map[string]any{keyApplication: r.PathValue(pathApp), "to_release": req.ToRelease}, err)
	h.answer(w, rel, err)
}

var errNoBundles = &appsvc.RefusedError{Msg: "this deployment cannot export or import applications: it has no managed resources"}

// export answers a release's bundle as a download (?release=, the current
// release when absent).
//
// @Summary      Export an application release
// @Description  Answers one release as a bundle to download: its migrations, script versions with their endpoint bindings and schedules, and asset versions, with the connections, secrets, webhook sources and bot checks they use named. A bundle carries no secret value, credential, data row, script state or run history. For administrators.
// @Param        app      path   string   true   "Application name or id"
// @Param        release  query  integer  false  "The release; the current one when absent"
// @Success      200  {object}  appbundle.Bundle
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/export [get]
func (h *handler) export(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	if h.cfg.Bundles == nil {
		h.answer(w, nil, errNoBundles)
		return
	}
	release, _ := strconv.Atoi(r.URL.Query().Get("release"))
	bundle, err := h.cfg.Bundles.Bundle(r.Context(), actor, r.PathValue(pathApp), release)
	h.record(r, actor, apptool.CmdExport, map[string]any{keyApplication: r.PathValue(pathApp), "release": release}, err)
	if err != nil {
		h.answer(w, nil, err)
		return
	}
	name := bundle.Application.Name + "-release-" + strconv.Itoa(bundle.Release) + ".json"
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	httpjson.WriteJSON(w, http.StatusOK, bundle)
}

// importBundle imports an uploaded bundle. The audit row names the
// application and the names it was mapped with, never the bundle's content.
//
// @Summary      Import an application bundle
// @Description  Imports an exported bundle: every connection, secret, webhook source and bot check it names must be mapped to one on this deployment (map), or nothing is written. Creates the application, or finds the one with its name, writes each part owned by the caller, and releases it. The schedules it adds are off (schedules_off says how many). left_out names the pages and sites of the bundle the application here does not have. The import approves nothing: forms_waiting names each form for people who are not signed in whose imported version waits for an approval, with the version to read and the approved one they are served until then. An import that stops after it wrote something answers a problem with imported, what it had made by then; importing the bundle again goes on from there. For administrators.
// @Accept       json
// @Param        body  body  importRequest  true  "The bundle and the names it is mapped with"
// @Success      200  {object}  appbundle.Imported
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  stoppedProblem
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/import [post]
func (h *handler) importBundle(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	var req importRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, appbundle.MaxBytes)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body: send {\"bundle\": <the exported bundle>, \"map\": {...}}")
		return
	}
	if h.cfg.Bundles == nil {
		h.answer(w, nil, errNoBundles)
		return
	}
	out, err := h.cfg.Bundles.ImportBundle(r.Context(), actor, req.Bundle, req.Map)
	params := map[string]any{"map": req.Map}
	if req.Bundle != nil {
		params["application"] = req.Bundle.Application.Name
		params["release"] = req.Bundle.Release
	}
	h.record(r, actor, apptool.CmdImport, params, err)
	if stopped, ok := errors.AsType[*appbundle.StoppedError](err); ok {
		answerStopped(w, stopped)
		return
	}
	h.answer(w, out, err)
}

// stoppedProblem is an import that stopped after it had made something
// (#3368): why, and what is there now.
type stoppedProblem struct {
	migrationProblem
	Imported *appbundle.Imported `json:"imported"`
}

func answerStopped(w http.ResponseWriter, stopped *appbundle.StoppedError) {
	p, ok := migrationRefused(stopped)
	if !ok {
		p = migrationProblem{ProblemDetail: httpjson.Problem(appanswer.Status(stopped), stopped.Error())}
	}
	httpjson.WriteProblem(w, p.Status, stoppedProblem{migrationProblem: p, Imported: stopped.Imported})
}
