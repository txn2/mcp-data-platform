// Package pathcheckhttp serves Check addresses on a site environment (#3150):
// what a request for each of a list of paths gets, without fetching any.
package pathcheckhttp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// maxBody bounds the request: 5,000 paths of up to about 400 bytes each.
const maxBody = 2 << 20

// Checker checks paths: sitepaths.Checker.
type Checker interface {
	Check(ctx context.Context, actor sitesvc.Actor, ref, env string, lines []string) (*sitepaths.Check, error)
}

// Deps is what the route reads.
type Deps struct {
	Checker Checker
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Request is the paths to check, one per entry; an entry may hold several
// lines.
type Request struct {
	Paths []string `json:"paths" example:"/,/about/,/old/pricing.html"`
}

// Register mounts the route under the portal's sites path.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("POST /api/v1/portal/sites/{site}/environments/{name}/check-paths", d.check)
}

// check handles POST /api/v1/portal/sites/{site}/environments/{name}/check-paths.
//
// @Summary      Check a list of paths against an environment
// @Description  Answers what a request for each path would get from the environment (#3150): a page, another file, a redirect with its status and target, or not found, decided by the routing the environment serves (its release or content render, _redirects, mounted folders and not-found page). No page is fetched and no body returned. Up to 5,000 paths; blank lines and lines starting with # are skipped. For whoever can see the environment.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string                    true  "Site name or id"
// @Param        name  path      string                    true  "Environment"
// @Param        body  body      pathcheckhttp.Request     true  "The paths"
// @Success      200   {object}  sitepaths.Check
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/check-paths [post]
func (d Deps) check(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var req Request
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body must be JSON with paths, a list of paths")
		return
	}
	got, err := d.Checker.Check(r.Context(), actor, r.PathValue("site"), r.PathValue("name"), req.Paths)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = wirejson.Encode(w, got)
}
