// Package teamhttp serves a site's grants to a project's team on the portal
// (#2910): the grants a manager of the site sees, the projects linking the
// site a grant may name, and making and removing one.
package teamhttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// maxBody bounds a request body.
const maxBody = 8 << 10

// route is the team grants of one site.
const route = "/api/v1/portal/sites/{site}/team-grants"

// Teams is siteteam.Service.
type Teams interface {
	List(ctx context.Context, actor sitesvc.Actor, ref string) ([]siteteam.Grant, error)
	Candidates(ctx context.Context, actor sitesvc.Actor, ref string) ([]siteteam.ProjectRef, error)
	Grant(ctx context.Context, actor sitesvc.Actor, ref string, req siteteam.GrantRequest) (*siteteam.Grant, error)
	Revoke(ctx context.Context, actor sitesvc.Actor, ref, projectID string) error
}

// Caller is the person a request is from and how their writes are audited.
type Caller struct {
	Actor sitesvc.Actor
	// CanCreate is true when their persona may create a site.
	CanCreate bool
	// Record audits one write as the manage_site call it stands for.
	Record func(ctx context.Context, command string, params map[string]any, err error)
}

// Deps is what the routes read.
type Deps struct {
	Teams Teams
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (Caller, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// List is a site's team grants and the projects a new one may name.
type List struct {
	Grants   []siteteam.Grant      `json:"grants"`
	Projects []siteteam.ProjectRef `json:"projects"`
}

// Body is a team grant's level and, for a view grant, the environments it
// opens.
type Body struct {
	Level        string   `json:"level" example:"view"`
	Environments []string `json:"environments"`
}

// Register mounts the routes; none where the deployment has no sites.
func Register(mux *http.ServeMux, d Deps) {
	if d.Teams == nil {
		return
	}
	mux.HandleFunc("GET "+route, d.list)
	mux.HandleFunc("PUT "+route+"/{project}", d.grant)
	mux.HandleFunc("DELETE "+route+"/{project}", d.revoke)
}

// list handles GET /api/v1/portal/sites/{site}/team-grants.
//
// @Summary      A site's grants to project teams
// @Description  The grants giving a project's team access to the site, for someone who manages it, and the projects linking the site that a new grant may name. A grant to a project the reader does not see shows no project name and no members, only how many people and personas it reaches.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  List
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/team-grants [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	ref := r.PathValue("site")
	grants, err := d.Teams.List(r.Context(), c.Actor, ref)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	projects, err := d.Teams.Candidates(r.Context(), c.Actor, ref)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	writeJSON(w, List{Grants: grants, Projects: projects})
}

// grant handles PUT /api/v1/portal/sites/{site}/team-grants/{project}.
//
// @Summary      Give a project's team access to a site
// @Description  Gives the team of a project linked to the site access, as the team stands on each request. view opens the environments named (none is every one) to the whole team; manage is site-wide, needs the site's owner or an administrator, manages the site through each Lead and Member the team names by address, and opens every environment to the rest of the team. Unlinking the site removes the grant.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site     path      string  true  "Site name or id"
// @Param        project  path      string  true  "Project id"
// @Param        body     body      Body    true  "The grant"
// @Success      200      {object}  siteteam.Grant
// @Failure      400      {object}  httpjson.ProblemDetail
// @Failure      401      {object}  httpjson.ProblemDetail
// @Failure      403      {object}  httpjson.ProblemDetail
// @Failure      404      {object}  httpjson.ProblemDetail
// @Failure      422      {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/team-grants/{project} [put]
func (d Deps) grant(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in Body
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is a JSON object with level and environments")
		return
	}
	ref, project := r.PathValue("site"), r.PathValue("project")
	g, err := d.Teams.Grant(r.Context(), c.Actor, ref, siteteam.GrantRequest{Project: project, Level: in.Level, Environments: in.Environments})
	c.Record(r.Context(), "grant", map[string]any{"site": ref, "project": project, "level": in.Level, "environments": in.Environments}, err)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	writeJSON(w, g)
}

// revoke handles DELETE /api/v1/portal/sites/{site}/team-grants/{project}.
//
// @Summary      Remove a project team's access to a site
// @Description  Removes the grant to a project's team. Anyone who manages the site removes a view grant, whether or not they see the project; a manage grant is the owner's or an administrator's to remove.
// @Tags         Sites
// @Param        site     path  string  true  "Site name or id"
// @Param        project  path  string  true  "Project id"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/team-grants/{project} [delete]
func (d Deps) revoke(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	ref, project := r.PathValue("site"), r.PathValue("project")
	err := d.Teams.Revoke(r.Context(), c.Actor, ref, project)
	c.Record(r.Context(), "revoke", map[string]any{"site": ref, "project": project}, err)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = wirejson.Encode(w, v)
}
