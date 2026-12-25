// Package releasehttp serves the pages about a site's releases (#3384, #3391,
// #3392).
package releasehttp

import (
	"bytes"
	"cmp"
	"context"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitereleases"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
)

// Objects reads a stored picture.
type Objects interface {
	GetObject(ctx context.Context, bucket, key string) ([]byte, string, error)
}

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the routes read.
type Deps struct {
	sitereq.Deps
	Releases *sitereleases.Service
	Exports  *sitetool.Exports
	Objects  Objects
	Bucket   string
}

const one = base + "/releases/{number}"

// paramNumber is the release in an address.
const paramNumber = "number"

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/releases/list", d.list)
	mux.HandleFunc("GET "+base+"/environments/{name}/earlier", d.earlier)
	mux.HandleFunc("GET "+one+"/facts", d.facts)
	mux.HandleFunc("GET "+one+"/changes/list", d.changes)
	mux.HandleFunc("GET "+one+"/files/list", d.files)
	mux.HandleFunc("GET "+one+"/redirects/list", d.redirects)
	mux.HandleFunc("GET "+one+"/gone", d.gone)
	mux.HandleFunc("GET "+one+"/picture", d.picture)
	mux.HandleFunc("GET "+one+"/download", d.download)
}

func reader(s *sitereq.Scope) sitereleases.Reader {
	return sitereleases.Reader{Manage: s.Perms.Manage, Open: s.Open}
}

func number(raw, field string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, &listquery.RefusedError{Msg: field + ": a release number"}
	}
	return n, nil
}

// answer writes what a read gave.
func (d Deps) answer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// list handles GET /api/v1/portal/sites/{site}/releases/list.
//
// @Summary      The Releases page
// @Description  A page of the site's releases, the newest first, and those that environments serve now in online. q finds text in a note, the name of a file that a release added or changed, the name or address of the person, and a release number. The state is kept, leaving (leaving.at says when its files will be deleted) or deleted. Someone who does not manage the site is told only of environments they can open, and not where a release came from.
// @Tags         Sites
// @Produce      json
// @Param        site           path   string  true   "Site name or id"
// @Param        q              query  string  false  "Text to find"
// @Param        f.environment  query  string  false  "Releases that were in this environment"
// @Param        f.person       query  string  false  "The email address of who published it"
// @Param        f.state        query  string  false  "kept, leaving or deleted"
// @Param        sort           query  string  false  "number or -number"
// @Param        page           query  int     false  "The page, from 1"
// @Param        per_page       query  int     false  "Rows on a page"
// @Success      200  {object}  sitereleases.List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/list [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, sitereleases.Fields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.Releases.List(r.Context(), s.Site, reader(s), req)
	d.answer(w, r, out, err)
}

