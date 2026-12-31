// Package listhttp serves the Sites page (#3378).
package listhttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site/sitelist"
)

// Deps is what the route reads.
type Deps struct {
	sitereq.Deps
	Lister *sitelist.Lister
	// PagesDomain is the domain sites have their own addresses on, "" for none.
	PagesDomain func() string
}

// Register mounts the route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET /api/v1/portal/sites/list", d.page)
}

// page handles GET /api/v1/portal/sites/list.
//
// @Summary      The sites the caller can open, one page at a time
// @Description  The sites the caller manages or can open some environment of, each with what is different in it, its address, who can open it and its requests of the last 24 hours (#3378). A site the caller can open nothing of is neither listed nor counted. Filters: f.project (a project's id, "only:" and the id for it without its sub-projects, or none), f.status (domain, offline, redirect, behind, not_live, branch, new, up_to_date), f.open_to (anyone, people), f.owner (an email address), f.attention (yes, no), and attr for an attribute. With q and no sort, the site with exactly that name is first, then the names that start with it, then those that hold it. own_addresses are the domains of a site's own that q is compared with; the domain all sites share is not. group=project answers the first ten sites of each project as groups as well.
// @Tags         Sites
// @Produce      json
// @Param        q         query  string  false  "Words of the name, the description, a domain of the site's own, or the owner's name or address before the @; a word with an @ is compared with the whole address"
// @Param        attr      query  string  false  "An attribute, written <group>.<attribute>:<op>:<value>; repeat for several"
// @Param        group     query  string  false  "project"  Enums(project)
// @Param        sort      query  string  false  "name, status, address, open_to, requests or owner; - in front for descending"
// @Param        page      query  int     false  "From 1"
// @Param        per_page  query  int     false  "At most 200"
// @Success      200  {object}  sitelist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/list [get]
func (d Deps) page(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, sitelist.Fields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	in := sitelist.Asked{Request: req, Group: r.URL.Query().Get("group") == "project"}
	if in.Only, in.Narrows, err = linkfilter.AttributedIDs(r.Context(), r, linkfilter.KindSite); err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.Lister.Page(r.Context(), c.Actor, in)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out.CanCreate, out.PagesDomain = c.CanCreate, d.PagesDomain()
	sitereq.WriteJSON(w, http.StatusOK, out)
}
