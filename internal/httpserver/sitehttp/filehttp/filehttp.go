// Package filehttp serves the pages about a site's files (#3379, #3383,
// #3388, #3389, #3390).
package filehttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitefiles"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/site/siteupload"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// Jobs are the results of publishes and copies (sitestore.Store).
type Jobs interface {
	UnseenJobs(ctx context.Context, siteID string) ([]site.Job, error)
	JobSeen(ctx context.Context, siteID, id string) error
}

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the routes use.
type Deps struct {
	sitereq.Deps
	Files   *sitefiles.Service
	Uploads *siteupload.Service
	Jobs    Jobs
	Ops     func() siteenv.Ops
	Undo    *siteundo.Service
	// PortalURL is where the forms of the platform are.
	PortalURL string
	// Forms are the names of the forms that can be shown on a page.
	Forms func(ctx context.Context) ([]string, error)
}

const (
	// maxList bounds the list of an upload: 20,000 files with their digests.
	maxList = 8 << 20
	// maxChange bounds a file sent as JSON.
	maxChange = 5 << 20
	param     = "path"
	paramSite = "site"
	// factBase is the release a change was made from, in its record.
	factBase = "base"
)

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/files/folder", d.folder)
	mux.HandleFunc("GET "+base+"/files/search", d.search)
	mux.HandleFunc("GET "+base+"/files/uses", d.uses)
	mux.HandleFunc("GET "+base+"/pages", d.pages)
	mux.HandleFunc("POST "+base+"/files/move", d.move)
	mux.HandleFunc("POST "+base+"/files/remove", d.remove)
	mux.HandleFunc("POST "+base+"/files/preview", d.preview)
	mux.HandleFunc("POST "+base+"/uploads/compare", d.compare)
	mux.HandleFunc("PUT "+base+"/uploads/{sha256}", d.put)
	mux.HandleFunc("POST "+base+"/uploads/publish", d.publish)
	mux.HandleFunc("GET "+base+"/jobs/results", d.results)
	mux.HandleFunc("POST "+base+"/jobs/{id}/seen", d.seen)
	mux.HandleFunc("POST "+base+"/forms/replace", d.replaceForms)
}

// Changed is a new release of dev, and how to take it back.
type Changed struct {
	// Release is the release dev has now.
	Release int `json:"release" example:"20"`
	// Files is how many files were changed or deleted.
	Files int          `json:"files" example:"5"`
	Undo  *undo.Ticket `json:"undo,omitempty"`
}

// Moved is a move of files, and how to take it back.
type Moved struct {
	*sitefiles.Moved
	Undo *undo.Ticket `json:"undo,omitempty"`
}

func refOf(r *http.Request) site.Ref {
	env, _ := site.CanonicalEnvironment(r.URL.Query().Get("environment"))
	if env == "" {
		env = site.EnvDev
	}
	return site.Ref{Site: r.PathValue(paramSite), Environment: env, Path: r.URL.Query().Get(param)}
}

func (d Deps) answer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if err = d.Files.Newer(r.Context(), r.PathValue(paramSite), err); err == nil {
		sitereq.WriteJSON(w, http.StatusOK, out)
		return
	}
	if bad, ok := errors.AsType[*textpatch.Error](err); ok {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, bad.Error())
		return
	}
	d.Refuse(w, r, err)
}

// read decodes a request's JSON of at most most bytes.
func read(w http.ResponseWriter, r *http.Request, v any, most int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, most)).Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid JSON, or it is too large.")
		return false
	}
	return true
}

// folder handles GET /api/v1/portal/sites/{site}/files/folder.
//
// @Summary      The files of one folder
// @Description  The folders in a folder of a site with the number of files each has, and a page of its files with the release that changed each last. The people who manage the site see the files it is made from; someone else who can open the environment sees the files it serves. An environment that the caller cannot open answers 403.
// @Tags         Sites
// @Produce      json
// @Param        site         path   string  true   "Site name or id"
// @Param        path         query  string  false  "The folder; the top without it"
// @Param        environment  query  string  false  "dev without it"
// @Param        q            query  string  false  "A part of a file's name, in this folder only"
// @Param        sort         query  string  false  "name, size, kind, changed, or one of them with - before it"
// @Param        page         query  int     false  "The page, from 1"
// @Param        per_page     query  int     false  "Files on a page, at most 200"
// @Success      200  {object}  sitefiles.Folder
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/files/folder [get]
func (d Deps) folder(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, sitefiles.Fields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.Files.Folder(r.Context(), s.Actor, refOf(r), req)
	d.answer(w, r, out, err)
}

