package filelist

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/itemuses"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const (
	base    = "/api/v1/portal/resources"
	notHere = "not found"
	pathID  = "id"
)

// Files reads one file.
type Files interface {
	Get(ctx context.Context, id string) (*resource.Resource, error)
}

// Config is what the routes read.
type Config struct {
	Store *Store
	Files Files
	// Caller is who asks, as the resources API judges them.
	Caller func(r *http.Request, user *access.User) (Caller, error)
	// Opens records that a person opened a file.
	Opens interface {
		RecordOpen(ctx context.Context, userID string, kind library.Kind, id string) error
	}
	// Who answers who can open a file.
	Who interface {
		WriteFile(w http.ResponseWriter, r *http.Request, c resource.Claims, f *resource.Resource)
	}
	// Routes serves the routes of one file and of projects, which a change to
	// several goes through, and Undo keeps what takes such a change back.
	Routes http.Handler
	Undo   *undo.Steps
}

type api struct{ cfg Config }

// Mount returns the hook that registers the routes on the portal's mux.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, _ *access.Checker) {
		a := &api{cfg: cfg}
		mux.HandleFunc("GET "+base+"/list", a.list)
		mux.HandleFunc("GET "+base+"/libraries", a.libraries)
		mux.HandleFunc("GET "+base+"/folders", a.folders)
		mux.HandleFunc("GET "+base+"/people", a.people)
		mux.HandleFunc("GET "+base+"/{id}/place", a.place)
		mux.HandleFunc("GET "+base+"/{id}/who-can-open", a.who)
		mux.HandleFunc("GET "+base+"/{id}/uses", a.uses)
		mux.HandleFunc("GET "+base+"/{id}/ended-share", a.ended)
		mux.HandleFunc("POST "+base+"/{id}/opened", a.opened)
		mux.HandleFunc("POST "+base+"/bulk", newBulk(cfg).serve)
	}
}

func (a *api) caller(w http.ResponseWriter, r *http.Request) (Caller, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return Caller{}, false
	}
	c, err := a.cfg.Caller(r, user)
	switch {
	case errors.Is(err, resource.ErrForbidden):
		httpjson.WriteError(w, http.StatusForbidden, "your persona does not have access to Resources")
	case err != nil:
		refuse(w, r, err)
	}
	return c, err == nil
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrNoLibrary) {
		httpjson.WriteError(w, http.StatusNotFound, ErrNoLibrary.Error())
		return
	}
	assetlist.Refuse(w, r, err)
}

func placeOf(r *http.Request) Place {
	q := r.URL.Query()
	direct, _ := strconv.ParseBool(q.Get("direct"))
	return Place{Library: q.Get("library"), Path: strings.Trim(q.Get("path"), "/"), Direct: direct}
}

func asked(r *http.Request, c Caller) (Asked, error) {
	req, err := listquery.Read(r, c.Fields())
	if err != nil {
		return Asked{}, wrapped(err)
	}
	only := r.URL.Query().Get("only")
	if only != "" && only != Rows && only != Numbers {
		return Asked{}, &listquery.RefusedError{Msg: "only is rows or counts"}
	}
	cond, err := linkfilter.Attributed(r.Context(), r, linkfilter.KindResource, fileID)
	in := Asked{Request: req, Place: placeOf(r), Attributes: cond, Only: only}
	if err != nil {
		return in, wrapped(err)
	}
	switch group := r.URL.Query().Get("group"); group {
	case "":
	case Uploads:
		in.ByUpload = true
		return in, checkUploads(in)
	default:
		return in, &listquery.RefusedError{Msg: "group is uploads"}
	}
	return in, nil
}

