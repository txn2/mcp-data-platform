// Package shothttp serves the page that takes pictures of a site's pages
// (#3385). A picture belongs to the person who took it: nobody else is told
// that it exists.
package shothttp

import (
	"archive/zip"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/capturehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/siteshots"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the routes use.
type Deps struct {
	sitereq.Deps
	Shots *siteshots.Service
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/captures", d.list)
	mux.HandleFunc("POST "+base+"/environments/{name}/captures", d.take)
	mux.HandleFunc("GET "+base+"/environments/{name}/page-elements", d.elements)
	mux.HandleFunc("GET "+base+"/captures/{id}", d.one)
	mux.HandleFunc("GET "+base+"/captures/{id}/pictures/{number}", d.picture)
	mux.HandleFunc("GET "+base+"/captures/{id}/download", d.download)
	mux.HandleFunc("DELETE "+base+"/captures/{id}", d.remove)
	mux.HandleFunc("POST "+base+"/captures/{id}/restore", d.restore)
}

// List are the pictures a person took.
type List struct {
	Items []siteshots.Shot `json:"items"`
	// Days is how long a picture is kept.
	Days int `json:"days" example:"7"`
}

func (d Deps) refuse(w http.ResponseWriter, r *http.Request, err error) {
	if none, ok := errors.AsType[*siteshots.NotFoundError](err); ok {
		httpjson.WriteError(w, http.StatusNotFound, none.Error())
		return
	}
	d.Refuse(w, r, err)
}

// environment is the scope of a request about an environment, for somebody who
// can open it.
func (d Deps) environment(w http.ResponseWriter, r *http.Request) (*sitereq.Scope, *http.Request, bool) {
	s, r, ok := d.Scope(w, r)
	if ok && !s.Sees(r.PathValue("name")) {
		d.Refuse(w, r, site.ErrNoEnvironment)
		return nil, nil, false
	}
	return s, r, ok
}

// take handles POST /api/v1/portal/sites/{site}/environments/{name}/captures.
//
// @Summary      Take a picture of a page, as a job
// @Description  Draws a page as the caller sees it, as POST /portal/sites/{site}/environments/{name}/capture does with the same body, in the background. The answer is the job to follow with GET /portal/sites/{site}/jobs/{id}: phase is what it does now, step of steps; result.shot is the id of the picture at the end, and error says why there is none. The picture is kept for 7 days for the caller only. A caller may capture 10 pages a minute.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string            true  "Site name or id"
// @Param        name  path  string            true  "Environment"
// @Param        body  body  capturehttp.Body  true  "The page"
// @Success      202  {object}  site.Job
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/captures [post]
func (d Deps) take(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.environment(w, r)
	if !ok {
		return
	}
	var in capturehttp.Body
	if !sitereq.Decode(w, r, &in) {
		return
	}
	req := sitecapture.Request{
		Site: s.Site.ID, Environment: r.PathValue("name"), Path: in.Path, Size: in.Size, Sizes: in.Sizes, FullPage: in.FullPage, Look: in.Look, AllowWrites: in.AllowWrites,
	}
	if err := req.Check(); err != nil {
		d.Refuse(w, r, err)
		return
	}
	job, err := d.Shots.Start(r.Context(), s.Actor, s.Site, req)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusAccepted, job)
}

// elements handles GET /api/v1/portal/sites/{site}/environments/{name}/page-elements.
//
// @Summary      The buttons, links, fields, headings and pictures of a page
// @Description  Opens a page as the caller sees it and lists what is on it by the name a person reads, with a CSS selector and its place, to choose from in a step or as the part of the page in a picture. It counts as one of the 10 pages a caller may capture in a minute, and keeps nothing. A finished picture has the same list in found.places.
// @Tags         Sites
// @Produce      json
// @Param        site   path   string  true   "Site name or id"
// @Param        name   path   string  true   "Environment"
// @Param        path   query  string  false  "The page, / without it"
// @Param        size   query  string  false  "phone, tablet or desktop"
// @Param        width  query  int     false  "In place of size, the width of the screen"
// @Success      200  {object}  headless.Places
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/page-elements [get]
func (d Deps) elements(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.environment(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	width, _ := strconv.Atoi(q.Get("width"))
	got, err := d.Shots.Capture.Capture(r.Context(), s.Actor, sitecapture.Request{
		Site: s.Site.ID, Environment: r.PathValue("name"), Path: q.Get("path"), Size: q.Get("size"), Look: sitecapture.Look{Width: width}, Places: true,
	})
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	if got.Places == nil {
		got.Places = &headless.Places{Elements: []headless.Place{}, Marked: map[string]headless.Place{}}
	}
	sitereq.WriteJSON(w, http.StatusOK, got.Places)
}

// list handles GET /api/v1/portal/sites/{site}/captures.
//
// @Summary      The pictures the caller took of a site
// @Description  The caller's own pictures of the last 7 days of the environments they can open, the newest first, at most 100. Another person's are never shown or counted.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  List
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/captures [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	items, err := d.Shots.List(r.Context(), s.Site.ID, s.Actor.Email, s.Open)
	if err != nil {
		d.refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, List{Items: items, Days: siteshots.KeptDays})
}

func (d Deps) shot(w http.ResponseWriter, r *http.Request) (*sitereq.Scope, *siteshots.Shot, bool) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return nil, nil, false
	}
	got, err := d.Shots.One(r.Context(), s.Site.ID, s.Actor.Email, s.Open, r.PathValue("id"))
	if err != nil {
		d.refuse(w, r, err)
		return nil, nil, false
	}
	return s, got, true
}

