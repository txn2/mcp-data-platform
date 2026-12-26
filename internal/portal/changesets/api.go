package changesets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/graph"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const (
	base    = "/api/v1/portal/knowledge/changes"
	idParam = "id"
	// morePartsAtOnce is how many differences one request adds.
	morePartsAtOnce = 10
	mostParts       = 50
	maxReason       = 2000
	maxReasonBody   = 32 << 10
)

// Config is what the routes are mounted with.
type Config struct {
	Store *Store
	// Changesets and Revert undo a change; without them nothing can be undone.
	Changesets Changesets
	Revert     Revert
	// Reaches answers for a person whether a reference is on a connection of
	// theirs.
	Reaches func(*access.User) func(reference string) bool
}

type api struct {
	Config
	access *access.Checker
	named  graph.Named
}

// Mount returns the hook that registers the routes on the portal's mux. They
// are for whoever may apply knowledge, administrator or not.
func Mount(c Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{Config: c, access: checker, named: graph.NamedBy(mux)}
		mux.HandleFunc("GET "+base+"/list", a.list)
		mux.HandleFunc("GET "+base+"/{id}", a.one)
		mux.HandleFunc("GET "+base+"/{id}/parts", a.parts)
		mux.HandleFunc("POST "+base+"/{id}/undo", a.undo)
	}
}

func (a *api) reader(w http.ResponseWriter, r *http.Request) (Reader, bool) {
	user := access.GetUser(r.Context())
	switch {
	case user == nil:
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
	case !a.access.HasApplyKnowledge(user):
		httpjson.WriteError(w, http.StatusForbidden, "Only people who review insights can see what they changed.")
	default:
		return Reader{Email: user.Email, All: a.access.IsAdmin(user), Reaches: a.Reaches(user)}, true
	}
	return Reader{}, false
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	refused, bad := errors.AsType[*listquery.RefusedError](err)
	blocked, stays := errors.AsType[*BlockedError](err)
	switch {
	case bad:
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
	case stays && blocked.Block.Why == readOnly, errors.Is(err, knowledgepage.ErrProjectReadOnly):
		httpjson.WriteError(w, http.StatusForbidden, "You can read the project of this page and not change it, so nothing was undone.")
	case stays:
		httpjson.WriteError(w, http.StatusConflict, blocked.Error())
	case errors.Is(err, knowledge.ErrChangesetAlreadyRolledBack):
		httpjson.WriteError(w, http.StatusConflict, "This change was undone already.")
	case errors.Is(err, ErrNotThere):
		httpjson.WriteError(w, http.StatusNotFound, "The address is not complete, or the change was never made.")
	case errors.Is(err, context.Canceled):
	default:
		reqlog.FailedAt(r, "a request for changes to knowledge failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "It did not work. Nothing has changed.")
	}
}

// list handles GET /api/v1/portal/knowledge/changes/list.
//
// @Summary      List the changes to shared knowledge
// @Description  What assistants wrote into Knowledge pages, tables, terms, tags and the instructions from approved insights, for whoever holds apply_knowledge (#3340): the name of what was changed, how, by whom, who approved it, and where it stands now. cannot says why one that was not undone cannot be. A change of a page the caller cannot open, or of a table on a connection they do not reach, is not listed or counted. q looks in the names, in how it was changed and in the insights behind it.
// @Tags         Knowledge
// @Produce      json
// @Param        q              query  string    false  "Words to find, at most 200 characters"
// @Param        f.on           query  []string  false  "References of pages, tables and terms, as filters.on answers them"  collectionFormat(multi)
// @Param        f.kind         query  []string  false  "page, table, term, tag, domain, data_product, instructions or other"  collectionFormat(multi)
// @Param        f.changed_by   query  []string  false  "Addresses"  collectionFormat(multi)
// @Param        f.approved_by  query  []string  false  "Addresses"  collectionFormat(multi)
// @Param        f.status       query  []string  false  "in_place, changed_later, deleted or undone"  collectionFormat(multi)
// @Param        f.at           query  []string  false  "1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        sort           query  string    false  "name, how, kind, at, changed_by, approved_by or status; a leading minus turns it around. Without one the newest is first"
// @Param        page           query  int       false  "Page, from 1"
// @Param        per_page       query  int       false  "Changes a page, at most 200 (default 50)"
// @Param        tz             query  string    false  "The time zone days are in"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/changes/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, listed.Fields())
	if err == nil {
		var page *Page
		if page, err = a.Store.List(r.Context(), who, req); err == nil {
			httpjson.WriteJSON(w, http.StatusOK, page)
			return
		}
	}
	refuse(w, r, err)
}