// search handles GET /api/v1/portal/sites/{site}/files/search.
//
// @Summary      Search the files of a site
// @Description  The files whose name has the words, up to 50, those whose name starts with them first; and from two characters on, the lines of text that have them, 50 at a time. next is the offset for the following lines.
// @Tags         Sites
// @Produce      json
// @Param        site         path   string  true   "Site name or id"
// @Param        q            query  string  true   "What to find, up to 200 characters"
// @Param        environment  query  string  false  "dev without it"
// @Param        offset       query  int     false  "How many lines to skip"
// @Success      200  {object}  sitefiles.Found
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/files/search [get]
func (d Deps) search(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	ref := refOf(r)
	ref.Path = ""
	out, err := d.Files.Search(r.Context(), s.Actor, ref, r.URL.Query().Get("q"), offset)
	d.answer(w, r, out, err)
}

// pages handles GET /api/v1/portal/sites/{site}/pages.
//
// @Summary      Search the pages of a site
// @Description  The pages an environment serves whose address or title has the words, to choose one from (#3385, #3386, #3394): how many there are, and the first 50, those that start with the words first and the start page before the others. Without q, all of them.
// @Tags         Sites
// @Produce      json
// @Param        site         path   string  true   "Site name or id"
// @Param        q            query  string  false  "A part of an address or title, up to 200 characters"
// @Param        environment  query  string  false  "dev without it"
// @Success      200  {object}  sitefiles.Uses
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/pages [get]
func (d Deps) pages(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	ref := refOf(r)
	ref.Path = ""
	out, err := d.Files.Pages(r.Context(), s.Actor, ref, r.URL.Query().Get("q"))
	d.answer(w, r, out, err)
}

// uses handles GET /api/v1/portal/sites/{site}/files/uses.
//
// @Summary      The pages that use a file
// @Description  How many pages of an environment link to a file, show it or are made with it, and the first 50 of them. For a path that ends in a slash, the pages that use a file of that folder; the address of a folder from Resources is such a path.
// @Tags         Sites
// @Produce      json
// @Param        site         path   string  true   "Site name or id"
// @Param        path         query  string  true   "The file, or a folder with a slash at its end"
// @Param        environment  query  string  false  "dev without it"
// @Success      200  {object}  sitefiles.Uses
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/files/uses [get]
func (d Deps) uses(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	out, err := d.Files.Uses(r.Context(), s.Actor, refOf(r))
	d.answer(w, r, out, err)
}

// change makes a release of dev and answers how to take it back. do answers
// the release and a count of files.
func (d Deps) change(r *http.Request, s *sitereq.Scope, params map[string]any, do func() (int, int, error)) (*Changed, error) {
	before := d.Undo.Read(r.Context(), s.Site.ID)
	release, files, err := do()
	params[paramSite] = s.Site.Name
	s.Record(r.Context(), sitetool.CmdPublish, params, err)
	if err != nil {
		return nil, err
	}
	return &Changed{Release: release, Files: files, Undo: d.Undo.Changed(r.Context(), s.Actor, s.Site.ID, before, siteundo.Touched{Releases: []string{site.EnvDev}})}, nil
}

// move handles POST /api/v1/portal/sites/{site}/files/move.
//
// @Summary      Rename or move a file or a folder
// @Description  Renames a file in dev, or a folder when from ends in a slash; changes the links to it in the other files; and with redirect, sends the old address of each page to the new one. All in one new release of dev. base is the release the person saw: if dev has another one, nothing changes and the answer is 409. With dry_run it only says what would change. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string                 true  "Site name or id"
// @Param        body  body  sitefiles.MoveRequest  true  "What to rename"
// @Success      200  {object}  Moved
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/files/move [post]
func (d Deps) move(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in sitefiles.MoveRequest
	if !sitereq.Decode(w, r, &in) {
		return
	}
	if in.Base <= 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "base: the release dev has")
		return
	}
	if in.DryRun {
		out, err := d.Files.Move(r.Context(), s.Actor, r.PathValue(paramSite), in)
		d.answer(w, r, Moved{Moved: out}, err)
		return
	}
	var moved *sitefiles.Moved
	got, err := d.change(r, s, map[string]any{param: in.From, "to": in.To, factBase: in.Base}, func() (int, int, error) {
		var err error
		if moved, err = d.Files.Move(r.Context(), s.Actor, r.PathValue(paramSite), in); err != nil {
			return 0, 0, err
		}
		return moved.Release, moved.Files, nil
	})
	if err != nil {
		d.answer(w, r, nil, err)
		return
	}
	d.answer(w, r, Moved{Moved: moved, Undo: got.Undo}, nil)
}

