package loghttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// Settings is the logbooks as administrators define them.
type Settings struct {
	Logs []logdef.Log `json:"logs"`
	// Connectable is the attributes a field of a logbook can be compared with.
	Connectable []logdef.Connectable `json:"connectable"`
}

// settings handles GET /api/v1/admin/logs.
//
// @Summary      List every logbook
// @Description  Every logbook with its fields and options, retired ones included, and how many entries hold each (#3712), and the attributes of projects, epics and work items that a field can be compared with (#3713).
// @Tags         Logbooks
// @Produce      json
// @Success      200  {object}  Settings
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/logs [get]
func (a *API) settings(r *http.Request, who project.Actor) (any, error) {
	logs, connectable, err := a.Entries.Logs.Settings(r.Context(), attribute.Who(who))
	return Settings{Logs: logs, Connectable: connectable}, err
}

// LogInput is a logbook as an administrator saves it.
type LogInput struct {
	Log logdef.Input `json:"log"`
	// New confirms a name that looks like one in use.
	New bool `json:"new,omitempty"`
}

func (a *API) saved(r *http.Request, who project.Actor, key string) (*logdef.Log, error) {
	var in LogInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Entries.Logs.Save(r.Context(), attribute.Who(who), key, in.Log, in.New)
}

// create handles POST /api/v1/admin/logs.
//
// @Summary      Create a logbook
// @Description  Creates a logbook with its fields, in order, as one change (#3712): what it is recorded on (project, epic, work_item), whether every project has it, and who records for somebody else (leads or members). A field is an attribute with one value, of any type, and one can be compared with an attribute of the same type (#3713). A field's visibility managers shows it to a project's Leads only. A name that looks like one in use is answered 409 with the names, and accepted with new set.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        body  body  LogInput  true  "The logbook"
// @Success      201  {object}  logdef.Log
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  attributehttp.AlikeAnswer
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/logs [post]
func (a *API) create(r *http.Request, who project.Actor) (any, error) {
	l, err := a.saved(r, who, "")
	return created{l}, err
}

// save handles PUT /api/v1/admin/logs/{log}.
//
// @Summary      Change a logbook
// @Description  Replaces a logbook's name, description, settings and fields, in the order given, as one change (#3712). A field is known by its key; one without a key is new, and one left out is deleted when no entry holds it and retired otherwise. merge moves the entries of one option of a choice to another. A changed name that looks like one in use is answered 409 with the names, and accepted with new set.
// @Tags         Logbooks
// @Accept       json
// @Produce      json
// @Param        log   path  string    true  "The logbook's key"
// @Param        body  body  LogInput  true  "The whole logbook"
// @Success      200  {object}  logdef.Log
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  attributehttp.AlikeAnswer
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/logs/{log} [put]
func (a *API) save(r *http.Request, who project.Actor) (any, error) {
	return a.saved(r, who, r.PathValue(argLog))
}

// delete handles DELETE /api/v1/admin/logs/{log}.
//
// @Summary      Delete a logbook without entries
// @Description  Deletes a logbook with its fields (#3712). One with entries is refused with 409 saying how many it has, and nothing changes.
// @Tags         Logbooks
// @Produce      json
// @Param        log  path  string  true  "The logbook's key"
// @Success      200  {object}  httpjson.StatusResponse
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/logs/{log} [delete]
func (a *API) delete(r *http.Request, who project.Actor) (any, error) {
	return httpjson.StatusResponse{Status: "deleted"}, a.Entries.Logs.Delete(r.Context(), attribute.Who(who), r.PathValue(argLog))
}
