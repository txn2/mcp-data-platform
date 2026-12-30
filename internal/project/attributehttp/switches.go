package attributehttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// Switches is the attribute groups the epics and the work items of a project
// can carry.
type Switches struct {
	Groups []attribute.SwitchView `json:"groups"`
}

// switches handles GET /api/v1/portal/projects/{id}/attribute-groups.
//
// @Summary      The attributes of a project's work items and epics
// @Description  Each attribute group that applies to epics or work items, once for each of the two, with the attributes of it the caller sees and whether it is on in this project (#3711). everywhere is a group an administrator put on every project. A project that never chose has what the one above it has.
// @Tags         Attributes
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  Switches
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/attribute-groups [get]
func (a *API) switches(r *http.Request, who project.Actor) (any, error) {
	groups, err := a.Attributes.Switches(r.Context(), attribute.Who(who), r.PathValue("id"))
	return Switches{Groups: groups}, err
}

// SwitchInput turns a group on or off.
type SwitchInput struct {
	// Kind is epic or work_item.
	Kind string `json:"kind" example:"work_item"`
	On   bool   `json:"on"`
}

// turn handles PUT /api/v1/portal/projects/{id}/attribute-groups/{group}.
//
// @Summary      Turn an attribute group on or off for a project's work
// @Description  Puts a group on every epic or every work item of a project, or takes it off (#3711). Lead. The projects below follow unless they chose otherwise. Turned off, the values are hidden and kept, and shown again when it is turned on. A group an administrator put on every project cannot be turned off here.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        id     path  string       true  "Project id"
// @Param        group  path  string       true  "The group's key"
// @Param        body   body  SwitchInput  true  "Which kind, and on or off"
// @Success      200  {object}  Switches
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/attribute-groups/{group} [put]
func (a *API) turn(r *http.Request, who project.Actor) (any, error) {
	var in SwitchInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	to := attribute.Switch{Project: r.PathValue("id"), GroupID: r.PathValue("group"), Kind: in.Kind, On: in.On}
	if err := a.Attributes.Turn(r.Context(), attribute.Who(who), to); err != nil {
		return nil, err
	}
	return a.switches(r, who)
}
