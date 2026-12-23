package peopleapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
)

// keyRole is the role a request names, as a body field and a path value.
const keyRole = "role"

// RoleInput names a role.
type RoleInput struct {
	Role string `json:"role" example:"finance-reports"`
}

// RoleCheck is what assigning a role to a person would change (#2902): the
// personas it would give them, the automations granted to it, or the refusal
// the add would meet.
type RoleCheck struct {
	Role string `json:"role" example:"finance-reports"`
	// Personas are the personas the role would add.
	Personas []PersonaRef `json:"personas"`
	// PersonasAssigned reports that personas are assigned to the person in
	// the platform; they keep those whatever roles they hold.
	PersonasAssigned bool `json:"personas_assigned"`
	// UnverifiedAddress reports that the person's address was not verified at
	// their last sign-in, so a role assigned here does not apply to them yet.
	UnverifiedAddress bool `json:"unverified_address"`
	// Folders are the personas whose folder and prompts the role opens: a
	// persona listing a role makes its holder a member whatever persona they
	// hold.
	Folders []PersonaRef `json:"persona_folders"`
	// Automations are the automations granted to the role, by name.
	Automations []string `json:"automations"`
	// Refused is the refusal an add would meet, absent when it would be added.
	Refused *Refused `json:"refused,omitempty"`
}

// addRole handles POST /api/v1/admin/people/{email}/roles.
//
// @Summary      Assign a role
// @Description  Assigns a role to the person in the platform (#2902). They present it on their next request beside their identity provider roles, so it reaches what the role reaches: automations granted to it and the personas that list it. An address the identity provider has not verified picks up no assigned role. Refused for a role starting with platform-persona:, which marks assigned personas, and for a role an identity provider would not send.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        email  path  string     true  "The person's address"
// @Param        body   body  RoleInput  true  "The role"
// @Success      200  {object}  PersonDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/roles [post]
func (h *handler) addRole(w http.ResponseWriter, r *http.Request) {
	var in RoleInput
	if !decode(w, r, &in) {
		return
	}
	email := r.PathValue(pathEmail)
	err := h.cfg.Service.AddRole(r.Context(), email, in.Role, h.author(r))
	h.record(r, "people.add_role", email, map[string]any{keyRole: strings.TrimSpace(in.Role)}, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// removeRole handles DELETE /api/v1/admin/people/{email}/roles/{role}.
//
// @Summary      Remove an assigned role
// @Description  Takes a role assigned in the platform from the person, on their next request (#2902). A role from their identity provider is not removed here. Refused when it would leave nobody able to reach the administrator persona.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "The person's address"
// @Param        role   path  string  true  "The role"
// @Success      200  {object}  PersonDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/roles/{role} [delete]
func (h *handler) removeRole(w http.ResponseWriter, r *http.Request) {
	email, role := r.PathValue(pathEmail), r.PathValue(keyRole)
	err := h.cfg.Service.RemoveRole(r.Context(), email, role)
	h.record(r, "people.remove_role", email, map[string]any{keyRole: role}, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// checkRole handles GET /api/v1/admin/people/{email}/roles/check.
//
// @Summary      Check a role before assigning it
// @Description  What assigning the role would change, changing nothing (#2902): the personas it would give the person, the personas whose folder and prompts it opens (a persona listing a role makes its holder a member, whatever persona they hold), the automations granted to it, or the refusal the add would meet.
// @Tags         People
// @Produce      json
// @Param        email  path   string  true  "The person's address"
// @Param        role   query  string  true  "The role"
// @Success      200  {object}  RoleCheck
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/roles/check [get]
func (h *handler) checkRole(w http.ResponseWriter, r *http.Request) {
	reach, err := h.cfg.Service.CheckRole(r.Context(), r.PathValue(pathEmail), r.URL.Query().Get(keyRole))
	out := RoleCheck{
		Role: strings.TrimSpace(r.URL.Query().Get(keyRole)), Personas: h.refs(reach.Personas),
		PersonasAssigned: reach.Assigned, UnverifiedAddress: reach.Unverified, Folders: h.refs(reach.Folders), Automations: []string{},
	}
	var refusal *people.RefusalError
	switch {
	case errors.As(err, &refusal):
		body := refusedBody(refusal)
		out.Refused = &body
		httpjson.WriteJSON(w, http.StatusOK, out)
		return
	case err != nil:
		h.fail(w, r, err)
		return
	}
	if h.cfg.RoleAutomations != nil {
		names, err := h.cfg.RoleAutomations(r.Context(), reach.Role)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Automations = names
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