// facts handles GET /api/v1/portal/sites/{site}/releases/{number}/facts.
//
// @Summary      One release as the Releases page has it
// @Description  The row of GET /portal/sites/{site}/releases/list for one release, and its place in that list: previous, next, position and total. The search, filters and sort of the list can be given, so that the place is in the list that was open.
// @Tags         Sites
// @Produce      json
// @Param        site    path  string  true  "Site name or id"
// @Param        number  path  int     true  "Release number"
// @Param        q              query  string  false  "As in the list"
// @Param        f.environment  query  string  false  "As in the list"
// @Param        f.person       query  string  false  "As in the list"
// @Param        f.state        query  string  false  "As in the list"
// @Param        sort           query  string  false  "As in the list"
// @Success      200  {object}  sitereleases.One
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/facts [get]
func (d Deps) facts(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	n, err := number(r.PathValue(paramNumber), paramNumber)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	req, err := listquery.Read(r, sitereleases.Fields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.Releases.One(r.Context(), s.Site, reader(s), n, req)
	d.answer(w, r, out, err)
}

// The releases an environment can go back to are read five at a time, as the
// dialog shows them, and at most fifty.
const (
	earlierFirst = 5
	earlierMost  = 50
)

// earlier handles GET /api/v1/portal/sites/{site}/environments/{name}/earlier.
//
// @Summary      The releases an environment can go back to
// @Description  The releases the environment served before and whose files are kept, the last one first, each with files_back, the number of files that would change. default is the one that a rollback without a number takes. Only for someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site    path   string  true   "Site name or id"
// @Param        name    path   string  true   "The environment"
// @Param        offset  query  int     false  "How many to skip"
// @Param        limit   query  int     false  "How many to answer, 5 without it, at most 50"
// @Success      200  {object}  sitereleases.EarlierList
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/earlier [get]
func (d Deps) earlier(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	name, _ := site.CanonicalEnvironment(r.PathValue("name"))
	env := s.Site.Environment(name)
	if env == nil {
		d.Refuse(w, r, site.ErrNoEnvironment)
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		limit = earlierFirst
	}
	out, err := d.Releases.Earlier(r.Context(), s.Site, env, max(offset, 0), min(limit, earlierMost))
	d.answer(w, r, out, err)
}

// changes handles GET /api/v1/portal/sites/{site}/releases/{number}/changes/list.
//
// @Summary      The files a release changed
// @Description  The files that are different between two releases, by name. Without from, the other release is the one this one was made from, and for one published whole the one before it. The text of a file in a release is GET /portal/sites/{site}/file/content with path and release, and the changed lines are GET /portal/sites/{site}/file/diff. Only for someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site      path   string  true   "Site name or id"
// @Param        number    path   int     true   "Release number"
// @Param        from      query  int     false  "The release to compare with"
// @Param        q         query  string  false  "A part of a file's name"
// @Param        f.change  query  string  false  "added, changed or deleted"
// @Param        page      query  int     false  "The page, from 1"
// @Param        per_page  query  int     false  "Rows on a page"
// @Success      200  {object}  sitereleases.Changes
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/changes/list [get]
func (d Deps) changes(w http.ResponseWriter, r *http.Request) {
	in, ok := d.part(w, r, sitereleases.ChangeFields())
	if !ok {
		return
	}
	from, err := d.from(in.r, in.scope, in.number)
	if err != nil {
		d.Refuse(w, in.r, err)
		return
	}
	out, err := d.Releases.Changes(in.r.Context(), in.scope.Site, from, in.number, in.list)
	d.answer(w, in.r, out, err)
}

// from is the release to compare n with: the one asked for, or the one it was
// made from, which for one published whole is the one before it.
func (d Deps) from(r *http.Request, s *sitereq.Scope, n int) (int, error) {
	if raw := r.URL.Query().Get("from"); raw != "" {
		return number(raw, "from")
	}
	rel, err := d.Releases.Store.Release(r.Context(), s.Site.ID, n)
	if err != nil {
		return 0, err
	}
	return cmp.Or(rel.Base, n-1), nil
}

// asked is what a list inside one release is asked for.
type asked struct {
	scope  *sitereq.Scope
	number int
	list   listquery.Request
	// r is the request with its caller.
	r *http.Request
}

// part reads what the lists inside one release are asked for.
func (d Deps) part(w http.ResponseWriter, r *http.Request, f listquery.Fields) (asked, bool) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return asked{}, false
	}
	n, err := number(r.PathValue(paramNumber), paramNumber)
	if err != nil {
		d.Refuse(w, r, err)
		return asked{}, false
	}
	req, err := listquery.Read(r, f)
	if err != nil {
		d.Refuse(w, r, err)
		return asked{}, false
	}
	return asked{scope: s, number: n, list: req, r: r}, true
}

// files handles GET /api/v1/portal/sites/{site}/releases/{number}/files/list.
//
// @Summary      The files of a release
// @Description  A page of the files a release serves. Only for someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site      path   string  true   "Site name or id"
// @Param        number    path   int     true   "Release number"
// @Param        q         query  string  false  "A part of a file's name"
// @Param        sort      query  string  false  "path, size, or either with - before it"
// @Param        page      query  int     false  "The page, from 1"
// @Param        per_page  query  int     false  "Rows on a page"
// @Success      200  {object}  sitereleases.Files
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/files/list [get]
func (d Deps) files(w http.ResponseWriter, r *http.Request) {
	in, ok := d.part(w, r, sitereleases.FileFields())
	if !ok {
		return
	}
	out, err := d.Releases.Files(in.r.Context(), in.scope.Site, in.number, in.list)
	d.answer(w, in.r, out, err)
}

