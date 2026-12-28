package pages

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	base    = "/api/v1/portal/knowledge-pages"
	idParam = "id"
	// maxTitle is the longest title a page may have.
	maxTitle = 200
	// maxRefs is how many references a page may be given by hand.
	maxRefs     = 100
	maxRefsBody = 64 << 10
	// versionsAtOnce is how many versions one request lists.
	versionsAtOnce = 50
)

// Config is what the routes are mounted with.
type Config struct {
	Store *Store
	Steps *undo.Steps
	// Refresh brings the text of the portal's own pages to the running
	// release, after one was hidden and is shown again.
	Refresh func(ctx context.Context) error
}

type api struct {
	Config
	access *access.Checker
}

// Mount returns the hook that registers the routes on the portal's mux, whose
// gate admits a caller by the level of their Knowledge: read for a GET, write
// for everything else.
func Mount(c Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{Config: c, access: checker}
		c.Steps.Register(kindConfirmed, undo.Route("POST", base+"/{id}/confirm"), a.mayUnconfirm, a.unconfirm)
		mux.HandleFunc("GET "+base+"/list", a.list)
		mux.HandleFunc("GET "+base+"/trash/list", a.trash)
		mux.HandleFunc("GET "+base+"/similar", a.similar)
		mux.HandleFunc("GET "+base+"/{id}/facts", a.facts)
		mux.HandleFunc("GET "+base+"/{id}/place", a.place)
		mux.HandleFunc("GET "+base+"/{id}/versions/list", a.versions)
		mux.HandleFunc("GET "+base+"/{id}/versions/{version}", a.version)
		mux.HandleFunc("POST "+base+"/{id}/restore", a.restore)
		mux.HandleFunc("POST "+base+"/{id}/confirm", a.confirm)
		mux.HandleFunc("POST "+base+"/{id}/refs", a.changeRefs)
	}
}

// reader is the caller of r, refused in the answer when nobody is signed in.
func (a *api) reader(w http.ResponseWriter, r *http.Request) (Reader, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return Reader{}, false
	}
	return Reader{Email: user.Email, Writer: a.access.CanWriteKnowledge(user)}, true
}

// writer is reader for a change.
func (a *api) writer(w http.ResponseWriter, r *http.Request) (Reader, bool) {
	who, ok := a.reader(w, r)
	if ok && !who.Writer {
		httpjson.WriteError(w, http.StatusForbidden, errNotAllowed.Error())
		return who, false
	}
	return who, ok
}

// refuse answers a request that could not be done, in words for the person
// where there is something they can do.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	refused, bad := errors.AsType[*listquery.RefusedError](err)
	switch {
	case basedon.Write(w, err):
	case bad:
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
	case errors.Is(err, knowledgepage.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "knowledge page not found")
	case errors.Is(err, errNotAllowed), errors.Is(err, knowledgepage.ErrProjectReadOnly):
		httpjson.WriteError(w, http.StatusForbidden, errNotAllowed.Error())
	case errors.Is(err, knowledgepage.ErrBuiltinReadOnly):
		httpjson.WriteError(w, http.StatusForbidden, "built-in and vendor pages cannot be edited")
	case errors.Is(err, errReplaced), errors.Is(err, errTooManyRefs):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, knowledgepage.ErrRefTargetNotFound):
		httpjson.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, context.Canceled):
	default:
		reqlog.FailedAt(r, "a request for knowledge pages failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the knowledge pages could not be read")
	}
}

// list handles GET /api/v1/portal/knowledge-pages/list.
//
// @Summary      List knowledge pages with filters and counts
// @Description  The pages the caller may read, one page of them at a time (#3334). Several values of one filter widen the list and different filters narrow it; filters gives each filter's values with how many pages each would show. q finds words, or the start of one, in the title, summary, tags and text, the best match first, and each match carries the passage around the first word. A project's own pages and the pages added to it both count to it. A project the caller cannot open is left out and named in removed_filters. Epics and work items are not listed.
// @Tags         Knowledge
// @Produce      json
// @Param        q                query  string    false  "Words to find, at most 200 characters"
// @Param        f.tag            query  []string  false  "Any of these tags"  collectionFormat(multi)
// @Param        f.from           query  []string  false  "here, project, builtin, or vendor:<catalog>"  collectionFormat(multi)
// @Param        f.project        query  []string  false  "A project id with its sub-projects, only:<id> without them, or none"  collectionFormat(multi)
// @Param        f.open_feedback  query  string    false  "yes"
// @Param        f.changed_by     query  []string  false  "Addresses, or portal"  collectionFormat(multi)
// @Param        f.updated        query  []string  false  "1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        attr             query  []string  false  "Attribute filters, at most 10"  collectionFormat(multi)
// @Param        sort             query  string    false  "title, updated, created, open_feedback, from or changed_by; a leading minus turns it around"
// @Param        only             query  string    false  "rows: without the numbers beside the filters; total is as far as this page, and capped is set when more follow"
// @Param        page             query  int       false  "Page, from 1"
// @Param        per_page         query  int       false  "Pages of knowledge a page, at most 200 (default 50)"
// @Param        tz               query  string    false  "The time zone days are in"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	in, err := read(r, who)
	if err != nil {
		refuse(w, r, err)
		return
	}
	page, err := a.Store.List(r.Context(), in)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

