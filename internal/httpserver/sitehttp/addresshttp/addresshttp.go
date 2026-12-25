// Package addresshttp serves the page that checks a list of addresses and adds
// redirects for those that are not found (#3386).
package addresshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	// base is one site.
	base = "/api/v1/portal/sites/{site}"
	// maxList bounds a list: 5,000 addresses of a sitemap.
	maxList = 5 << 20
	// PhaseChecking is what the job of a check does.
	PhaseChecking = "Checking addresses"
)

// Deps is what the routes use.
type Deps struct {
	sitereq.Deps
	Paths    *sitepaths.Checker
	Branches *sitebranch.Service
	Ops      func() siteenv.Ops
	Undo     *siteundo.Service
	// Newer turns a stale base into the answer that says who was first.
	Newer func(ctx context.Context, ref string, err error) error
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("POST "+base+"/environments/{name}/addresses/check", d.check)
	mux.HandleFunc("POST "+base+"/addresses/redirects", d.redirects)
}

// Request is a list to check.
type Request struct {
	// Text is the list: one address on each line, or a sitemap.
	Text string `json:"text" example:"/about-us"`
}

// check handles POST /api/v1/portal/sites/{site}/environments/{name}/addresses/check.
//
// @Summary      Check a list of addresses, as a job
// @Description  Finds out what each address of a pasted list or a sitemap leads to in an environment: a page, a file, a redirect, or nothing. Up to 5,000 addresses, each once; empty lines and lines that start with # are skipped. Nothing is fetched: a full address counts by its path. For an address that is not found, similar is a page with the same name. For the people who manage the site, an environment that is offline or redirects its visitors is checked as if it were online. The answer is the job to follow with GET /portal/sites/{site}/jobs/{id}: done of total are checked, and result is a sitepaths.List at the end. The job and its result are the caller's own, and are kept for a day.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string   true  "Site name or id"
// @Param        name  path  string   true  "Environment"
// @Param        body  body  Request  true  "The list"
// @Success      202  {object}  site.Job
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/addresses/check [post]
func (d Deps) check(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	env := r.PathValue("name")
	if !s.Sees(env) {
		d.Refuse(w, r, site.ErrNoEnvironment)
		return
	}
	var in Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxList)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The list is not valid JSON, or it has more than 5 MB.")
		return
	}
	req := sitepaths.ListRequest{Site: s.Site.ID, Environment: env, Text: in.Text}
	addresses, err := d.Paths.Admit(r.Context(), s.Actor, req)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	job, err := d.Ops().StartOwn(r.Context(), s.Actor, s.Site.ID, siteenv.OwnJob{
		Kind: site.JobCheck, Environment: env, Phase: PhaseChecking, Total: len(addresses),
		Work: func(ctx context.Context, tell func(string, int, int)) (any, error) {
			similar, err := d.Branches.Similar(ctx, s.Site, env)
			if err != nil {
				return nil, err
			}
			req.Similar = similar
			req.Progress = func(done, total int) { tell(PhaseChecking, done, total) }
			return d.Paths.CheckList(ctx, s.Actor, req)
		},
	})
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusAccepted, job)
}

// Redirects are the redirects to add.
type Redirects struct {
	// Base is the release of dev the person saw.
	Base      int             `json:"base" example:"19"`
	Redirects []AddressToPage `json:"redirects"`
}

// AddressToPage sends an old address to a page.
type AddressToPage struct {
	Address string `json:"address" example:"https://www.example.org/opening-hours.php"`
	To      string `json:"to" example:"/opening-hours"`
}

// Added is the release the redirects are in, and how to take it back.
type Added struct {
	Release   int          `json:"release" example:"20"`
	Redirects int          `json:"redirects" example:"3"`
	Undo      *undo.Ticket `json:"undo,omitempty"`
}

// redirects handles POST /api/v1/portal/sites/{site}/addresses/redirects.
//
// @Summary      Add redirects for addresses that are not found
// @Description  Sends each address to a page of the site or to another website that starts with https://, in one new release of dev, at most 500 at a time. Visitors get them when that release is promoted. base is the release of dev the person saw: if dev has another one, nothing changes and the answer is 409. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string     true  "Site name or id"
// @Param        body  body  Redirects  true  "The redirects"
// @Success      200  {object}  Added
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/addresses/redirects [post]
func (d Deps) redirects(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in Redirects
	if !sitereq.Decode(w, r, &in) {
		return
	}
	rules, err := rulesOf(in)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	before := d.Undo.Read(r.Context(), s.Site.ID)
	pub, err := d.Branches.Redirect(r.Context(), s.Actor, s.Site.ID, in.Base, rules)
	s.Record(r.Context(), sitetool.CmdPublish, map[string]any{"site": s.Site.Name, "redirects": len(rules), "base": in.Base}, err)
	if err != nil {
		d.Refuse(w, r, d.Newer(r.Context(), s.Site.ID, err))
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, Added{Release: pub.Release.Number, Redirects: len(rules), Undo: d.Undo.Changed(r.Context(), s.Actor, s.Site.ID, before, siteundo.Touched{Releases: []string{site.EnvDev}})})
}

// rulesOf are the redirects of a request by the path of each address, which is
// what a redirect goes by.
func rulesOf(in Redirects) ([]sitebranch.PageRedirect, error) {
	if e := in.Base; e <= 0 {
		return nil, &sitesvc.RefusedError{Msg: "base: the release dev has"}
	}
	seen, out := map[string]bool{}, []sitebranch.PageRedirect{}
	for _, one := range in.Redirects {
		p, ok := sitepaths.PathOf(one.Address)
		if !ok {
			return nil, &sitesvc.RefusedError{Msg: one.Address + " is not an address."}
		}
		to := strings.TrimSpace(one.To)
		if !strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "https://") {
			return nil, &sitesvc.RefusedError{Msg: "A redirect goes to a page of this site, such as /contact, or to an address that starts with https://."}
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, sitebranch.PageRedirect{Page: p, To: to})
	}
	return out, nil
}