// redirects handles GET /api/v1/portal/sites/{site}/releases/{number}/redirects/list.
//
// @Summary      The redirects of a release
// @Description  A page of the redirects of a release, in the order they are read in. q finds a part of either address. Only for someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site      path   string  true   "Site name or id"
// @Param        number    path   int     true   "Release number"
// @Param        q         query  string  false  "A part of an address"
// @Param        page      query  int     false  "The page, from 1"
// @Param        per_page  query  int     false  "Rows on a page"
// @Success      200  {object}  sitereleases.Redirects
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/redirects/list [get]
func (d Deps) redirects(w http.ResponseWriter, r *http.Request) {
	in, ok := d.part(w, r, sitereleases.RedirectFields())
	if !ok {
		return
	}
	out, err := d.Releases.Redirects(in.r.Context(), in.scope.Site, in.number, in.list)
	d.answer(w, in.r, out, err)
}

// gone handles GET /api/v1/portal/sites/{site}/releases/{number}/gone.
//
// @Summary      Where a file that is not in a release went
// @Description  The last release before this one that has the file, and the release that deleted it with who made it and when. last_in is 0 if no release that is kept has it. Only for someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site    path   string  true  "Site name or id"
// @Param        number  path   int     true  "Release number"
// @Param        path    query  string  true  "The file"
// @Success      200  {object}  sitereleases.Gone
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/gone [get]
func (d Deps) gone(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	n, err := number(r.PathValue(paramNumber), paramNumber)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.Releases.Gone(r.Context(), s.Site, n, r.URL.Query().Get("path"))
	d.answer(w, r, out, err)
}

const errNoPicture = "There is no picture of this release."

// picture handles GET /api/v1/portal/sites/{site}/releases/{number}/picture.
//
// @Summary      The picture of a release's start page
// @Description  The picture that was drawn when an environment served the release: one of the pictures its row names. 404 if there is none, or for an environment the caller cannot open.
// @Tags         Sites
// @Produce      png
// @Param        site         path   string  true  "Site name or id"
// @Param        number       path   int     true  "Release number"
// @Param        environment  query  string  true  "The environment, one of pictures"
// @Success      200  {file}    file
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/picture [get]
func (d Deps) picture(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	n, err := number(r.PathValue(paramNumber), paramNumber)
	env, _ := site.CanonicalEnvironment(r.URL.Query().Get("environment"))
	if err != nil || !s.Sees(env) || d.Objects == nil {
		httpjson.WriteError(w, http.StatusNotFound, errNoPicture)
		return
	}
	key, err := d.Releases.PictureKey(r.Context(), s.Site.ID, n, env)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	if key == "" {
		httpjson.WriteError(w, http.StatusNotFound, errNoPicture)
		return
	}
	body, _, err := d.Objects.GetObject(r.Context(), d.Bucket, key)
	if err != nil {
		slog.WarnContext(r.Context(), "sites: reading the picture of a release failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusNotFound, errNoPicture)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, "", s.Site.UpdatedAt, bytes.NewReader(body))
}

// download handles GET /api/v1/portal/sites/{site}/releases/{number}/download.
//
// @Summary      Download a release as a .zip file
// @Description  The files of the release as a .zip file, with no copy in Resources. With source=true, the files for changing it, which can be published again. Only for someone who manages the site. POST /portal/sites/{site}/releases/{number}/export saves the same file in Resources.
// @Tags         Sites
// @Produce      application/zip
// @Param        site    path   string  true   "Site name or id"
// @Param        number  path   int     true   "Release number"
// @Param        source  query  bool    false  "The files for changing the website"
// @Success      200  {file}    file
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/download [get]
func (d Deps) download(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	n, err := number(r.PathValue(paramNumber), paramNumber)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	if d.Exports == nil {
		d.Refuse(w, r, &sitesvc.RefusedError{Msg: "This release cannot be downloaded, because the storage for files is not set up."})
		return
	}
	zip, err := d.Exports.Zip(r.Context(), s.Actor, sitetool.ExportRequest{
		Site: s.Site.ID, Release: n, Rendered: r.URL.Query().Get("source") != "true",
	})
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": zip.Name}))
	w.Header().Set("Cache-Control", "no-store")
	if err := zip.Write(w); err != nil {
		slog.WarnContext(r.Context(), "sites: the download of a release stopped", "error", logsan.SanitizeForLog(err.Error()))
		panic(http.ErrAbortHandler) // the browser must not keep half a file as a whole one
	}
}
