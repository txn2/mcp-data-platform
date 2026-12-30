// Package pagehttp serves what the pages of projects read and do beside the
// project itself (#3584): the list, the header, the team and what a change to
// it would do.
package pagehttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/itemlist"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/project/projecthttp"
	"github.com/txn2/mcp-data-platform/internal/project/projectlist"
	"github.com/txn2/mcp-data-platform/internal/project/projectpages"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/team"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
)

const (
	base   = "/api/v1/portal/projects"
	pathID = "id"
)

// API serves the routes.
type API struct {
	Service *project.Service
	// Actor is the signed-in caller, false when there is none.
	Actor func(r *http.Request) (project.Actor, bool)
	// External reports whether an address is a person of an external persona.
	External func(ctx context.Context, email string) bool
	List     *projectlist.Lister
	Below    projectlist.Below
	Team     *team.Service
	// Work lists work items.
	Work *worklist.Service
	// Items lists what belongs to a project.
	Items *itemlist.Service
	// Links takes items out of a project.
	Links *linkundo.Service
	// Pages is what a project's Knowledge tab reads and changes, nil without a
	// knowledge store.
	Pages *projectpages.Service
	// Deleted is a deleted project, for someone who could open it, and
	// project.ErrNotFound for anyone else.
	Deleted func(ctx context.Context, actor project.Actor, id string) (*projectstore.Gone, error)
}

// Register mounts the routes behind wrap.
func (a *API) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+base+"/list", wrap(a.signedIn(a.list)))
	mux.Handle("GET "+base+"/{id}/header", wrap(a.signedIn(a.header)))
	mux.Handle("GET "+base+"/{id}/team", wrap(a.signedIn(a.team)))
	mux.Handle("GET "+base+"/{id}/people", wrap(a.signedIn(a.people)))
	mux.Handle("POST "+base+"/{id}/members", wrap(a.signedIn(a.addMembers)))
	mux.Handle("POST "+base+"/{id}/members/preview", wrap(a.signedIn(a.previewMembers)))
	mux.Handle("GET "+base+"/{id}/move-preview", wrap(a.signedIn(a.previewMove)))
	mux.Handle("GET "+base+"/{id}/items/list", wrap(a.signedIn(a.itemList)))
	mux.Handle("GET "+base+"/{id}/items/to-add", wrap(a.signedIn(a.toAdd)))
	mux.Handle("GET "+base+"/{id}/items/folders", wrap(a.signedIn(a.folders)))
	mux.Handle("POST "+base+"/{id}/items/take-out", wrap(a.signedIn(a.takeOut)))
	mux.Handle("GET "+base+"/{id}/work/list", wrap(a.signedIn(a.workList)))
	if a.Pages != nil {
		mux.Handle("GET "+base+"/{id}/pages/list", wrap(a.signedIn(a.pages)))
		mux.Handle("POST "+base+"/{id}/pages", wrap(a.signedIn(a.addPage)))
		mux.Handle("GET "+base+"/{id}/pages/{page}", wrap(a.signedIn(a.page)))
		mux.Handle("PUT "+base+"/{id}/pages/{page}", wrap(a.signedIn(a.savePage)))
		mux.Handle("DELETE "+base+"/{id}/pages/{page}", wrap(a.signedIn(a.deletePage)))
		mux.Handle("POST "+base+"/{id}/pages/{page}/move", wrap(a.signedIn(a.movePage)))
		mux.Handle("GET "+base+"/{id}/pages/{page}/versions/list", wrap(a.signedIn(a.pageVersions)))
		mux.Handle("GET "+base+"/{id}/pages/{page}/versions/{version}", wrap(a.signedIn(a.pageVersion)))
	}
	mux.Handle("GET /api/v1/portal/work/list", wrap(a.signedIn(a.everyWork)))
	mux.Handle("GET /api/v1/portal/work/summary", wrap(a.signedIn(a.workSummary)))
}