// one handles GET /api/v1/portal/sites/{site}/captures/{id}.
//
// @Summary      One picture and what was found on the page
// @Description  A picture of the caller's: its parts, and in found the files that did not load, the accessibility problems, the data the page saved and what is on the page. found.places.marked has the place of the element each accessibility problem names, by the selector the problem has.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Picture id"
// @Success      200  {object}  siteshots.Shot
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/captures/{id} [get]
func (d Deps) one(w http.ResponseWriter, r *http.Request) {
	if _, got, ok := d.shot(w, r); ok {
		sitereq.WriteJSON(w, http.StatusOK, got)
	}
}

// fileName is what a picture is saved as.
func fileName(shot *siteshots.Shot, n int) string {
	p := shot.Pictures[n]
	name := strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, shot.Path[:min(len(shot.Path), 60)]), "-")
	if name == "" {
		name = "start"
	}
	name += "-" + p.Size
	if len(shot.Pictures) > 1 {
		name = fmt.Sprintf("%s-%d", name, n+1)
	}
	return name + sitecapture.Extension(p.ContentType)
}

// picture handles GET /api/v1/portal/sites/{site}/captures/{id}/pictures/{number}.
//
// @Summary      The image of a picture
// @Description  One image of a picture of the caller's, from 1 in the order of its pictures.
// @Tags         Sites
// @Produce      png
// @Param        site    path  string  true  "Site name or id"
// @Param        id      path  string  true  "Picture id"
// @Param        number  path  int     true  "Which image, from 1"
// @Success      200
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/captures/{id}/pictures/{number} [get]
func (d Deps) picture(w http.ResponseWriter, r *http.Request) {
	s, shot, ok := d.shot(w, r)
	if !ok {
		return
	}
	n, _ := strconv.Atoi(r.PathValue("number"))
	body, err := d.Shots.Image(r.Context(), s.Site.ID, shot, n-1)
	if err != nil {
		d.refuse(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	blobserve.Serve(w, r, blobserve.Options{Name: fileName(shot, n-1), ContentType: shot.Pictures[n-1].ContentType, Data: body})
}

// download handles GET /api/v1/portal/sites/{site}/captures/{id}/download.
//
// @Summary      All images of a picture as a .zip file
// @Tags         Sites
// @Produce      application/zip
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Picture id"
// @Success      200
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/captures/{id}/download [get]
func (d Deps) download(w http.ResponseWriter, r *http.Request) {
	s, shot, ok := d.shot(w, r)
	if !ok {
		return
	}
	bodies := make([][]byte, len(shot.Pictures))
	for i := range shot.Pictures {
		body, err := d.Shots.Image(r.Context(), s.Site.ID, shot, i)
		if err != nil {
			d.refuse(w, r, err)
			return
		}
		bodies[i] = body
	}
	first := fileName(shot, 0)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.TrimSuffix(first, path.Ext(first))+`.zip"`)
	z := zip.NewWriter(w)
	for i, body := range bodies {
		f, err := z.CreateHeader(&zip.FileHeader{Name: fileName(shot, i), Method: zip.Store, Modified: shot.CreatedAt})
		if err != nil {
			return
		}
		if _, err := f.Write(body); err != nil {
			return
		}
	}
	_ = z.Close()
}

func (d Deps) change(w http.ResponseWriter, r *http.Request, back bool) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	act := d.Shots.Delete
	if back {
		act = d.Shots.Restore
	}
	if err := act(r.Context(), s.Site.ID, s.Actor.Email, s.Open, r.PathValue("id")); err != nil {
		d.refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// remove handles DELETE /api/v1/portal/sites/{site}/captures/{id}.
//
// @Summary      Delete a picture
// @Description  Deletes a picture of the caller's. It can be brought back for an hour with POST /portal/sites/{site}/captures/{id}/restore.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Picture id"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/captures/{id} [delete]
func (d Deps) remove(w http.ResponseWriter, r *http.Request) { d.change(w, r, false) }

// restore handles POST /api/v1/portal/sites/{site}/captures/{id}/restore.
//
// @Summary      Bring back a deleted picture
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Picture id"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/captures/{id}/restore [post]
func (d Deps) restore(w http.ResponseWriter, r *http.Request) { d.change(w, r, true) }
