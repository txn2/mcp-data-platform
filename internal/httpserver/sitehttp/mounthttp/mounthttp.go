// Package mounthttp serves the page of the folders a site shows (#3390).
package mounthttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitemounts"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the routes use.
type Deps struct {
	sitereq.Deps
	Folders *sitemounts.Service
	Undo    *siteundo.Service
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/folders", d.list)
	mux.HandleFunc("POST "+base+"/folders/add", d.add)
	mux.HandleFunc("POST "+base+"/folders/change", d.change)
	mux.HandleFunc("POST "+base+"/folders/remove", d.remove)
}

// list handles GET /api/v1/portal/sites/{site}/folders.
//
// @Summary      The folders of Resources that a site shows
// @Description  For someone who manages the site: each folder with its address on the site, whether the caller can open it (state open, gone when it is no longer in Resources, or closed when it is in a library the caller cannot open, of which nothing else is said), how many files it has and the names of the first ones, and the environments that show another folder at the same address. pages has each environment that makes pages from a folder: how many files make how many pages, when, whether files changed since (updating), and each file with a mistake with its line, since when, and the file's id in Resources.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  sitemounts.List
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/folders [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	out, err := d.Folders.Read(r.Context(), s.Site)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// Changed are the folders after a change, and how to take it back.
type Changed struct {
	*sitemounts.List
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// add handles POST /api/v1/portal/sites/{site}/folders/add.
//
// @Summary      Show a folder of Resources on a site
// @Description  Shows the files of a folder the caller can open at an address of the site, in every environment and without a new release. With content each file becomes a page. An address that has a folder is refused.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site      path    string             true   "Site name or id"
// @Param        If-Match  header  string             false  "The version of the list"
// @Param        body      body    sitemounts.Change  true   "The folder"
// @Success      200  {object}  Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/folders/add [post]
func (d Deps) add(w http.ResponseWriter, r *http.Request) { d.set(w, r, false) }

// change handles POST /api/v1/portal/sites/{site}/folders/change.
//
// @Summary      Show another folder at an address of a site
// @Description  Replaces the folder at an address the site has, or whether its files become pages. An environment that shows a folder of its own there keeps it.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site      path    string             true   "Site name or id"
// @Param        If-Match  header  string             false  "The version of the list"
// @Param        body      body    sitemounts.Change  true   "The folder"
// @Success      200  {object}  Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/folders/change [post]
func (d Deps) change(w http.ResponseWriter, r *http.Request) { d.set(w, r, true) }

func (d Deps) set(w http.ResponseWriter, r *http.Request, there bool) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in sitemounts.Change
	if !sitereq.Decode(w, r, &in) {
		return
	}
	d.answer(w, r, s, edit{at: in.Prefix, facts: map[string]any{"prefix": in.Prefix, "scope": in.Scope, "folder": in.Folder, "content": in.Content}, make: func() error {
		return d.Folders.Set(r.Context(), s.Actor, s.Site, in, there)
	}})
}

// Address is an address of the site that shows a folder.
type Address struct {
	Prefix string `json:"prefix" example:"/photos/"`
}

// remove handles POST /api/v1/portal/sites/{site}/folders/remove.
//
// @Summary      Stop showing a folder on a site
// @Description  Removes the folder at an address from every environment. The folder and its files stay in Resources. GET /portal/sites/{site}/files/uses?path=photos/ says which pages use its files.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site      path    string   true   "Site name or id"
// @Param        If-Match  header  string   false  "The version of the list"
// @Param        body      body    Address  true   "The address"
// @Success      200  {object}  Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/folders/remove [post]
func (d Deps) remove(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in Address
	if !sitereq.Decode(w, r, &in) {
		return
	}
	d.answer(w, r, s, edit{at: in.Prefix, facts: map[string]any{"prefix": in.Prefix, "removed": true}, make: func() error {
		return d.Folders.Remove(r.Context(), s.Actor, s.Site, in.Prefix)
	}})
}

// edit is one change of the folders.
type edit struct {
	// at is the address it is about, and facts what is recorded of it.
	at    string
	facts map[string]any
	make  func() error
}

// answer makes a change, records it, and answers the folders after it.
func (d Deps) answer(w http.ResponseWriter, r *http.Request, s *sitereq.Scope, e edit) {
	if clean, err := site.CleanPrefix(e.at); err == nil {
		e.at = clean
	}
	before := d.Undo.Read(r.Context(), s.Site.ID)
	err := e.make()
	e.facts["site"] = s.Site.Name
	s.Record(r.Context(), sitetool.CmdUpdate, e.facts, err)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	st, err := d.Sites.Find(r.Context(), s.Site.ID)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out, err := d.Folders.Read(r.Context(), st)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, Changed{List: out, Undo: d.Undo.Changed(r.Context(), s.Actor, st.ID, before, siteundo.Touched{Folders: []string{e.at}})})
}
