// Package facthttp serves what a site's header and Environments page say
// beside the site itself (#3380, #3381, #3382).
package facthttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site/sitefacts"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the route reads.
type Deps struct {
	sitereq.Deps
	Facts *sitefacts.Service
}

// Register mounts the route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/facts", d.facts)
}

// facts handles GET /api/v1/portal/sites/{site}/facts.
//
// @Summary      What the pages of a site say about its environments
// @Description  For each environment the caller can open: the release it serves with its note, person and date; how many releases it is behind the one before it, and how many files are different; the version to send as If-Match when a setting is saved; and, for someone who manages the site, how many people, teams and personas can open it and how many people the organization has. Also how many releases the site has and how many environments it can have.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  sitefacts.Facts
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/facts [get]
func (d Deps) facts(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	out, err := d.Facts.Of(r.Context(), s.Site, s.Perms.Manage, s.Sees)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}