// remove handles POST /api/v1/portal/sites/{site}/files/remove.
//
// @Summary      Delete a file or a folder
// @Description  Deletes a file from dev, or everything in a folder when path ends in a slash, in one new release. Earlier releases still have the files. base is the release the person saw: if dev has another one, nothing changes and the answer is 409. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string                   true  "Site name or id"
// @Param        body  body  sitefiles.RemoveRequest  true  "What to delete"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/files/remove [post]
func (d Deps) remove(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in sitefiles.RemoveRequest
	if !sitereq.Decode(w, r, &in) {
		return
	}
	if in.Base <= 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "base: the release dev has")
		return
	}
	out, err := d.change(r, s, map[string]any{param: in.Path, factBase: in.Base, "delete": true}, func() (int, int, error) {
		got, n, err := d.Files.Remove(r.Context(), s.Actor, r.PathValue(paramSite), in)
		if err != nil {
			return 0, 0, err
		}
		return got.Release.Number, n, nil
	})
	d.answer(w, r, out, err)
}

// preview handles POST /api/v1/portal/sites/{site}/files/preview.
//
// @Summary      A page with a change that is not saved
// @Description  Makes a page of dev with the text given for one file, and saves nothing: the page the file becomes, or for a style, a template or data, the first page that uses it, or page. html is the page in one piece, to be shown in a frame with an empty sandbox. If the page cannot be made, failures say why, with the file and the line. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string                    true  "Site name or id"
// @Param        body  body  sitefiles.PreviewRequest  true  "The file and its text, up to 2 MB"
// @Success      200  {object}  sitefiles.Preview
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/files/preview [post]
func (d Deps) preview(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in sitefiles.PreviewRequest
	if !read(w, r, &in, maxChange) {
		return
	}
	out, err := d.Files.Preview(r.Context(), s.Actor, r.PathValue(paramSite), in)
	d.answer(w, r, out, err)
}

// compare handles POST /api/v1/portal/sites/{site}/uploads/compare.
//
// @Summary      What a set of files would change
// @Description  Compares files somebody chose, by name and digest, with the release dev has, before one is sent: the new ones, the changed ones, those the new release would not have any more, whether there is a start page, and what is too large. send are the digests of the files the server does not have yet. Nothing is stored. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Param        body  body  Upload  true  "The files"
// @Success      200  {object}  siteupload.Compared
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/uploads/compare [post]
func (d Deps) compare(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in Upload
	if !read(w, r, &in, maxList) {
		return
	}
	out, err := d.Uploads.Compare(r.Context(), s.Actor, r.PathValue(paramSite), in.Files)
	d.answer(w, r, out, err)
}

