package projecthttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// arrangePages handles PUT /api/v1/portal/projects/{id}/page-arrangement.
//
// @Summary      Arrange a project's page list
// @Description  Sets how the knowledge pages linked to a project are listed on its Knowledge tab, for every member (Lead, #3145): order is the page ids in the order a lead set (empty lists them by title), pinned the one page shown first ("" for none). The order keeps only pages linked to the project; the pinned page is one linked to it.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string                   true  "Project id"
// @Param        body  body  project.PageArrangement  true  "The arrangement"
// @Success      200  {object}  project.Project
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/page-arrangement [put]
func (a *API) arrangePages(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in project.PageArrangement
	if !ok || !Decode(w, r, &in) {
		return
	}
	p, err := a.Service.ArrangePages(r.Context(), actor, r.PathValue(pathID), in)
	Answer(w, r, http.StatusOK, p, err)
}
