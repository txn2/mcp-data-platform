// Package branchhttp serves branches of a site on the portal (#2893): the
// branches a site has, starting one, and for a branch its check against the
// original, copying the original's changes into it (#3083), the redirects for
// pages it is missing, releasing it and closing it. It also makes a separate
// site from a copy of one (#3256).
package branchhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// auditCopy is the operation a copy into a branch is recorded as in the audit
// log. Only the portal makes one (#3693).
const auditCopy = "branch_copy"

// maxBody bounds a request body: redirects for 500 pages.
const maxBody = 4 << 20

const route = "/api/v1/portal/sites/{site}"

// paramSite names the site in the routes' paths and the audit.
const paramSite = "site"

// paramName is a name, in a sort and in the record of a change.
const paramName = "name"

// Branches is sitebranch.Service.
type Branches interface {
	Start(ctx context.Context, actor sitesvc.Actor, req sitebranch.StartRequest) (*sitebranch.Started, error)
	List(ctx context.Context, actor sitesvc.Actor, ref string) ([]site.BranchSummary, error)
	PlanStart(ctx context.Context, actor sitesvc.Actor, ref, from string) (*sitebranch.StartPlan, error)
	Choose(ctx context.Context, actor sitesvc.Actor, ref string, in []sitebranch.PageRedirect) ([]sitebranch.PageRedirect, error)
	Check(ctx context.Context, actor sitesvc.Actor, ref string) (*sitebranch.Check, error)
	Copy(ctx context.Context, actor sitesvc.Actor, req sitebranch.CopyRequest) (*sitebranch.Copied, error)
	AddRedirects(ctx context.Context, actor sitesvc.Actor, ref string, in []sitebranch.PageRedirect) (*sitesvc.Published, error)
	LeaveGone(ctx context.Context, actor sitesvc.Actor, ref, page string, gone bool) error
	Release(ctx context.Context, actor sitesvc.Actor, req sitebranch.ReleaseRequest) (*sitebranch.Released, error)
	Close(ctx context.Context, actor sitesvc.Actor, ref string) (*sitebranch.Closed, error)
	PlanCopy(ctx context.Context, actor sitesvc.Actor, ref string) (*sitebranch.CopyPlan, error)
	CopySite(ctx context.Context, actor sitesvc.Actor, req sitebranch.SiteCopyRequest) (*sitebranch.SiteCopied, error)
}

// Caller is the person a request is from and how their writes are audited, as
// the team grant routes know them.
type Caller = teamhttp.Caller

// Deps is what the routes read.
type Deps struct {
	Branches Branches
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (Caller, *http.Request, bool)
	// Names are the names of people by address, for the search and the order
	// by owner.
	Names func(ctx context.Context, emails []string) (map[string]string, error)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Register mounts the routes; none where the deployment has no sites.
func Register(mux *http.ServeMux, d Deps) {
	if d.Branches == nil {
		return
	}
	mux.HandleFunc("GET "+route+"/branches", d.list)
	mux.HandleFunc("GET "+route+"/branches/list", d.page)
	mux.HandleFunc("GET "+route+"/branches/plan", d.plan)
	mux.HandleFunc("PUT "+route+"/branch/redirects/chosen", d.choose)
	mux.HandleFunc("POST "+route+"/branches", d.start)
	mux.HandleFunc("GET "+route+"/copies/plan", d.planCopy)
	mux.HandleFunc("POST "+route+"/copies", d.copySite)
	mux.HandleFunc("GET "+route+"/branch/check", d.check)
	mux.HandleFunc("POST "+route+"/branch/copy", d.copyIn)
	mux.HandleFunc("POST "+route+"/branch/redirects", d.redirects)
	mux.HandleFunc("PUT "+route+"/branch/left-gone", d.leftGone)
	mux.HandleFunc("POST "+route+"/branch/release", d.release)
	mux.HandleFunc("POST "+route+"/branch/close", d.end)
}

// list handles GET /api/v1/portal/sites/{site}/branches.
//
// @Summary      A site's branches
// @Description  The branches started from the site, newest first, for someone who manages it: each one's name, owner, what it started from, how many releases it has published since, and for a released or closed one when and by whom.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  List
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branches [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	got, err := d.Branches.List(r.Context(), c.Actor, ref(r))
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, List{Branches: got})
}

