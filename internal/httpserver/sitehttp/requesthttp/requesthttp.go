// Package requesthttp serves the requests box of a site's pages (#3380): what
// was asked for, who decided it, and the button that carries it out.
package requesthttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site/siterequests"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the routes read.
type Deps struct {
	sitereq.Deps
	Requests *siterequests.Service
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/requests", d.list)
	mux.HandleFunc("POST "+base+"/requests/{id}/carry-out", d.carryOut)
	mux.HandleFunc("PUT "+base+"/requests/{id}/hidden", d.hide)
	mux.HandleFunc("DELETE "+base+"/requests/{id}/hidden", d.show)
}

// List is the open requests of a site.
type List struct {
	Items []siterequests.Request `json:"items"`
}

// list handles GET /api/v1/portal/sites/{site}/requests.
//
// @Summary      Requests about a site that are still open
// @Description  Newest first: requests nobody decided, approved ones that were not carried out yet, and those declined in the last 30 days that the caller has not hidden (#3380). A request whose change was made, or can no longer be made, is not listed. Someone who does not manage the site gets none.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  List
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/requests [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	out := List{Items: []siterequests.Request{}}
	if s.Perms.Manage {
		var err error
		if out.Items, err = d.Requests.Open(r.Context(), s.Site, s.Actor.Email); err != nil {
			d.Refuse(w, r, err)
			return
		}
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// commands names the manage_site call each kind of request stands for.
var commands = map[string]string{
	siterequests.KindPromote: sitetool.CmdPromote, siterequests.KindRedirect: sitetool.CmdEnvironment, siterequests.KindFolder: sitetool.CmdEnvironment,
	siterequests.KindSignIn: sitetool.CmdEnvironment, siterequests.KindPublic: sitetool.CmdSetDomain,
}

// carryOut handles POST /api/v1/portal/sites/{site}/requests/{id}/carry-out.
//
// @Summary      Carry out an approved request
// @Description  Makes the change the request asked for, with what it asked for: promotes the release, redirects the environment, changes the folders, makes the domain public, or hands sign-in to the application. The change is checked as if it were made by hand, so a site that was changed since refuses it.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Request id"
// @Success      200  {object}  siterequests.Request
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/requests/{id}/carry-out [post]
func (d Deps) carryOut(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	done, err := d.Requests.CarryOut(r.Context(), s.Actor, s.Site.ID, id)
	if err != nil {
		s.Record(r.Context(), "carry_out", map[string]any{"site": s.Site.Name, "request": id}, err)
		d.Refuse(w, r, err)
		return
	}
	s.Record(r.Context(), commands[done.Kind], map[string]any{"site": s.Site.Name, "environment": done.Environment, "request": id}, nil)
	sitereq.WriteJSON(w, http.StatusOK, done)
}

// hide handles PUT /api/v1/portal/sites/{site}/requests/{id}/hidden.
//
// @Summary      Hide a declined request
// @Description  Leaves a declined request out of the caller's list. The other managers still see it.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Request id"
// @Success      204
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/requests/{id}/hidden [put]
func (d Deps) hide(w http.ResponseWriter, r *http.Request) { d.setHidden(w, r, true) }

// show handles DELETE /api/v1/portal/sites/{site}/requests/{id}/hidden.
//
// @Summary      Show a hidden request again
// @Description  Puts a declined request back into the caller's list.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Request id"
// @Success      204
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/requests/{id}/hidden [delete]
func (d Deps) show(w http.ResponseWriter, r *http.Request) { d.setHidden(w, r, false) }

func (d Deps) setHidden(w http.ResponseWriter, r *http.Request, hide bool) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	if err := d.Requests.Hide(r.Context(), s.Site, s.Actor.Email, r.PathValue("id"), hide); err != nil {
		d.Refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