// list handles GET /api/v1/portal/resources/list.
//
// @Summary      List files with filters and counts
// @Description  The files the caller can open, a page at a time (#3349, #3350, #3351). library and path say where to look, everywhere without them; direct=true leaves out subfolders, so without path it lists the top level of the library (#3636). Every filter works beside every other. q finds words in the name, description, folder and tags, and in the text of the file, those with the words in their name first; found is the text around the words when they are only there. shared says who shared the file with the caller. A file the caller has through a share alone does not say its folder. A project the caller cannot open is left out and named in removed_filters. A library the caller cannot open answers 404. The numbers beside the filters are counted over every file: only=rows answers without them, with total as far as this page and capped when more files follow, and only=counts answers without the files (#3613). group=uploads makes one row of the files that one person put into one folder within an hour, the newest of them with upload saying how many (#3670).
// @Tags         Resources
// @Produce      json
// @Param        only         query  string    false  "rows or counts: that part of the answer alone"
// @Param        group        query  string    false  "uploads: what one person put into one folder within an hour is one row; answers as only=rows does, with sort=-changed and the first page alone"
// @Param        library      query  string    false  "mine, shared, global, projects, outside, colleagues, persona:<name>, project:<id> or user:<address or id>"
// @Param        path         query  string    false  "A folder of the library"
// @Param        direct       query  bool      false  "Without the files of its subfolders; without path, only those at the top level of the library"
// @Param        q            query  string    false  "Words to find, at most 500 characters"
// @Param        f.group      query  []string  false  "pictures, documents, tables, media or other"  collectionFormat(multi)
// @Param        f.kind       query  []string  false  "Kinds, such as csv or pdf"  collectionFormat(multi)
// @Param        f.tag        query  []string  false  "Any of these tags, without case"  collectionFormat(multi)
// @Param        f.person     query  []string  false  "Addresses of the people who uploaded"  collectionFormat(multi)
// @Param        f.changed    query  string    false  "1h, 24h, 7d, 30d or days, such as 2026-12-01..2026-12-05"
// @Param        f.project    query  []string  false  "Project ids, only:<id> without its sub-projects, or none"  collectionFormat(multi)
// @Param        f.may        query  []string  false  "read or change: what a share lets the caller do"  collectionFormat(multi)
// @Param        f.shared_by  query  []string  false  "Addresses of the people who shared"  collectionFormat(multi)
// @Param        f.new        query  string    false  "yes: shared with the caller and not opened by them, or from outside and opened by nobody"
// @Param        f.unopened   query  string    false  "30d: nobody opened it in the last 30 days; administrators only"
// @Param        attr         query  []string  false  "An attribute, as <group>.<attribute>:<op>:<value>"  collectionFormat(multi)
// @Param        sort         query  string    false  "name, changed, size, person or shared; a leading minus turns it around"
// @Param        page         query  int       false  "Page, from 1"
// @Param        per_page     query  int       false  "Files a page, at most 200 (default 50)"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	in, err := asked(r, c)
	if err != nil {
		refuse(w, r, err)
		return
	}
	page, err := a.cfg.Store.List(r.Context(), c, in)
	answer(w, r, page, err)
}

func answer(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, body)
}

// place handles GET /api/v1/portal/resources/{id}/place.
//
// @Summary      Where a file is in a list
// @Description  The files before and after one, its position and how many there are, in the list the same parameters give at /portal/resources/list (#3353). position is 0 when that list does not hold the file, which is also the answer for one the caller cannot open.
// @Tags         Resources
// @Produce      json
// @Param        id  path  string  true  "Resource ID"
// @Success      200  {object}  listquery.Place
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/{id}/place [get]
func (a *api) place(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	in, err := asked(r, c)
	if err != nil {
		refuse(w, r, err)
		return
	}
	out, err := a.cfg.Store.Place(r.Context(), c, in, r.PathValue(pathID))
	answer(w, r, out, err)
}

// libraries handles GET /api/v1/portal/resources/libraries.
//
// @Summary      List the libraries with what each holds
// @Description  Every library the caller can open, with the number of files, their size, the newest file and whether the caller can add files (#3349): their own, what is shared with them, Global, each persona's and each project's, and as one entry each the people from outside and, for an administrator, the colleagues.
// @Tags         Resources
// @Produce      json
// @Success      200  {object}  Libraries
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/libraries [get]
func (a *api) libraries(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	out, err := a.cfg.Store.Libraries(r.Context(), c)
	answer(w, r, out, err)
}

