package loghttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// closed is the days of a logbook that are closed on a project.
const closed = portal + "projects/{id}/logs/{log}/closed"

// Recounted is the 409 of a close that covers another number of entries than
// the caller confirmed.
type Recounted struct {
	Detail string `json:"detail"`
	// Entries is how many there are now.
	Entries int `json:"entries" example:"43"`
}

// closing handles GET /api/v1/portal/projects/{id}/logs/{log}/closed.
//
// @Summary      What closing a logbook up to a day covers
// @Description  How many entries there are up to the day in the project, its epics, its work items and its sub-projects, and what they add up to (#3737). more says that there are others in sub-projects that the caller cannot open; how many is not said. A Lead asks.
// @Tags         Logbooks
// @Produce      json
// @Param        id     path   string  true  "Project id"
// @Param        log    path   string  true  "The logbook's key"
// @Param        up_to  query  string  true  "The last day to close, YYYY-MM-DD: today or one before it"
// @Success      200  {object}  worklog.Closing
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/logs/{log}/closed [get]
func (a *API) closing(r *http.Request, who project.Actor) (any, error) {
	return a.Entries.Closing(r.Context(), who, r.PathValue(argID), r.PathValue(argLog), r.URL.Query().Get("up_to"))
}

// close handles PUT /api/v1/portal/projects/{id}/logs/{log}/closed.
//
// @Summary      Close a logbook on a project up to a day
// @Description  A Lead closes the days up to and with up_to, in the project and everything below it (#3737). Nobody can add, change, delete or restore an entry of a closed day until a Lead opens the days again. expected is the number of entries the caller was told it covers: with another number by now nothing is closed, and the answer is 409 with the new one. An earlier day than before opens the days after it.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        id    path  string         true  "Project id"
// @Param        log   path  string         true  "The logbook's key"
// @Param        body  body  worklog.Close  true  "The last day, and the number of entries"
// @Success      200  {object}  ProjectLogs
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Recounted
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/logs/{log}/closed [put]
func (a *API) close(r *http.Request, who project.Actor) (any, error) {
	var in worklog.Close
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	list, err := a.Entries.Close(r.Context(), who, r.PathValue(argID), r.PathValue(argLog), in)
	return ProjectLogs{Logs: list}, err
}

// open handles DELETE /api/v1/portal/projects/{id}/logs/{log}/closed.
//
// @Summary      Open the closed days of a logbook again
// @Description  A Lead opens every day the project closed (#3737). The days that a project above it closed stay closed: a Lead of that project opens them.
// @Tags         Logbooks
// @Produce      json
// @Param        id   path  string  true  "Project id"
// @Param        log  path  string  true  "The logbook's key"
// @Success      200  {object}  ProjectLogs
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/logs/{log}/closed [delete]
func (a *API) open(r *http.Request, who project.Actor) (any, error) {
	list, err := a.Entries.Open(r.Context(), who, r.PathValue(argID), r.PathValue(argLog))
	return ProjectLogs{Logs: list}, err
}
