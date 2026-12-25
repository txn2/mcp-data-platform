// Package historyhttp serves the History of a site (#3398).
package historyhttp

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitehistory"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the route reads.
type Deps struct {
	sitereq.Deps
	History *sitehistory.Store
	// Teams names the projects whose teams were given access, to a reader who
	// sees the project; nil names none.
	Teams *siteteam.Service
}

// Register mounts the route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/history/list", d.list)
}

// list handles GET /api/v1/portal/sites/{site}/history/list.
//
// @Summary      Everything that happened to a site
// @Description  Releases, going offline and online, and changes of access, domains and settings, newest first, one page at a time (#3398). Filters: f.environment, f.kind (releases, online, access, domains, settings), f.person (who did or approved it) and f.at (7d, 30d or two days as 2026-12-01..2026-12-05, in the zone tz names). Someone who does not manage the site sees what happened in the environments they can open, without changes of access.
// @Tags         Sites
// @Produce      json
// @Param        site           path   string  true   "Site name or id"
// @Param        f.environment  query  string  false  "An environment; repeat for several"
// @Param        f.kind         query  string  false  "A kind of change; repeat for several"
// @Param        f.person       query  string  false  "An email address; repeat for several"
// @Param        f.at           query  string  false  "A time"
// @Param        sort           query  string  false  "at for the oldest first"
// @Param        page           query  int     false  "From 1"
// @Param        per_page       query  int     false  "At most 200"
// @Param        tz             query  string  false  "Time zone of the days"
// @Success      200  {object}  sitehistory.List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/history/list [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, sitehistory.Fields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.History.List(r.Context(), s.Site.ID, sitehistory.Reader{Manages: s.Perms.Manage, Environments: s.Open}, req)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	d.name(r.Context(), s.Actor, s.Site, out.Items)
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// name fills in the projects the reader sees; a project they do not see keeps
// no name and loses its id.
func (d Deps) name(ctx context.Context, actor sitesvc.Actor, st *site.Site, items []sitehistory.Entry) {
	names := map[string]string{}
	for i := range items {
		e := &items[i]
		if e.SubjectKind != site.SubjectTeam {
			continue
		}
		if _, known := names[e.Subject]; !known {
			names[e.Subject] = d.Teams.ProjectName(ctx, actor, e.Subject, st.Name)
		}
		if e.SubjectName = names[e.Subject]; e.SubjectName == "" {
			e.Subject = ""
		}
	}
}