// folders handles GET /api/v1/portal/resources/folders.
//
// @Summary      List folders with what each holds
// @Description  The folders directly in a library or folder, each with the number of files in it and below, their size and the newest one (#3349). With q, the folders at any depth whose name or description has every word (#3350), in every library when none is named. folder is the folder asked for, null when it is not there. The folders of files that are only shared with the caller are not told.
// @Tags         Resources
// @Produce      json
// @Param        library  query  string  false  "As for the list of files; needed without q"
// @Param        path     query  string  false  "A folder of the library"
// @Param        q        query  string  false  "Words to find, at most 500 characters"
// @Success      200  {object}  Folders
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/folders [get]
func (a *api) folders(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, listquery.Fields{MaxSearch: maxSearch})
	p := placeOf(r)
	if err == nil && req.Query == "" && p.Library == "" {
		err = &listquery.RefusedError{Msg: "name a library, or words to find"}
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	p.Direct = false
	out, err := a.cfg.Store.Folders(r.Context(), c, p, req.Query)
	answer(w, r, out, err)
}

// people handles GET /api/v1/portal/resources/people.
//
// @Summary      List people with their files
// @Description  of=outside is each person from outside, for a caller whose persona sees their files, and of=colleagues each colleague who has files, for an administrator (#3352). Each has the number of files, their size, the newest one and, from outside, how many nobody here has opened, with the person responsible for them. The one whose newest file is the last is first. library is their folder for the other lists.
// @Tags         Resources
// @Produce      json
// @Param        of         query  string    true   "outside or colleagues"
// @Param        q          query  string    false  "Words in a name, an address or a persona"
// @Param        f.persona  query  []string  false  "Personas"  collectionFormat(multi)
// @Param        f.new      query  string    false  "yes: with files nobody here has opened"
// @Param        sort       query  string    false  "name, files, size or newest; a leading minus turns it around"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "People a page, at most 200 (default 50)"
// @Success      200  {object}  PeoplePage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/people [get]
func (a *api) people(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, peopleList.Fields())
	of := r.URL.Query().Get("of")
	switch {
	case err != nil:
	case of != Outside && of != Colleagues:
		err = &listquery.RefusedError{Msg: "of is outside or colleagues"}
	case !c.Claims.IsAdmin && (of == Colleagues || !c.seesOutside()):
		err = ErrNoLibrary
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	out, err := a.cfg.Store.People(r.Context(), c, of == Outside, req)
	answer(w, r, out, err)
}

// file reads a file the caller can open, writing the refusal itself: one that
// is not there and one that is not theirs answer the same.
func (a *api) file(w http.ResponseWriter, r *http.Request) (Caller, *resource.Resource, bool) {
	c, ok := a.caller(w, r)
	if !ok {
		return c, nil, false
	}
	f, err := a.cfg.Files.Get(r.Context(), r.PathValue(pathID))
	if err != nil && !resource.IsNotFound(err) {
		refuse(w, r, err)
		return c, nil, false
	}
	if err != nil || !resource.CanAccessResource(c.Claims, f) {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return c, nil, false
	}
	return c, f, true
}