func read(r *http.Request, who Reader) (Asked, error) {
	req, err := listquery.Read(r, Fields())
	if err != nil {
		return Asked{}, wrapped(err)
	}
	rows, err := listquery.ReadOnly(r)
	if err != nil {
		return Asked{}, wrapped(err)
	}
	cond, err := linkfilter.Attributed(r.Context(), r, project.KindKnowledgePage, columnID)
	return Asked{Request: req, Attributes: cond, Writer: who.Writer, OnlyRows: rows}, wrapped(err)
}

// place handles GET /api/v1/portal/knowledge-pages/{id}/place.
//
// @Summary      Where a knowledge page stands in a list
// @Description  The pages before and after one, its position and how many there are, in the list that the same filters, search and sort give at /portal/knowledge-pages/list (#3336). position is 0 when that list does not hold the page, which is also the answer for one the caller cannot read.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Page id"
// @Success      200  {object}  listquery.Place
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/place [get]
func (a *api) place(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	in, err := read(r, who)
	if err != nil {
		refuse(w, r, err)
		return
	}
	place, err := a.Store.Place(r.Context(), in, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, place)
}

// trash handles GET /api/v1/portal/knowledge-pages/trash/list.
//
// @Summary      List deleted and hidden knowledge pages
// @Description  The deleted pages the caller could read, with the day each is removed for good, and the pages of the portal or a vendor that were hidden (#3336). POST /knowledge-pages/{id}/restore brings one back. The pages of a deleted project are not here. For people who may write knowledge.
// @Tags         Knowledge
// @Produce      json
// @Param        q          query  string    false  "Words in the title, summary or tags"
// @Param        f.state    query  []string  false  "trash or hidden"  collectionFormat(multi)
// @Param        f.from     query  []string  false  "here, project, builtin, or vendor:<catalog>"  collectionFormat(multi)
// @Param        f.deleted  query  []string  false  "1h, 24h, 7d, 30d or days"  collectionFormat(multi)
// @Param        sort       query  string    false  "title, deleted or from; a leading minus turns it around"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "At most 200 (default 50)"
// @Param        tz         query  string    false  "The time zone days are in"
// @Success      200  {object}  DeletedPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/trash/list [get]
func (a *api) trash(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.writer(w, r); !ok {
		return
	}
	req, err := listquery.Read(r, deletedList(r.Context()).Fields())
	if err != nil {
		refuse(w, r, err)
		return
	}
	page, err := a.Store.Trash(r.Context(), req)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

type similarView struct {
	Pages []Similar `json:"pages"`
}

// similar handles GET /api/v1/portal/knowledge-pages/similar.
//
// @Summary      Pages with a title like the one being typed
// @Description  Up to three pages the caller may read whose titles hold at least half of the words of title, the nearest first, so that a second page about the same thing is noticed before it is written (#3337).
// @Tags         Knowledge
// @Produce      json
// @Param        title   query  string  true   "The title, at most 200 characters"
// @Param        except  query  string  false  "The id of the page being edited"
// @Success      200  {object}  similarView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/similar [get]
func (a *api) similar(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.reader(w, r); !ok {
		return
	}
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	if utf8.RuneCountInString(title) > maxTitle {
		httpjson.WriteError(w, http.StatusBadRequest, "A title can have at most "+strconv.Itoa(maxTitle)+" characters.")
		return
	}
	pages, err := a.Store.Similar(r.Context(), title, r.URL.Query().Get("except"))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, similarView{Pages: pages})
}

// facts handles GET /api/v1/portal/knowledge-pages/{id}/facts.
//
// @Summary      What a knowledge page's own page says beside its text
// @Description  Where the page stands (live, trash, hidden, or closed for a vendor's page whose connection the caller does not reach, which names the vendor alone), where it comes from, when somebody last said it is still right, whether it is old, how much feedback is open, and what the caller may do (#3336). id may be the slug of a live page.
// @Tags         Knowledge
// @Produce      json
// @Param        id   path      string  true  "Page id or slug"
// @Success      200  {object}  Facts
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/facts [get]
func (a *api) facts(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	f, err := a.Store.Facts(r.Context(), who, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, f)
}

type versionsView struct {
	Versions []Saved `json:"versions"`
	Total    int     `json:"total" example:"7"`
}