// signedIn gives a handler its caller, answering 401 when there is none.
func (a *API) signedIn(h func(w http.ResponseWriter, r *http.Request, actor project.Actor)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := a.Actor(r)
		if !ok {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		h(w, r, actor)
	})
}

// answer writes v or what went wrong.
func answer(w http.ResponseWriter, r *http.Request, v any, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	projecthttp.Answer(w, r, http.StatusOK, v, err)
}

// list handles GET /api/v1/portal/projects/list.
//
// @Summary      The list of projects
// @Description  The projects the caller sees, archived ones among them, a page at a time (#3315): each with its place, its Leads, how many people are on it, its open and late work and the attribute values the caller sees. In the order of the tree unless another is chosen. Every word of q has to be in the name, the key, the purpose, a Lead's name or an attribute value. filters counts what each value of a filter would show; attributes lists the attributes that are filters and orders too, and removed_filters the ones asked for that the caller does not have. All numbers count only projects the caller sees.
// @Tags         Projects
// @Produce      json
// @Param        q         query  string  false  "Search"
// @Param        f.status  query  []string  false  "active, archived"
// @Param        f.role    query  []string  false  "lead, member, viewer, or admin for an administrator who is not on the team"
// @Param        f.led     query  []string  false  "A Lead's address, or persona:<name>"
// @Param        f.parent  query  []string  false  "The id of the project above; empty for none, hidden for one the caller cannot open"
// @Param        f.late    query  []string  false  "yes: only projects with late work"
// @Param        f.a:<group>.<attribute>  query  []string  false  "An attribute's value; empty for not filled in; for a number, an amount or a day also two ends, as 100..200, an amount's currency after them"
// @Param        sort      query  string  false  "name, led, role, late, open, people, key, updated, opened (when the caller last opened it, those never opened last, the last changed first), purpose or a:<group>.<attribute>; a leading minus for the other direction"
// @Param        page      query  int     false  "From 1"
// @Param        per_page  query  int     false  "Up to 200"
// @Success      200  {object}  projectlist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/list [get]
func (a *API) list(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	page, err := a.List.List(r.Context(), actor, r)
	answer(w, r, page, err)
}

// HeaderView is what stands above every page of a project.
type HeaderView struct {
	*projectlist.Header
	// You is the caller's role and where it comes from.
	You team.You `json:"you"`
}

// GoneProblem is the answer for a project that was deleted.
type GoneProblem struct {
	httpjson.ProblemDetail
	projectstore.Gone
}

// header handles GET /api/v1/portal/projects/{id}/header.
//
// @Summary      The header of a project
// @Description  What stands above every page of a project (#3316): its row of the list, how many lines its own team has (team, a persona being one, as its page lists them), the projects below it, how many levels it takes, and the caller's role with the line it comes from. A project that was deleted answers 410 with its name, who deleted it and when, to the people who could open it; to anyone else it is 404, as one that never was.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  HeaderView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      410  {object}  GoneProblem
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/header [get]
func (a *API) header(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	ctx, id := project.WithReadMemo(r.Context()), r.PathValue(pathID)
	h, err := a.List.Header(ctx, actor, id, a.Service, a.Below)
	if errors.Is(err, project.ErrNotFound) {
		a.gone(w, r, actor, id)
		return
	}
	if err != nil {
		answer(w, r, nil, err)
		return
	}
	you, err := a.Team.You(ctx, actor, id)
	if err != nil {
		answer(w, r, nil, err)
		return
	}
	answer(w, r, HeaderView{Header: h, You: *you}, nil)
}

// gone answers for a project the caller does not open.
func (a *API) gone(w http.ResponseWriter, r *http.Request, actor project.Actor, id string) {
	g, err := a.Deleted(r.Context(), actor, id)
	if err != nil {
		answer(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	httpjson.WriteJSON(w, http.StatusGone, GoneProblem{
		Gone: *g,
		Type: httpjson.ProblemTypePrefix + "project-deleted", Title: http.StatusText(http.StatusGone), Status: http.StatusGone,
		Detail: "This project was deleted. The sites, assets and tables that were linked to it are not affected.",
	})
}
