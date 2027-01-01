// Package planhttp is the portal's routes for what is planned: the dates of a
// project (#3592), and the planned work and dates of a project's Timeline
// (#3594) and of a person's own (#3598).
package planhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/projecthttp"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	base   = "/api/v1/portal/projects/{id}"
	pathID = "id"
)

// API serves them.
type API struct {
	Dates   *projectdate.Service
	Planned *planned.Service
	// Actor is the signed-in caller.
	Actor func(ctx context.Context) (project.Actor, bool)
}

// Register mounts the routes behind wrap.
func (a *API) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	for pattern, serve := range map[string]func(http.ResponseWriter, *http.Request, project.Actor){
		"GET " + base + "/dates":                 a.dates,
		"POST " + base + "/dates":                a.addDate,
		"PATCH " + base + "/dates/{date}":        a.changeDate,
		"DELETE " + base + "/dates/{date}":       a.removeDate,
		"GET " + base + "/timeline/planned":      a.planned,
		"GET /api/v1/portal/my-timeline/planned": a.myPlanned,
	} {
		mux.Handle(pattern, wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor, ok := a.Actor(r.Context())
			if !ok {
				httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			serve(w, r, actor)
		})))
	}
}

// answer writes v, or the answer to err.
func answer(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	switch {
	case errors.Is(err, projectdate.ErrDeleted):
		httpjson.WriteError(w, http.StatusNotFound, "This date was deleted.")
	case errors.Is(err, projectdate.ErrNotThere):
		httpjson.WriteError(w, http.StatusNotFound, "There is no such date in this project.")
	case basedon.Write(w, err):
	default:
		projecthttp.Answer(w, r, status, v, err)
	}
}

// dates handles GET /api/v1/portal/projects/{id}/dates.
//
// @Summary      A project's dates
// @Description  The days and ranges the work of a project is planned around, by day (#3592), with those of the projects above it that the caller opens: each says which project it is of, and is changed there. link is the epic, the work item or the page it is about, and is left out once that is gone.
// @Tags         Projects
// @Produce      json
// @Param        id   path      string  true  "Project id"
// @Success      200  {object}  projectdate.List
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/dates [get]
func (a *API) dates(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	list, err := a.Dates.List(r.Context(), actor, r.PathValue(pathID))
	answer(w, r, http.StatusOK, list, err)
}

// addDate handles POST /api/v1/portal/projects/{id}/dates.
//
// @Summary      Add a date to a project
// @Description  Adds a day, or a range with its last day (Member or Lead; #3592). A last day before the first is refused, naming both. link names an epic or a work item by its reference or id, or a page by its id, all of this project. undo takes the date off again for a few minutes.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path      string             true  "Project id"
// @Param        body  body      projectdate.Input  true  "The date: a name of at most 120 characters and its first day are required"
// @Success      201   {object}  projectdate.Saved
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/dates [post]
func (a *API) addDate(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in projectdate.Input
	if !projecthttp.Decode(w, r, &in) {
		return
	}
	saved, err := a.Dates.Add(r.Context(), actor, r.PathValue(pathID), in)
	answer(w, r, http.StatusCreated, saved, err)
}

// changeDate handles PATCH /api/v1/portal/projects/{id}/dates/{date}.
//
// @Summary      Change a date of a project
// @Description  Changes what the body holds (Member or Lead; #3592): what is left out stays, and "" clears the last day, the note and the link. A date of a project above is changed there. With base_version, a change made since is refused (409) with who made it. undo puts back what it was for a few minutes, while nobody has changed it again.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path      string             true  "Project id"
// @Param        date  path      string             true  "The date's id"
// @Param        body  body      projectdate.Input  true  "What changes"
// @Success      200   {object}  projectdate.Saved
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/dates/{date} [patch]
func (a *API) changeDate(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in projectdate.Input
	if !projecthttp.Decode(w, r, &in) {
		return
	}
	saved, err := a.Dates.Change(r.Context(), actor, r.PathValue(pathID), r.PathValue("date"), in)
	answer(w, r, http.StatusOK, saved, err)
}

// DateRemoved is what puts a deleted date back.
type DateRemoved struct {
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// removeDate handles DELETE /api/v1/portal/projects/{id}/dates/{date}.
//
// @Summary      Delete a date of a project
// @Description  Deletes one of the project's own dates (Member or Lead; #3592). undo puts it back for a few minutes.
// @Tags         Projects
// @Produce      json
// @Param        id    path      string  true  "Project id"
// @Param        date  path      string  true  "The date's id"
// @Success      200   {object}  DateRemoved
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/dates/{date} [delete]
func (a *API) removeDate(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	ticket, err := a.Dates.Remove(r.Context(), actor, r.PathValue(pathID), r.PathValue("date"))
	answer(w, r, http.StatusOK, DateRemoved{Undo: ticket}, err)
}
