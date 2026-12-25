package pagehttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
)

// workList handles GET /api/v1/portal/projects/{id}/work/list.
//
// @Summary      A project's work items as a list
// @Description  The work items of a project, a page at a time (#3318, #3319), or with archived=true the ones in its archive. Every word of q has to be in the reference, the title, the text or the discussion. Each filter takes several values and filters counts what each would show, so late, today and the caller's own have their numbers. projects says what the caller may do with the work of each project on the page. In the board's order unless another is chosen; the archive latest first.
// @Tags         Projects
// @Produce      json
// @Param        id          path   string    true   "Project id"
// @Param        archived    query  boolean   false  "true for the archive in place of the work in hand"
// @Param        q           query  string    false  "Search"
// @Param        f.epic      query  []string  false  "Epics, by id"
// @Param        f.person    query  []string  false  "Addresses; me for the caller, empty for nobody"
// @Param        f.state     query  []string  false  "backlog, todo, blocked, closed"
// @Param        f.due       query  []string  false  "late, today, 7d, 30d or none; the first four hold open items only"
// @Param        f.outcome   query  []string  false  "done, dropped, or backlog for an open item"
// @Param        f.closed    query  []string  false  "When it was closed: 7d, 30d or days such as 2026-12-01..2026-12-05"
// @Param        f.archived  query  []string  false  "When it was archived, with archived=true"
// @Param        sort        query  string    false  "due, title, reference, person, state, epic, closed, changed, and archived in the archive; a leading minus for the other direction"
// @Param        tz          query  string    false  "The time zone the days are in"
// @Param        page        query  int       false  "From 1"
// @Param        per_page    query  int       false  "Up to 200"
// @Success      200  {object}  worklist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work/list [get]
func (a *API) workList(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	page, err := a.Work.List(r.Context(), actor, worklist.Scope{Project: r.PathValue(pathID), Archived: r.URL.Query().Get("archived") == "true"}, r)
	answer(w, r, page, err)
}

// everyWork handles GET /api/v1/portal/work/list.
//
// @Summary      Work items of every project
// @Description  The work items of every project the caller opens, archived projects among them, a page at a time (#3329): with f.person=me what is given to them, and with f.state=closed and f.closed=14d what they closed lately. The search, the filters and the orders are those of a project's own list, with project beside them, and the search reads the names of the project and the epic too.
// @Tags         Projects
// @Produce      json
// @Param        q           query  string    false  "Search"
// @Param        f.project   query  []string  false  "Projects, by id"
// @Param        f.person    query  []string  false  "Addresses; me for the caller, empty for nobody"
// @Param        f.state     query  []string  false  "backlog, todo, blocked, closed"
// @Param        f.due       query  []string  false  "late, today, 7d, 30d or none"
// @Param        f.epic      query  []string  false  "Epics, by id"
// @Param        f.outcome   query  []string  false  "done, dropped, or backlog for an open item"
// @Param        f.closed    query  []string  false  "When it was closed: 14d or days such as 2026-12-01..2026-12-05"
// @Param        sort        query  string    false  "due, title, reference, person, state, epic, project, closed, changed; a leading minus for the other direction"
// @Param        tz          query  string    false  "The time zone the days are in"
// @Param        page        query  int       false  "From 1"
// @Param        per_page    query  int       false  "Up to 200"
// @Success      200  {object}  worklist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/work/list [get]
func (a *API) everyWork(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	page, err := a.Work.List(r.Context(), actor, worklist.Scope{}, r)
	answer(w, r, page, err)
}