// versions handles GET /api/v1/portal/knowledge-pages/{id}/versions/list.
//
// @Summary      List a page's versions without their text
// @Description  Who saved each version, when, and what they said they changed, the newest first (#3336). The text of one is GET /knowledge-pages/{id}/versions/{version}.
// @Tags         Knowledge
// @Produce      json
// @Param        id      path   string  true   "Page id"
// @Param        offset  query  int     false  "How many to skip; 50 are listed at once"
// @Success      200  {object}  versionsView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/versions/list [get]
func (a *api) versions(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.reader(w, r); !ok {
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	list, total, err := a.Store.Versions(r.Context(), r.PathValue(idParam), versionsAtOnce, max(0, offset))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, versionsView{Versions: list, Total: total})
}

// version handles GET /api/v1/portal/knowledge-pages/{id}/versions/{version}.
//
// @Summary      Read one version of a page
// @Description  The title, summary, text and tags a page had (#3336), of a deleted page for who may bring it back. To go back to it, send them to PUT /knowledge-pages/{id}.
// @Tags         Knowledge
// @Produce      json
// @Param        id       path  string  true  "Page id"
// @Param        version  path  int     true  "Version"
// @Success      200  {object}  knowledgepage.Version
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/versions/{version} [get]
func (a *api) version(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || n < 1 {
		httpjson.WriteError(w, http.StatusBadRequest, "a version is a number from 1")
		return
	}
	v, err := a.Store.Text(r.Context(), who, r.PathValue(idParam), n)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, v)
}

// restore handles POST /api/v1/portal/knowledge-pages/{id}/restore.
//
// @Summary      Bring a deleted or hidden page back
// @Description  Puts a page back as it was, its feedback and references with it, until it is removed for good (#3336). A hidden page of the portal comes back with the text of the running release. A deleted page whose short address another page took since comes back without one. DELETE /knowledge-pages/{id} is its opposite.
// @Tags         Knowledge
// @Produce      json
// @Param        id   path      string  true  "Page id"
// @Success      200  {object}  changedView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/restore [post]
func (a *api) restore(w http.ResponseWriter, r *http.Request) {
	who, ok := a.writer(w, r)
	if !ok {
		return
	}
	builtin, err := a.Store.Restore(r.Context(), who, r.PathValue(idParam))
	if err == nil && builtin {
		err = a.Refresh(r.Context())
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	a.answerPage(w, r, who, nil)
}

// changedView is a page after a change of it.
type changedView struct {
	Page *Facts `json:"page"`
	// Undo takes a confirmation back, and is not there for a restore, whose
	// opposite is DELETE.
	Undo *undo.Ticket `json:"undo,omitempty"`
}

func (a *api) answerPage(w http.ResponseWriter, r *http.Request, who Reader, ticket *undo.Ticket) {
	f, err := a.Store.Facts(r.Context(), who, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, changedView{Page: f, Undo: ticket})
}

// confirm handles POST /api/v1/portal/knowledge-pages/{id}/confirm.
//
// @Summary      Say that a page is still right
// @Description  Notes who said so and when, which its page shows until the text changes (#3336). The text, its version and its place in the list stay. undo takes it back. With the version that was read in If-Match, a page somebody changed since answers 409 with both versions, and nothing is noted. Without it the current text is meant.
// @Tags         Knowledge
// @Produce      json
// @Param        id        path    string  true   "Page id"
// @Param        If-Match  header  string  false  "The version that was read"
// @Success      200  {object}  changedView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/confirm [post]
func (a *api) confirm(w http.ResponseWriter, r *http.Request) {
	who, ok := a.writer(w, r)
	if !ok {
		return
	}
	ticket, err := a.Store.Confirm(r.Context(), a.Steps, who, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	a.answerPage(w, r, who, ticket)
}

func (a *api) unconfirm(ctx context.Context, by, id string, before json.RawMessage) error {
	return a.Store.unconfirm(ctx, a.now(ctx, by), id, before)
}

// now is what the person who takes a change back may do.
func (a *api) now(ctx context.Context, by string) Reader {
	user := access.GetUser(ctx)
	return Reader{Email: by, Writer: user != nil && a.access.CanWriteKnowledge(user)}
}

// mayUnconfirm lets who may confirm the page now take a confirmation back.
func (a *api) mayUnconfirm(ctx context.Context, by, id string, _ json.RawMessage) error {
	_, err := a.Store.changeable(ctx, a.now(ctx, by), id, false)
	switch {
	case errors.Is(err, errNotAllowed), errors.Is(err, knowledgepage.ErrProjectReadOnly):
		return undo.ErrNotAllowed
	case errors.Is(err, knowledgepage.ErrNotFound):
		return undo.ErrNotThere // deleted since, or not theirs to read any more
	}
	return err
}