// one handles GET /api/v1/portal/knowledge/changes/{id}.
//
// @Summary      Get a change to shared knowledge
// @Description  One change with the first five differences (#3340), the insights behind it and their status now, how it was undone, or why it cannot be. A long text answers only the passages that differ, and tags, terms and owners what came and what went.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Change id"
// @Success      200  {object}  Change
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/changes/{id} [get]
func (a *api) one(w http.ResponseWriter, r *http.Request) {
	if who, ok := a.reader(w, r); ok {
		a.answer(w, r, who, nil)
	}
}

// changeUndone is a change that was undone just now.
type changeUndone struct {
	*Change
	// InsightsBack are the insights that wait for a review again. One that was
	// decided again since stays as it is.
	InsightsBack []string `json:"insights_back"`
}

func (a *api) answer(w http.ResponseWriter, r *http.Request, who Reader, back []string) {
	found, err := a.Store.One(r.Context(), who, r.PathValue(idParam))
	if err == nil {
		err = a.name(r, found.Parts)
	}
	switch {
	case err != nil:
		refuse(w, r, err)
	case back != nil:
		httpjson.WriteJSON(w, http.StatusOK, changeUndone{found, back})
	default:
		httpjson.WriteJSON(w, http.StatusOK, found)
	}
}

// unnamed stands for something the caller cannot open.
const unnamed = "Something you cannot open"

// name puts names in the place of references.
func (a *api) name(r *http.Request, parts []Part) error {
	refs := citing(parts)
	if len(refs) == 0 {
		return nil
	}
	distinct, seen := []string{}, map[string]bool{}
	for _, ref := range refs {
		if !seen[*ref] {
			seen[*ref] = true
			distinct = append(distinct, *ref)
		}
	}
	names, err := a.named(r, distinct)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if n, ok := names[*ref]; ok && n.Name != "" {
			*ref = n.Name
		} else {
			*ref = unnamed
		}
	}
	return nil
}

type partsView struct {
	Parts []Part `json:"parts"`
	Total int    `json:"total" example:"64"`
}

// parts handles GET /api/v1/portal/knowledge/changes/{id}/parts.
//
// @Summary      Get more differences of a change
// @Description  The differences of a change from offset on, ten at once without a limit (#3340).
// @Tags         Knowledge
// @Produce      json
// @Param        id      path   string  true   "Change id"
// @Param        offset  query  int     false  "How many are shown already"
// @Param        limit   query  int     false  "At most 50 (default 10)"
// @Success      200  {object}  partsView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/changes/{id}/parts [get]
func (a *api) parts(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	found, err := a.Store.One(r.Context(), who, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	from := min(number(r, "offset", 0), len(found.all))
	some := found.all[from:min(from+min(number(r, "limit", morePartsAtOnce), mostParts), len(found.all))]
	if err := a.name(r, some); err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, partsView{Parts: some, Total: len(found.all)})
}

func number(r *http.Request, name string, usual int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 0 {
		return usual
	}
	return n
}

type undoRequest struct {
	Reason string `json:"reason" example:"The rule is only for one region."`
}

// undo handles POST /api/v1/portal/knowledge/changes/{id}/undo.
//
// @Summary      Undo a change to shared knowledge
// @Description  Puts back what the change replaced, and sends the insights behind it back to review with the reason, which the next reviewer reads (#3340). A new page goes to Trash. Refused with 409, and nothing is changed, when somebody changed the same thing since, when it was deleted, when the change also made a prompt, or when it was made in the catalog used before this one. The answer is the change as it is now. It cannot be redone: approve the insight again and have an assistant apply it.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        id    path  string       true   "Change id"
// @Param        body  body  undoRequest  false  "Why, up to 2,000 characters"
// @Success      200  {object}  changeUndone
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/changes/{id}/undo [post]
func (a *api) undo(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	var in undoRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReasonBody)).Decode(&in); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with reason")
			return
		}
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(in.Reason) > maxReason {
		httpjson.WriteError(w, http.StatusBadRequest, "The reason can have at most 2000 characters.")
		return
	}
	back, err := a.Undo(r.Context(), who, r.PathValue(idParam), in.Reason)
	if err != nil {
		refuse(w, r, err)
		return
	}
	a.answer(w, r, who, back)
}
