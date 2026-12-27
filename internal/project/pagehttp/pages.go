package pagehttp

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectpages"
)

const pathPage = "page"

// answerPage is answer for a request that names a page: what is not there is
// the page, or the project it was asked for in.
func answerPage(w http.ResponseWriter, r *http.Request, v any, err error) {
	if errors.Is(err, project.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "This page was deleted or you do not have access to its project.")
		return
	}
	answer(w, r, v, err)
}

// decodeText reads a body that carries a page's text.
func decodeText(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := httpjson.DecodeBody(w, r, v, httpjson.MaxContentBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not the JSON this route reads, or is longer than 4 MB")
		return false
	}
	return true
}

// pages handles GET /api/v1/portal/projects/{id}/pages/list.
//
// @Summary      The pages of a project
// @Description  The pages the project keeps, each before the ones under it, and the pages kept elsewhere in Knowledge that were added to it (#3323). The page about the project, brief_page_id, stands first in own; pinned_page_id first in linked. Every word of q has to be in the title, the summary, the tags or the text; passage is what the text says around the first word. Of the pages kept elsewhere only those the caller opens are listed, and hidden is how many more there are; section names the pages above one that the caller opens, and kept_by the project that keeps it. can_arrange says whether the caller orders, pins and takes out the pages kept elsewhere, which a Lead does.
// @Tags         Projects
// @Produce      json
// @Param        id  path   string  true   "Project id"
// @Param        q   query  string  false  "Search"
// @Success      200  {object}  projectpages.List
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/list [get]
func (a *API) pages(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	list, err := a.Pages.List(r.Context(), actor, r.PathValue(pathID), r.URL.Query().Get("q"))
	answer(w, r, list, err)
}

// addPage handles POST /api/v1/portal/projects/{id}/pages.
//
// @Summary      Add a page to a project
// @Description  A page with its title and, where they are known, its summary, tags, text and the page it stands under, last there; brief makes it the page about the project, for one that has none (Member or Lead; #3323). It answers the page. DELETE is its opposite.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string             true  "Project id"
// @Param        body  body  projectpages.New  true  "The page"
// @Success      200  {object}  projectpages.Saved
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages [post]
func (a *API) addPage(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in projectpages.New
	if !decodeText(w, r, &in) {
		return
	}
	page, err := a.Pages.Create(r.Context(), actor, r.PathValue(pathID), in)
	answer(w, r, page, err)
}

// page handles GET /api/v1/portal/projects/{id}/pages/{page}.
//
// @Summary      Read a page of a project
// @Description  One of the project's own pages with its text, its version and its place, and used_by, the project's work items whose text names it (#3323). A page kept elsewhere is read at /portal/knowledge-pages/{id}, by its own access.
// @Tags         Projects
// @Produce      json
// @Param        id    path  string  true  "Project id"
// @Param        page  path  string  true  "Page id"
// @Success      200  {object}  projectpages.Saved
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/{page} [get]
func (a *API) page(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	page, err := a.Pages.Read(r.Context(), actor, r.PathValue(pathID), r.PathValue(pathPage))
	answerPage(w, r, page, err)
}

// savePage handles PUT /api/v1/portal/projects/{id}/pages/{page}.
//
// @Summary      Save a page of a project
// @Description  Writes the title, summary, tags and text as the next version, and puts the page under another where under is sent (Member or Lead; #3324). Send the version the change began from as If-Match: when somebody saved since, the answer is 409 with who and when, and nothing is saved. Text that is the same as before makes no version. To go back to an earlier version, send what it said.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id        path    string             true   "Project id"
// @Param        page      path    string             true   "Page id"
// @Param        If-Match  header  string             false  "The version the change began from"
// @Param        body      body    projectpages.Text  true   "The page"
// @Success      200  {object}  projectpages.Saved
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/{page} [put]
func (a *API) savePage(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in projectpages.Text
	if !decodeText(w, r, &in) {
		return
	}
	page, err := a.Pages.Save(r.Context(), actor, r.PathValue(pathID), r.PathValue(pathPage), in)
	answerPage(w, r, page, err)
}

// movePage handles POST /api/v1/portal/projects/{id}/pages/{page}/move.
//
// @Summary      Move a page of a project
// @Description  Puts a page, with the pages under it, under another page of the project or at the top, before the page named or last (Member or Lead; #3323). Its text, its version and the day it was changed stay. The project's first page cannot be moved. The same route with the place it had takes the move back.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Project id"
// @Param        page  path  string              true  "Page id"
// @Param        body  body  projectpages.Place  true  "Where it goes"
// @Success      200  {object}  projectpages.Saved
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/{page}/move [post]
func (a *API) movePage(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var to projectpages.Place
	if !decodeText(w, r, &to) {
		return
	}
	page, err := a.Pages.Move(r.Context(), actor, r.PathValue(pathID), r.PathValue(pathPage), to)
	answerPage(w, r, page, err)
}

// deletePage handles DELETE /api/v1/portal/projects/{id}/pages/{page}.
//
// @Summary      Delete a page of a project
// @Description  The pages under it move one level up, or go with it (Member or Lead; #3323). undo brings them back to their places for a few minutes.
// @Tags         Projects
// @Produce      json
// @Param        id     path   string  true   "Project id"
// @Param        page   path   string  true   "Page id"
// @Param        below  query  string  false  "delete: the pages under it go too"
// @Success      200  {object}  projectpages.Deleted
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/{page} [delete]
func (a *API) deletePage(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	below := r.URL.Query().Get("below")
	if below != "" && below != "delete" {
		httpjson.WriteError(w, http.StatusBadRequest, "below can only be delete")
		return
	}
	out, err := a.Pages.Delete(r.Context(), actor, r.PathValue(pathID), r.PathValue(pathPage), below != "")
	answerPage(w, r, out, err)
}

// PageVersions is the versions of a page.
type PageVersions struct {
	Versions []projectpages.Revision `json:"versions"`
	Total    int                     `json:"total" example:"12"`
}

// pageVersions handles GET /api/v1/portal/projects/{id}/pages/{page}/versions/list.
//
// @Summary      List the versions of a page of a project
// @Description  Who saved each version, when, and what they said they changed, the newest first, without the text (#3323).
// @Tags         Projects
// @Produce      json
// @Param        id      path   string  true   "Project id"
// @Param        page    path   string  true   "Page id"
// @Param        offset  query  int     false  "How many to skip; 50 are listed at once"
// @Success      200  {object}  PageVersions
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/{page}/versions/list [get]
func (a *API) pageVersions(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	skip, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	list, total, err := a.Pages.Versions(r.Context(), actor, r.PathValue(pathID), r.PathValue(pathPage), skip)
	answerPage(w, r, PageVersions{Versions: list, Total: total}, err)
}

// pageVersion handles GET /api/v1/portal/projects/{id}/pages/{page}/versions/{version}.
//
// @Summary      Read one version of a page of a project
// @Description  The title, summary, text and tags the page had (#3323). PUT /portal/projects/{id}/pages/{page} with them goes back to it.
// @Tags         Projects
// @Produce      json
// @Param        id       path  string  true  "Project id"
// @Param        page     path  string  true  "Page id"
// @Param        version  path  int     true  "Version"
// @Success      200  {object}  knowledgepage.Version
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/pages/{page}/versions/{version} [get]
func (a *API) pageVersion(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	n, _ := strconv.Atoi(r.PathValue("version"))
	v, err := a.Pages.Version(r.Context(), actor, r.PathValue(pathID), r.PathValue(pathPage), n)
	answerPage(w, r, v, err)
}