// opened handles POST /api/v1/portal/resources/{id}/opened.
//
// @Summary      Record that I opened a file
// @Description  The page of a file reports that it was opened (#3351, #3352): the file is no longer new to the caller, and a file from outside no longer new to anyone. One the caller cannot open answers 404 and records nothing.
// @Tags         Resources
// @Param        id  path  string  true  "Resource ID"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/{id}/opened [post]
func (a *api) opened(w http.ResponseWriter, r *http.Request) {
	c, f, ok := a.file(w, r)
	if !ok {
		return
	}
	if err := a.cfg.Opens.RecordOpen(r.Context(), c.Key, "resource", f.ID); err != nil {
		refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// who handles GET /api/v1/portal/resources/{id}/who-can-open.
//
// @Summary      Who can open a file
// @Description  The people a file's library lets in and those it is shared with (#3353), as for an asset: names for someone who can move the file, the number for someone who can change it, neither for anyone else. everyone is a file in Global. Administrators can open every file and are not counted.
// @Tags         Resources
// @Produce      json
// @Param        id  path  string  true  "Resource ID"
// @Success      200  {object}  whocan.Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/{id}/who-can-open [get]
func (a *api) who(w http.ResponseWriter, r *http.Request) {
	c, f, ok := a.file(w, r)
	if !ok {
		return
	}
	a.cfg.Who.WriteFile(w, r, c.Claims, f)
}

// uses handles GET /api/v1/portal/resources/{id}/uses.
//
// @Summary      What uses a file
// @Description  The assets, prompts, automations, sites, knowledge pages and projects that use a file, in one list (#3353). A site uses the files of a folder it takes in, an automation those one of its versions in use was given. total counts what the caller cannot open too, which hidden is the number of.
// @Tags         Resources
// @Produce      json
// @Param        id  path  string  true  "Resource ID"
// @Success      200  {object}  itemuses.Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/{id}/uses [get]
func (a *api) uses(w http.ResponseWriter, r *http.Request) {
	_, f, ok := a.file(w, r)
	if !ok {
		return
	}
	out, err := itemuses.OfFile(r.Context(), a.cfg.Store.DB, f.ID)
	answer(w, r, out, err)
}

// EndedShare is a share of a file that was taken back.
type EndedShare struct {
	// Name is what the file was called, empty when it was renamed since.
	Name    string    `json:"name,omitempty" example:"Prices, spring.xlsx"`
	EndedBy string    `json:"ended_by,omitempty" example:"lena@example.com"`
	EndedAt time.Time `json:"ended_at"`
}

// ended handles GET /api/v1/portal/resources/{id}/ended-share.
//
// @Summary      Who stopped sharing a file with me
// @Description  For a file that was shared with the caller, or with their persona, and that they can no longer open: who ended the share and when (#3351). A share that ran out has no ended_by, and an external person is not told it. Any other file answers 404. /portal/resources/{id}/access-requests asks for it again.
// @Tags         Resources
// @Produce      json
// @Param        id  path  string  true  "Resource ID"
// @Success      200  {object}  EndedShare
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/{id}/ended-share [get]
func (a *api) ended(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	f, err := a.cfg.Files.Get(r.Context(), r.PathValue(pathID))
	if err != nil || resource.CanAccessResource(c.Claims, f) {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return
	}
	out, err := a.cfg.Store.Ended(r.Context(), c, f.ID)
	if errors.Is(err, sql.ErrNoRows) {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return
	}
	answer(w, r, out, err)
}

// lost is the share of a file c lost last.
func (c Caller) lost(id string) sq.SelectBuilder {
	return statement("CASE WHEN resources.updated_at <= e.at THEN resources.display_name ELSE '' END", "e.by", "e.at").From(files).
		JoinClause(sq.Expr(`JOIN LATERAL (SELECT COALESCE(ps.revoked_by, '') AS by, COALESCE(ps.revoked_at, ps.expires_at) AS at FROM portal_shares ps
			WHERE ps.resource_id = resources.id AND (ps.revoked OR ps.expires_at <= NOW()) AND COALESCE(ps.revoked_at, ps.expires_at) IS NOT NULL AND ?
			ORDER BY at DESC LIMIT 1) e ON TRUE`, c.addressed())).Where(live).Where("resources.id = ?", id)
}

// Ended is the share of a file c lost last.
func (s *Store) Ended(ctx context.Context, c Caller, id string) (*EndedShare, error) {
	var out EndedShare
	err := c.lost(id).RunWith(s.DB).QueryRowContext(ctx).Scan(&out.Name, &out.EndedBy, &out.EndedAt)
	if err != nil {
		return nil, wrapped(err)
	}
	out.EndedBy = access.Told(c.External, out.EndedBy, c.Claims.Email)
	return &out, nil
}
