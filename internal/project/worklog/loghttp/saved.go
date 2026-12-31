package loghttp

import (
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
)

// SavedReports is the reports a caller opens.
type SavedReports struct {
	Reports []savedreport.Report `json:"reports"`
}

// savedList handles GET /api/v1/portal/reports.
//
// @Summary      The saved reports
// @Description  The reports the caller saved and the ones shared with them, by name (#3739). A report is its choices, which GET .../log-report is asked for: it holds no figure, and each reader gets those of the projects they open now. One shared with a project is listed for whoever opens the project now. For a person of an external persona the list is empty.
// @Tags         Logbooks
// @Produce      json
// @Success      200  {object}  SavedReports
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/reports [get]
func (a *API) savedList(r *http.Request, who project.Actor) (any, error) {
	list, err := a.Saved.List(r.Context(), who)
	return SavedReports{Reports: list}, err
}

// saveReport handles POST /api/v1/portal/reports.
//
// @Summary      Save a report
// @Description  Keeps the choices of a report under a name (#3739). look takes log (a log's key, or work_items), show, rows, columns, project, currency and states as GET .../log-report does, and dates: week, month, last or all, counted from the day it is read; anything else in it is refused. The name is one line of at most 100 characters, its owner's only one of that name, and is refused when it holds a credential. shared is empty for nobody else, project with the id of one the caller is a Member or a Lead of, or everyone; a persona that withholds sharing shares none. 409 is a name the caller has already, or the most reports one person keeps.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        body  body  savedreport.Input  true  "The report"
// @Success      201  {object}  savedreport.Report
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/reports [post]
func (a *API) saveReport(r *http.Request, who project.Actor) (any, error) {
	var in savedreport.Input
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	made, err := a.Saved.Create(r.Context(), who, in)
	return created{made}, err
}

// changeReport handles PATCH /api/v1/portal/reports/{id}.
//
// @Summary      Change a saved report
// @Description  Renames a report, replaces its choices or changes who else opens it (#3739). What is left out stays. Only its owner may: anyone else who opens it gets 403, and somebody who does not gets 404.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        id    path  string             true  "The report"
// @Param        body  body  savedreport.Input  true  "What changes"
// @Success      200  {object}  savedreport.Report
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/reports/{id} [patch]
func (a *API) changeReport(r *http.Request, who project.Actor) (any, error) {
	var in savedreport.Input
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Saved.Change(r.Context(), who, r.PathValue("id"), in)
}

// removeReport handles DELETE /api/v1/portal/reports/{id}.
//
// @Summary      Delete a saved report
// @Description  Deletes the caller's own report, or as an administrator one that is shared (#3739). The answer has a ticket that takes it back for a few minutes.
// @Tags         Logbooks
// @Produce      json
// @Param        id  path  string  true  "The report"
// @Success      200  {object}  savedreport.Removed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/reports/{id} [delete]
func (a *API) removeReport(r *http.Request, who project.Actor) (any, error) {
	return a.Saved.Remove(r.Context(), who, r.PathValue("id"))
}

// refusedSaved answers a refusal of a saved report.
func refusedSaved(w http.ResponseWriter, err error) bool {
	var no *savedreport.RefusedError
	switch {
	case errors.Is(err, savedreport.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &no) && no.Conflict:
		httpjson.WriteError(w, http.StatusConflict, no.Msg)
	case errors.As(err, &no) && no.NotAllowed:
		httpjson.WriteError(w, http.StatusForbidden, no.Msg)
	case errors.As(err, &no):
		httpjson.WriteError(w, http.StatusBadRequest, no.Msg)
	default:
		return false
	}
	return true
}