// page handles GET /api/v1/portal/sites/{site}/branches/list.
//
// @Summary      A site's branches with search, filters and counts
// @Description  The branches of a site for someone who manages it (#3393), the newest first: each with its owner, what it started from, how many releases it has made and when the last one was, and for one that ended when and by whom. q looks in names, descriptions and owners.
// @Tags         Sites
// @Produce      json
// @Param        site      path   string    true   "Site name or id"
// @Param        q         query  string    false  "Words to find"
// @Param        f.state   query  []string  false  "open or ended; released or closed for one kind of ended"  collectionFormat(multi)
// @Param        f.owner   query  []string  false  "Addresses of owners"  collectionFormat(multi)
// @Param        sort      query  string    false  "name, started or owner; with - the other way"
// @Param        page      query  int       false  "Page, from 1"
// @Param        per_page  query  int       false  "At most 200, 50 without it"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branches/list [get]
func (d Deps) page(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, branchList(nil).Fields())
	if refused, bad := errors.AsType[*listquery.RefusedError](err); bad {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	all, err := d.Branches.List(r.Context(), c.Actor, ref(r))
	if err != nil {
		d.fail(w, r, err)
		return
	}
	emails := make([]string, len(all))
	for i := range all {
		emails[i] = all[i].OwnerEmail
	}
	names, err := d.Names(r.Context(), emails)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	out := Page{}
	out.Items, out.Counts = branchList(names).Of(all, req)
	writeJSON(w, http.StatusOK, out)
}

