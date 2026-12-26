package pagehttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecthttp"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// itemList handles GET /api/v1/portal/projects/{id}/items/list.
//
// @Summary      What belongs to a project, as a list
// @Description  The items linked to a project and to the projects below it that the caller can open (#3317), each once and with the project it is in; below marks one of a sub-project and counts them. Every word of q has to be in the name, the kind, a fact or the sub-project's name. filters.kind counts every kind, hidden is how many items of the project itself the caller cannot open, and hidden_kinds how many of each kind, secrets aside. can_take_out marks an item the caller may take out of the project. With each=<n> the first n of every kind come, and the rest of one with f.kind and page. The project's secrets have their own route.
// @Tags         Projects
// @Produce      json
// @Param        id            path   string    true   "Project id"
// @Param        sub_projects  query  bool      false  "false leaves out the items of sub-projects"
// @Param        each          query  int       false  "The first n of every kind, up to 50, in place of a page"
// @Param        q             query  string    false  "Search"
// @Param        f.kind        query  []string  false  "Kinds"
// @Param        sort          query  string    false  "name, owner or changed; a leading minus for the other direction. The latest change first without one"
// @Param        page          query  int       false  "From 1"
// @Param        per_page      query  int       false  "Up to 200"
// @Success      200  {object}  itemlist.ProjectPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/items/list [get]
func (a *API) itemList(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	page, err := a.Items.Of(r.Context(), actor, r.PathValue(pathID), r)
	answer(w, r, page, err)
}

// toAdd handles GET /api/v1/portal/projects/{id}/items/to-add.
//
// @Summary      Where the choice of what to add begins
// @Description  Up to eight items the caller opened or added to a project last, the newest first, that they can still open and that are not in this project (#3317), and every item of this project the caller opens, so a chooser marks it.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  itemlist.ToAdd
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/items/to-add [get]
func (a *API) toAdd(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	out, err := a.Items.ToAdd(r.Context(), actor, r.PathValue(pathID))
	answer(w, r, out, err)
}

// folders handles GET /api/v1/portal/projects/{id}/items/folders.
//
// @Summary      Folders of Resources to add
// @Description  Folders of the libraries the caller opens whose path holds every word of q (#3317, #3326), up to fifty with the shortest paths first, each with how many files it holds, their size and when one last changed. A person of an external persona gets none.
// @Tags         Projects
// @Produce      json
// @Param        id  path   string  true   "Project id"
// @Param        q   query  string  false  "Search in the path"
// @Success      200  {object}  itemlist.Folders
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/items/folders [get]
func (a *API) folders(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	if !a.Service.Opens(r.Context(), actor, r.PathValue(pathID)) {
		answer(w, r, nil, project.ErrNotFound)
		return
	}
	out, err := a.Items.Folders(r.Context(), actor, r.URL.Query().Get("q"))
	answer(w, r, out, err)
}

// TakeOutRequest names an item of the project.
type TakeOutRequest struct {
	Kind string `json:"kind" example:"site"`
	ID   string `json:"id" example:"harbor-street"`
}

// TakenOut is the answer to an item taken out.
type TakenOut struct {
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// takeOut handles POST /api/v1/portal/projects/{id}/items/take-out.
//
// @Summary      Take an item out of a project
// @Description  Unlinks an item (Member or Lead; #3317). A page kept elsewhere in Knowledge is a Lead's to take out and a webhook source an administrator's, except that whoever added a page takes it out again for ten minutes. The item itself is not deleted, and for a site the team loses the access the project gave it. undo puts it back for a few minutes, that access included.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Project id"
// @Param        body  body  TakeOutRequest  true  "The item"
// @Success      200  {object}  TakenOut
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/items/take-out [post]
func (a *API) takeOut(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in TakeOutRequest
	if !projecthttp.Decode(w, r, &in) {
		return
	}
	ticket, err := a.Links.TakeOut(r.Context(), actor, r.PathValue(pathID), in.Kind, in.ID)
	answer(w, r, TakenOut{Undo: ticket}, err)
}
