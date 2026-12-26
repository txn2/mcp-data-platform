// Package apppages answers what the application pages of the portal ask for
// beside an application itself (#3366 to #3377): the list with its filters,
// whether a name is free, what put each environment where it is, what a move or
// the next release would do, the history of releases, what can be added, and
// the variables by name.
//
// An application is readable by everyone signed in. What only its owner and
// administrators read says so at its route.
package apppages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/applists"
	"github.com/txn2/mcp-data-platform/internal/application/apppages/applistpage"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Config is what the pages read.
type Config struct {
	DB      *sql.DB
	Service *appsvc.Service
	Actor   func(*http.Request) *application.Actor
	Audit   middleware.AuditLogger
	// Names is the full name of each address that has one.
	Names func(ctx context.Context, emails []string) (map[string]string, error)
	// NameHeld says whether an application or a site has a name.
	NameHeld func(ctx context.Context, name string) (application, site bool, err error)
	Schema   apppreview.Schema
	// Serves is the release a site's environment serves; nil without sites.
	Serves func(ctx context.Context, site, env string) (int, error)
	// Reaches is the connections the caller may use.
	Reaches func(ctx context.Context, actor application.Actor) []string
	// Origins are the addresses people open an environment at.
	Origins func(ctx context.Context, a *application.Application, env string) []string
}

// The routes. The first two are beside the applications, so no application's
// name is shadowed.
const (
	listPath       = "GET /api/v1/portal/application-list"
	namePath       = "GET /api/v1/portal/application-name-available"
	factsPath      = "GET /api/v1/portal/applications/{app}/environment-facts"
	previewPath    = "GET /api/v1/portal/applications/{app}/environments/{env}/preview"
	wholePath      = "GET /api/v1/portal/applications/{app}/rollback-preview"
	nextPath       = "GET /api/v1/portal/applications/{app}/next-release"
	releasesPath   = "GET /api/v1/portal/applications/{app}/releases/list"
	candidatesPath = "GET /api/v1/portal/applications/{app}/candidates/list"
	bulkPath       = "POST /api/v1/portal/applications/{app}/parts/bulk"
	varsPath       = "GET /api/v1/portal/applications/{app}/variables/list"
	varPath        = "PUT /api/v1/portal/applications/{app}/variables/{name}/values"
	varGonePath    = "DELETE /api/v1/portal/applications/{app}/variables/{name}/values"
)

type pages struct{ Config }

// Mount serves the pages' routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	p := &pages{cfg}
	mux.Handle(listPath, wrap(http.HandlerFunc(applistpage.Config{DB: cfg.DB, Service: cfg.Service, Actor: cfg.Actor, Names: cfg.Names}.List)))
	mux.Handle(namePath, wrap(http.HandlerFunc(p.nameAvailable)))
	mux.Handle(factsPath, wrap(http.HandlerFunc(p.facts)))
	mux.Handle(previewPath, wrap(http.HandlerFunc(p.preview)))
	mux.Handle(wholePath, wrap(http.HandlerFunc(p.previewWhole)))
	mux.Handle(nextPath, wrap(http.HandlerFunc(p.next)))
	mux.Handle(releasesPath, wrap(http.HandlerFunc(p.releases)))
	mux.Handle(candidatesPath, wrap(http.HandlerFunc(p.candidates)))
	mux.Handle(bulkPath, wrap(p.bulk(mux)))
	mux.Handle(varsPath, wrap(http.HandlerFunc(p.variables)))
	mux.Handle(varPath, wrap(http.HandlerFunc(p.saveVariable)))
	mux.Handle(varGonePath, wrap(http.HandlerFunc(p.deleteVariable)))
}

// opened is the application of the path and who reads it; false when the
// request is answered already.
func (p *pages) opened(w http.ResponseWriter, r *http.Request) (*application.Application, application.Actor, bool) {
	actor, ok := apphttp.ActorOf(w, r, p.Actor)
	if !ok {
		return nil, actor, false
	}
	a, err := p.Service.Find(r.Context(), r.PathValue("app"))
	if err != nil {
		apphttp.Answer(w, nil, err)
		return nil, actor, false
	}
	return a, actor, true
}

// asked is the list request of r, answered 400 when the list has no such
// filter.
func asked(w http.ResponseWriter, r *http.Request, fields listquery.Fields) (listquery.Request, bool) {
	req, err := listquery.Read(r, fields)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return req, false
	}
	return req, true
}

func (p *pages) previews() apppreview.Deps {
	return apppreview.Deps{
		Release: p.Service.Store.Release, Schema: p.Schema, Serves: p.Serves,
		Names: func(ctx context.Context, ids []string) (map[string]string, error) {
			return applists.Names(ctx, p.DB, ids)
		},
		Next: func(ctx context.Context, id string) (int, error) { return applists.Next(ctx, p.DB, id) },
	}
}

// answer is apphttp.Answer, a database that could not be read told as that.
func answer(w http.ResponseWriter, v any, err error) {
	if unread, ok := errors.AsType[*apppreview.UnreadError](err); ok {
		slog.Warn("application preview could not read the schema", "error", logsan.SanitizeForLog(unread.Unwrap().Error()))
		httpjson.WriteError(w, http.StatusServiceUnavailable, unread.Error())
		return
	}
	if refused, ok := errors.AsType[*application.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, refused.Error())
		return
	}
	apphttp.Answer(w, v, err)
}

// bulk adds or removes several parts, each through its own route.
//
// @Summary      Add or remove several parts of an application
// @Description  Adds (action add) or removes (action remove) up to 500 parts, each through its own route and with the caller's rights. An id is "<kind>:<id>": "script:5b0c...", "source:store-orders" or "site:store-web/prod". args.release_mode sets when the added sites move: coupled with every release, or linked separately. skipped says why a part was left out; the others are done.
// @Accept       json
// @Param        app   path  string            true  "Application name or id"
// @Param        body  body  bulkroute.Request  true  "The parts"
// @Success      200  {object}  bulkroute.Result
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/parts/bulk [post]
func (*pages) bulk(routes http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		app := r.PathValue("app")
		bulkroute.Handler(routes, map[string]bulkroute.Action{
			"add":    func(id string, args json.RawMessage) (bulkroute.Call, error) { return addCall(app, id, args) },
			"remove": func(id string, _ json.RawMessage) (bulkroute.Call, error) { return removeCall(app, id) },
		})(w, r)
	}
}