// plan handles GET /api/v1/portal/sites/{site}/branches/plan.
//
// @Summary      What a new branch would start with
// @Description  For someone who manages the site: the release a branch would start from, and the folders of Resources that the branch would not show because the caller cannot open them, each with who put it on the site. Nothing is created.
// @Tags         Sites
// @Produce      json
// @Param        site  path   string  true   "Site name or id"
// @Param        from  query  string  false  "prod, dev or empty; prod without it"
// @Success      200  {object}  sitebranch.StartPlan
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branches/plan [get]
func (d Deps) plan(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	got, err := d.Branches.PlanStart(r.Context(), c.Actor, ref(r), r.URL.Query().Get("from"))
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// choose handles PUT /api/v1/portal/sites/{site}/branch/redirects/chosen.
//
// @Summary      Choose where missing pages of a branch lead
// @Description  Keeps a redirect for each page given, without a new release of the branch. The redirects are published with the branch when it is released. An empty address takes a choice back. The answer has every choice of the branch.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string         true  "Branch name or id"
// @Param        body  body  RedirectsBody  true  "The choices"
// @Success      200  {object}  RedirectsBody
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/redirects/chosen [put]
func (d Deps) choose(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in RedirectsBody
	if !decode(w, r, &in) {
		return
	}
	all, err := d.Branches.Choose(r.Context(), c.Actor, ref(r), in.Redirects)
	record(r, c, write{sitetool.CmdUpdate, map[string]any{paramSite: ref(r), "redirects_chosen": len(in.Redirects)}, nil}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, RedirectsBody{Redirects: all})
}

// start handles POST /api/v1/portal/sites/{site}/branches.
//
// @Summary      Start a branch of a site
// @Description  Creates a site that is a branch of this one, for someone who manages it, whose persona must hold manage_site. Its first release is a copy of the files this site serves in prod (the default) or dev; empty starts it with none. The caller owns it, and this site's access, domains and application are not copied. Resource folders the caller cannot read are left out and named. A branch cannot be branched.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string     true  "Site name or id"
// @Param        body  body      StartBody  true  "The branch"
// @Success      201   {object}  sitebranch.Started
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branches [post]
func (d Deps) start(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	if !c.CanCreate {
		httpjson.WriteError(w, http.StatusForbidden, "your persona does not include creating sites")
		return
	}
	var in StartBody
	if !decode(w, r, &in) {
		return
	}
	made, err := d.Branches.Start(r.Context(), c.Actor, sitebranch.StartRequest{Original: ref(r), Name: in.Name, Description: in.Description, From: in.From})
	record(r, c, write{sitetool.CmdCreate, map[string]any{paramName: in.Name, sitebranch.FactOriginal: ref(r), "from": in.From}, factsOf(made, err)}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, made)
}

// planCopy handles GET /api/v1/portal/sites/{site}/copies/plan.
//
// @Summary      What a copy of a site takes
// @Description  For someone who manages the site: the environments a new site can be copied from, prod first, each with the release it serves and how many files that has, and how many resource folders would be copied. Someone who can open the site and does not manage it is refused, and anyone else is answered as for a site that does not exist.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  sitebranch.CopyPlan
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/copies/plan [get]
func (d Deps) planCopy(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	got, err := d.Branches.PlanCopy(r.Context(), c.Actor, ref(r))
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// copySite handles POST /api/v1/portal/sites/{site}/copies.
//
// @Summary      Make a new site from a site
// @Description  Creates a separate site from a copy of this one, for someone who manages it, whose persona must hold manage_site: the files prod (the default) or dev serves as release 1 of the new site's dev, and the same resource folders with each environment's own. The caller owns it and nobody else can open it. Domains, access and applications are not copied, and not_copied names the ones this site has. A folder the caller cannot read refuses the copy, and a refused copy leaves no site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string        true  "Site name or id"
// @Param        body  body      SiteCopyBody  true  "The new site"
// @Success      201   {object}  sitebranch.SiteCopied
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/copies [post]
func (d Deps) copySite(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	if !c.CanCreate {
		httpjson.WriteError(w, http.StatusForbidden, "your persona does not include creating sites")
		return
	}
	var in SiteCopyBody
	if !decode(w, r, &in) {
		return
	}
	made, err := d.Branches.CopySite(r.Context(), c.Actor, sitebranch.SiteCopyRequest{Original: ref(r), Name: in.Name, Description: in.Description, From: in.From})
	record(r, c, write{sitetool.CmdCreate, map[string]any{paramName: in.Name, sitebranch.FactCopied: ref(r), "from": in.From}, factsOf(made, err)}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	if !portalperm.Admits(r.Context(), http.MethodGet, "/api/v1/portal/applications") {
		made = made.WithoutApplications()
	}
	writeJSON(w, http.StatusCreated, made)
}

// check handles GET /api/v1/portal/sites/{site}/branch/check.
//
// @Summary      Compare a branch with its original
// @Description  For someone who manages the branch: the files the original's releases changed, added or removed since the branch started, each with how the branch holds it, and the pages the original serves that the branch neither has nor redirects, each with a redirect suggested. Source files are compared for someone who manages the original too, the files it serves for anyone else. At most 500 of each are listed; the totals count every one.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  sitebranch.Check
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/check [get]
func (d Deps) check(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	got, err := d.Branches.Check(r.Context(), c.Actor, ref(r))
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// copyIn handles POST /api/v1/portal/sites/{site}/branch/copy.
//
// @Summary      Copy the original's changes into a branch
// @Description  Puts the original's current version of files it changed since the branch started into the branch's dev, as one release, and removes the ones it removed: the paths named, or every file the branch did not change with all_unchanged. A file the branch changed too is refused unless replace is true, and a path the original did not change is refused. Needs manage access to the branch and to the original. Nothing but the branch's dev is written.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string    true  "Branch name or id"
// @Param        body  body      CopyBody  true  "What to copy"
// @Success      200   {object}  sitebranch.Copied
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/copy [post]
func (d Deps) copyIn(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in CopyBody
	if !decode(w, r, &in) {
		return
	}
	done, err := d.Branches.Copy(r.Context(), c.Actor, sitebranch.CopyRequest{Branch: ref(r), Paths: in.Paths, AllUnchanged: in.AllUnchanged, Replace: in.Replace})
	params := map[string]any{paramSite: ref(r), "paths": len(in.Paths), "all_unchanged": in.AllUnchanged, "replace": in.Replace}
	record(r, c, write{auditCopy, params, factsOf(done, err)}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, done)
}

// redirects handles POST /api/v1/portal/sites/{site}/branch/redirects.
//
// @Summary      Redirect a branch's missing pages
// @Description  Publishes a release into the branch's dev whose _redirects file sends each page given to another, before the rules it had.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string         true  "Site name or id"
// @Param        body  body      RedirectsBody  true  "The redirects"
// @Success      200   {object}  sitesvc.Published
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/redirects [post]
func (d Deps) redirects(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in RedirectsBody
	if !decode(w, r, &in) {
		return
	}
	pub, err := d.Branches.AddRedirects(r.Context(), c.Actor, ref(r), in.Redirects)
	record(r, c, write{sitetool.CmdPublish, map[string]any{paramSite: ref(r), "redirects": len(in.Redirects)}, nil}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pub)
}

// leftGone handles PUT /api/v1/portal/sites/{site}/branch/left-gone.
//
// @Summary      Leave a missing page without a redirect
// @Description  Records that a page the original serves is left without a redirect on the branch, or takes that back. It stays in the check, marked.
// @Tags         Sites
// @Accept       json
// @Param        site  path  string        true  "Site name or id"
// @Param        body  body  LeftGoneBody  true  "The page"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/left-gone [put]
func (d Deps) leftGone(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in LeftGoneBody
	if !decode(w, r, &in) {
		return
	}
	err := d.Branches.LeaveGone(r.Context(), c.Actor, ref(r), in.Page, in.LeftGone)
	record(r, c, write{sitetool.CmdUpdate, map[string]any{paramSite: ref(r), "page": in.Page, "left_gone": in.LeftGone}, nil}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// release handles POST /api/v1/portal/sites/{site}/branch/release.
//
// @Summary      Release a branch into its original
// @Description  Makes a release of the branch a release of its original, with the same files and the branch's redirects, in the original's dev. Needs manage access to both sites. The original's other environments serve what they served until the release is promoted, and its name, domains, access, folders and application are unchanged. The branch is read-only from then on.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string       true  "Site name or id"
// @Param        body  body      ReleaseBody  true  "The release"
// @Success      200   {object}  sitebranch.Released
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/release [post]
func (d Deps) release(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in ReleaseBody
	if !decode(w, r, &in) {
		return
	}
	done, err := d.Branches.Release(r.Context(), c.Actor, sitebranch.ReleaseRequest{Branch: ref(r), Release: in.Release, Note: in.Note})
	record(r, c, write{sitetool.CmdReleaseBranch, map[string]any{paramSite: ref(r), "release": in.Release}, factsOf(done, err)}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, done)
}

// end handles POST /api/v1/portal/sites/{site}/branch/close.
//
// @Summary      Close a branch
// @Description  Ends a branch without releasing it. The original is not changed, and the branch is read-only from then on: its files and releases are kept until it is deleted.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  sitebranch.Closed
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/branch/close [post]
func (d Deps) end(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	done, err := d.Branches.Close(r.Context(), c.Actor, ref(r))
	record(r, c, write{sitetool.CmdCloseBranch, map[string]any{paramSite: ref(r)}, factsOf(done, err)}, err)
	if err != nil {
		d.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, done)
}

// fail answers a refusal for want of access with whom to ask, and any other
// error as the site routes do.
func (d Deps) fail(w http.ResponseWriter, r *http.Request, err error) {
	if refused, ok := errors.AsType[*sitesvc.RefusedError](err); ok && errors.Is(err, site.ErrNotAllowed) {
		httpjson.WriteError(w, http.StatusForbidden, refused.Msg)
		return
	}
	d.Fail(w, r, err)
}

// factsOf is what a branch command that went through says of both sites, nil
// for one that did not.
func factsOf(done interface{ AuditFacts() map[string]any }, err error) map[string]any {
	if err != nil {
		return nil
	}
	return done.AuditFacts()
}

// write is one change as the audit names it: the manage_site command it stands
// for, what it was asked, and the facts the tool's own call records.
type write struct {
	command string
	params  map[string]any
	facts   map[string]any
}

func record(r *http.Request, c Caller, w write, err error) {
	if c.Record == nil {
		return
	}
	if w.facts != nil {
		w.params["result"] = w.facts
	}
	c.Record(r.Context(), w.command, w.params, err)
}

func ref(r *http.Request) string { return r.PathValue(paramSite) }

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}