// put handles PUT /api/v1/portal/sites/{site}/uploads/{sha256}.
//
// @Summary      Send one file of an upload
// @Description  Keeps one file for the next publish, by the digest of its content. It is held for 24 hours, so an upload that was cut off sends only the files that send of the comparison still names. Only for people who manage the site.
// @Tags         Sites
// @Accept       octet-stream
// @Param        site    path  string  true  "Site name or id"
// @Param        sha256  path  string  true  "The digest of the file, in hex"
// @Success      204
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/uploads/{sha256} [put]
func (d Deps) put(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, d.Sites.Limits().MaxFileBytes))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, "The file exceeds the size limit for site files.")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The upload was incomplete. Upload the file again.")
		return
	}
	if err := d.Uploads.Put(r.Context(), s.Actor, r.PathValue(paramSite), r.PathValue("sha256"), body); err != nil {
		d.Refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// maxSource bounds the name a release says it came from.
const maxSource = 200

// publish handles POST /api/v1/portal/sites/{site}/uploads/publish.
//
// @Summary      Publish the files of an upload
// @Description  Makes a new release of dev from the files, once all of them have arrived. The new release has these files and no others. The answer is the job to follow with GET /portal/sites/{site}/jobs/{id}; it goes on if the page is closed. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Param        body  body  Upload  true  "The files, the note and the name of the folder"
// @Success      202  {object}  site.Job
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/uploads/publish [post]
func (d Deps) publish(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in Upload
	if !read(w, r, &in, maxList) {
		return
	}
	for _, t := range []struct {
		field, text string
		most        int
	}{{"The note", in.Note, site.MaxNote}, {"The name of the folder", in.Source, maxSource}} {
		if err := sitereq.CheckText(t.field, t.text, t.most); err != nil {
			d.Refuse(w, r, err)
			return
		}
	}
	if many := d.Uploads.TooMany(in.Files); many != "" {
		d.Refuse(w, r, &sitesvc.RefusedError{Msg: many})
		return
	}
	ref := r.PathValue(paramSite)
	var held time.Time
	job, err := d.Ops().StartPublish(r.Context(), s.Actor, siteenv.PublishJob{
		Site: ref, Environment: site.EnvDev, Note: in.Note, Source: in.Source,
		Read: func(ctx context.Context) (files []sitesvc.InputFile, err error) {
			files, held, err = d.Uploads.Read(ctx, s.Actor, ref, in.Files)
			return files, err
		},
		Published: func(ctx context.Context, siteID string) {
			if err := d.Uploads.Published(ctx, siteID, in.Files, held); err != nil {
				slog.WarnContext(ctx, "sites: dropping the files of an upload failed", "error", logsan.SanitizeForLog(err.Error()))
			}
		},
	})
	s.Record(r.Context(), sitetool.CmdPublish, map[string]any{paramSite: ref, "files": len(in.Files)}, err)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusAccepted, job)
}

// Results are finished publishes and copies.
type Results struct {
	Items []site.Job `json:"items"`
}

// results handles GET /api/v1/portal/sites/{site}/jobs/results.
//
// @Summary      Finished work that nobody has looked at
// @Description  The publishes and copies of a site that ended and whose result nobody has seen, the newest first, at most 20: what a copy could not bring across, which pages have a form, or why a publish was refused. Only for people who manage the site.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  Results
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/jobs/results [get]
func (d Deps) results(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	jobs, err := d.Jobs.UnseenJobs(r.Context(), s.Site.ID)
	d.answer(w, r, Results{Items: jobs}, err)
}

// seen handles POST /api/v1/portal/sites/{site}/jobs/{id}/seen.
//
// @Summary      Close the result of a publish or a copy
// @Description  Records that somebody has seen a result, so that it is not offered any more. Only for people who manage the site.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Job id"
// @Success      204
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/jobs/{id}/seen [post]
func (d Deps) seen(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	if err := d.Jobs.JobSeen(r.Context(), s.Site.ID, r.PathValue("id")); err != nil {
		d.Refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// replaceForms handles POST /api/v1/portal/sites/{site}/forms/replace.
//
// @Summary      Replace the forms of copied pages
// @Description  Puts a form of the portal where each page has its own form, in one new release of dev. The answers then arrive in the portal. forms names the form by the address of the page; the names are those of GET /portal/sites/{site}/forms. Only for people who manage the site.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string                  true  "Site name or id"
// @Param        body  body  sitefiles.FormsRequest  true  "The pages and their forms"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/forms/replace [post]
func (d Deps) replaceForms(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in sitefiles.FormsRequest
	if !sitereq.Decode(w, r, &in) {
		return
	}
	if err := d.known(r.Context(), in.Forms); err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.change(r, s, map[string]any{"forms": len(in.Forms), factBase: in.Base}, func() (int, int, error) {
		got, err := d.Files.ReplaceForms(r.Context(), s.Actor, r.PathValue(paramSite), d.PortalURL, in)
		if err != nil {
			return 0, 0, err
		}
		return got.Release.Number, len(in.Forms), nil
	})
	d.answer(w, r, out, err)
}

// known refuses a form that the caller is not offered.
func (d Deps) known(ctx context.Context, forms map[string]string) error {
	have := map[string]bool{}
	if d.Forms != nil {
		names, err := d.Forms(ctx)
		if err != nil {
			return err
		}
		for _, n := range names {
			have[n] = true
		}
	}
	for _, name := range forms {
		if !have[name] {
			return &sitesvc.RefusedError{Msg: "The form " + strconv.Quote(name) + " does not exist or cannot be shown on a page."}
		}
	}
	return nil
}
