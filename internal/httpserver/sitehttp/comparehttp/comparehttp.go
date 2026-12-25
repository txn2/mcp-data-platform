// Package comparehttp serves the portal's comparisons of a site's releases:
// which files changed, by their digests, and what changed in the pages they
// serve (#3571).
package comparehttp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// route is the site's comparisons.
const route = "GET /api/v1/portal/sites/{site}/compare"

// Files compares two releases by path alone: sitesvc.Service.
type Files interface {
	Compare(ctx context.Context, actor sitesvc.Actor, ref string, from, to int) (*sitesvc.Comparison, error)
}

// Pages compares what two sides serve: sitecompare.Service.
type Pages interface {
	Compare(ctx context.Context, actor sitesvc.Actor, req sitecompare.Request) (*sitecompare.Comparison, error)
	Page(ctx context.Context, actor sitesvc.Actor, from, to sitecompare.Side, path string) (*sitecompare.PageDiff, error)
}

// Deps is what the routes read.
type Deps struct {
	Files Files
	Pages Pages
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Register mounts the routes under the portal's sites path.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc(route, d.files)
	mux.HandleFunc(route+"-pages", d.pages)
	mux.HandleFunc(route+"-pages/diff", d.page)
}

// files handles GET /api/v1/portal/sites/{site}/compare.
//
// @Summary      Compare two releases
// @Description  The files changed, added and removed and the redirects added and removed by moving from one release to another, read from each release's file digests. For the people who manage the site.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true   "Site name or id"
// @Param        from  query     int     false  "The release served now; 0 or absent for none"
// @Param        to    query     int     true   "The release that would be served"
// @Success      200   {object}  sitesvc.Comparison
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/compare [get]
func (d Deps) files(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	to, err := strconv.Atoi(q.Get("to"))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "to: a release number")
		return
	}
	from, err := number(q, "from")
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "from: a release number")
		return
	}
	out, err := d.Files.Compare(r.Context(), actor, r.PathValue("site"), from, to)
	d.answer(w, r, out, err)
}

// pages handles GET /api/v1/portal/sites/{site}/compare-pages.
//
// @Summary      Compare the pages two releases serve
// @Description  What changed in what two releases, or two environments, serve (#3571): each path that is not the same, as different, added, removed or whitespace (the same once whitespace is read as one space, except inside pre, textarea, script and style), a different text file with its first differing lines from each side. The counts are the whole site's; pages is the part of the list asked for. For the people who manage the site, and for anyone else only between what environments they can open serve.
// @Tags         Sites
// @Produce      json
// @Param        site          path      string    true   "Site name or id"
// @Param        from          query     string    false  "The earlier side: a release number, an environment, or a branch's as <branch>/dev; the release to was made from when absent"
// @Param        to            query     string    false  "The later side, named as from is; dev when absent"
// @Param        change        query     []string  false  "Only these groups"  Enums(different, added, removed, whitespace)  collectionFormat(multi)
// @Param        path_pattern  query     string    false  "Only the paths this matches, such as *.html or blog/**/*.html"
// @Param        limit         query     int       false  "How many paths, 1 to 200; 25 when absent"
// @Param        offset        query     int       false  "The next_offset of the answer before"
// @Success      200           {object}  sitecompare.Comparison
// @Failure      403           {object}  httpjson.ProblemDetail
// @Failure      404           {object}  httpjson.ProblemDetail
// @Failure      422           {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/compare-pages [get]
func (d Deps) pages(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	from, to, err := sides(r)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	limit, err := number(q, "limit")
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "limit: a number")
		return
	}
	offset, err := number(q, "offset")
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "offset: a number")
		return
	}
	out, err := d.Pages.Compare(r.Context(), actor, sitecompare.Request{
		From: from, To: to, PathPattern: q.Get("path_pattern"), Changes: q["change"], Limit: limit, Offset: offset,
	})
	d.answer(w, r, out, err)
}

// page handles GET /api/v1/portal/sites/{site}/compare-pages/diff.
//
// @Summary      Compare one page of two releases
// @Description  The unified diff of one path as two releases, or two environments, serve it (#3571). Who may read it is as for the list.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true   "Site name or id"
// @Param        from  query     string  false  "The earlier side, as in the list"
// @Param        to    query     string  false  "The later side, as in the list"
// @Param        path  query     string  true   "The file's path, such as about/index.html"
// @Success      200   {object}  sitecompare.PageDiff
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/compare-pages/diff [get]
func (d Deps) page(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	from, to, err := sides(r)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	out, err := d.Pages.Page(r.Context(), actor, from, to, r.URL.Query().Get("path"))
	d.answer(w, r, out, err)
}

// answer writes what a comparison found, or why there is none.
func (d Deps) answer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	// The body is page text of a private site.
	w.Header().Set("Cache-Control", "private, no-store")
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// sides reads from and to.
func sides(r *http.Request) (from, to sitecompare.Side, err error) {
	ref, q := r.PathValue("site"), r.URL.Query()
	if from, err = sitecompare.ParseSide(ref, q.Get("from")); err != nil {
		return from, to, fmt.Errorf("from: %w", err)
	}
	if to, err = sitecompare.ParseSide(ref, q.Get("to")); err != nil {
		return from, to, fmt.Errorf("to: %w", err)
	}
	return from, to, nil
}

// number is a whole number of the query, 0 when it is absent.
func number(q url.Values, name string) (int, error) {
	raw := q.Get(name)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("the parameter %s: a number: %w", name, err)
	}
	return n, nil
}
