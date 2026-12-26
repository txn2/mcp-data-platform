package insights

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/graph"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const (
	base    = "/api/v1/portal/knowledge/insights"
	idParam = "id"
	maxBody = 64 << 10
	// maxBulkBody holds 500 ids with their versions and a reason.
	maxBulkBody = 128 << 10
)

// Related reads the Knowledge pages that an insight could change, as the
// caller on ctx may read them.
type Related func(ctx context.Context, id string) (*knowledge.CandidateReview, error)

// Config is what the routes are mounted with.
type Config struct {
	*Changer
	// Related and Counted are nil when nothing can answer them.
	Related Related
	Counted Counted
	// Reaches answers for a person whether a table is on a connection of
	// theirs.
	Reaches func(*access.User) func(reference string) bool
	// Withdraw takes back the notice of a decision that was undone.
	Withdraw func(ctx context.Context, event string)
}

type api struct {
	Config
	access *access.Checker
	named  graph.Named
}

// Mount returns the hook that registers the routes on the portal's mux.
func Mount(c Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{Config: c, access: checker, named: graph.NamedBy(mux)}
		c.Decisions.May = func(ctx context.Context, _ string, _ *records.Record) bool {
			return checker.HasApplyKnowledge(access.GetUser(ctx))
		}
		c.Decisions.Undone = func(ctx context.Context, events []string) {
			for _, event := range events {
				if c.Withdraw != nil {
					c.Withdraw(ctx, event)
				}
			}
		}
		c.Decisions.Register()
		mux.HandleFunc("GET "+base+"/list", a.list)
		mux.HandleFunc("GET "+base+"/{id}", a.one)
		mux.HandleFunc("GET "+base+"/{id}/place", a.place)
		mux.HandleFunc("GET "+base+"/{id}/tables", a.tables)
		mux.HandleFunc("GET "+base+"/{id}/pages", a.pages)
		mux.HandleFunc("PUT "+base+"/{id}", a.correct)
		mux.HandleFunc("POST "+base+"/{id}/take-back", a.takeBack)
		mux.HandleFunc("POST "+base+"/{id}/decision", a.decide)
		mux.HandleFunc("POST "+base+"/bulk", a.bulk)
	}
}

func (a *api) reader(w http.ResponseWriter, r *http.Request) (Reader, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return Reader{}, false
	}
	return Reader{Email: user.Email, Reviewer: a.access.HasApplyKnowledge(user), All: a.access.IsAdmin(user), Reaches: a.Reaches(user)}, true
}

func (a *api) reviewer(w http.ResponseWriter, r *http.Request) (Reader, bool) {
	who, ok := a.reader(w, r)
	if ok && !who.Reviewer {
		httpjson.WriteError(w, http.StatusForbidden, "Only people who review insights can do this.")
		return who, false
	}
	return who, ok
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	unlisted, badList := errors.AsType[*listquery.RefusedError](err)
	refused, bad := errors.AsType[*RefusedError](err)
	conflict, stays := errors.AsType[*ConflictError](err)
	switch {
	case basedon.Write(w, err):
	case badList:
		httpjson.WriteError(w, http.StatusBadRequest, unlisted.Msg)
	case bad:
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
	case stays:
		httpjson.WriteError(w, http.StatusConflict, conflict.Msg)
	case errors.Is(err, ErrNotThere):
		httpjson.WriteError(w, http.StatusNotFound, "This insight was withdrawn, or it belongs to someone else.")
	case errors.Is(err, context.Canceled):
	default:
		reqlog.FailedAt(r, "a request for insights failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "It did not work. Nothing has changed.")
	}
}

// asking is who asks for which list, and what of it.
type asking struct {
	who Reader
	of  string
	req listquery.Request
}

// asked reads which list a request is about, and answers one that is refused.
func (a *api) asked(w http.ResponseWriter, r *http.Request) (asking, bool) {
	who, ok := a.reader(w, r)
	if !ok {
		return asking{}, false
	}
	of := cmp.Or(r.URL.Query().Get("of"), Mine)
	if !slices.Contains([]string{Mine, Review, Everyone}, of) {
		httpjson.WriteError(w, http.StatusBadRequest, "of must be mine, review or everyone")
		return asking{}, false
	}
	if of != Mine && !who.Reviewer {
		httpjson.WriteError(w, http.StatusForbidden, "Only people who review insights can see those of others.")
		return asking{}, false
	}
	req, err := listquery.Read(r, listed.Fields())
	if err != nil {
		refuse(w, r, err)
	}
	return asking{who: who, of: of, req: req}, err == nil
}

// list handles GET /api/v1/portal/knowledge/insights/list.
//
// @Summary      List insights
// @Description  One's own insights (#3338), or for whoever holds apply_knowledge the ones that wait for a review, the longest wait first, and everybody's (#3339). An insight that was taken back is in none. waiting says how many wait, since when and how many for more than 30 days, whatever the filters are. q looks in the text and in the names of the tables.
// @Tags         Knowledge
// @Produce      json
// @Param        of             query  string    false  "mine (default), review or everyone"
// @Param        q              query  string    false  "Words to find, at most 200 characters"
// @Param        f.status       query  []string  false  "waiting, approved, applied, declined or outdated"  collectionFormat(multi)
// @Param        f.kind         query  []string  false  "correction, business_context, data_quality, usage_guidance, relationship, enhancement or general"  collectionFormat(multi)
// @Param        f.sure         query  []string  false  "high, medium or low"  collectionFormat(multi)
// @Param        f.table        query  []string  false  "References of tables"  collectionFormat(multi)
// @Param        f.found_by     query  []string  false  "Addresses"  collectionFormat(multi)
// @Param        f.reviewed_by  query  []string  false  "Addresses; the empty value is nobody yet"  collectionFormat(multi)
// @Param        f.came_back    query  string    false  "yes"
// @Param        f.found        query  []string  false  "1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        sort           query  string    false  "name, status, kind, sure, found, found_by, reviewed_by or table; a leading minus turns it around"
// @Param        page           query  int       false  "Page, from 1"
// @Param        per_page       query  int       false  "Insights a page, at most 200 (default 50)"
// @Param        tz             query  string    false  "The time zone days are in"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	in, ok := a.asked(w, r)
	if !ok {
		return
	}
	page, err := a.Store.List(r.Context(), in.who, in.of, in.req)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

// place handles GET /api/v1/portal/knowledge/insights/{id}/place.
//
// @Summary      Get the place of an insight in a list
// @Description  The insight before and after this one, its position and how many there are, in the list that the same parameters ask GET /portal/knowledge/insights/list for (#3339). position is 0 when the list does not hold it.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path   string  true   "Insight id"
// @Param        of  query  string  false  "mine (default), review or everyone"
// @Success      200  {object}  listquery.Place
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id}/place [get]
func (a *api) place(w http.ResponseWriter, r *http.Request) {
	in, ok := a.asked(w, r)
	if !ok {
		return
	}
	place, err := a.Store.Place(r.Context(), in.who, in.of, in.req, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, place)
}

// itemView is an insight, with how the change just made is taken back.
type itemView struct {
	*Item
	Undo *undo.Ticket `json:"undo,omitempty"`
}

func (a *api) answer(w http.ResponseWriter, r *http.Request, who Reader, ticket *undo.Ticket) {
	item, err := a.Store.One(r.Context(), who, r.PathValue(idParam), func(_ context.Context, ref string) Replacement {
		names, err := a.named(r, []string{ref})
		if n, ok := names[ref]; err == nil && ok && n.State == "" {
			return Replacement{Reference: ref, Kind: n.Kind, Name: n.Name}
		}
		return Replacement{}
	})
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, itemView{item, ticket})
}

// one handles GET /api/v1/portal/knowledge/insights/{id}.
//
// @Summary      Get an insight
// @Description  One insight for whoever found it or reviews insights (#3338, #3339): the text, the columns and the changes proposed with it, the review and its reason, where it was written, what replaced it, and what the caller may do with it now. One that was taken back answers 404, like one of somebody else.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Insight id"
// @Success      200  {object}  itemView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id} [get]
func (a *api) one(w http.ResponseWriter, r *http.Request) {
	if who, ok := a.reader(w, r); ok {
		a.answer(w, r, who, nil)
	}
}

// tables handles GET /api/v1/portal/knowledge/insights/{id}/tables.
//
// @Summary      Get the tables of an insight as they are now
// @Description  Whether each table the insight is about still exists, about how many rows it has, and the number of rows the insight names when the table has another one now (#3339). A table on a connection the caller does not reach is only counted.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Insight id"
// @Success      200  {object}  Tables
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id}/tables [get]
func (a *api) tables(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	found, err := a.Store.Tables(r.Context(), who, r.PathValue(idParam), a.Counted)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, found)
}

// RelatedPage is a Knowledge page that an insight could change.
type RelatedPage struct {
	ID    string `json:"id" example:"kp_1"`
	Title string `json:"title" example:"How we count a sale"`
	// Heading and Text are the part of the page closest to the insight.
	Heading   string    `json:"heading,omitempty" example:"What counts"`
	Text      string    `json:"text,omitempty" example:"A sale counts on the day it is paid."`
	Cut       bool      `json:"cut,omitempty"`
	ChangedBy string    `json:"changed_by" example:"lena@example.com"`
	ChangedAt time.Time `json:"changed_at"`
}

type relatedView struct {
	Items []RelatedPage `json:"items"`
}

// pages handles GET /api/v1/portal/knowledge/insights/{id}/pages.
//
// @Summary      List the pages an insight could change
// @Description  Up to three Knowledge pages closest to the insight, best first, each with the part it is closest to, for whoever reviews insights (#3339). Only pages the caller can read are listed. The list is empty when no page looks related.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Insight id"
// @Success      200  {object}  relatedView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id}/pages [get]
func (a *api) pages(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reviewer(w, r)
	if !ok {
		return
	}
	id := r.PathValue(idParam)
	if _, err := a.Store.open(r.Context(), who, id); err != nil {
		refuse(w, r, err)
		return
	}
	out := relatedView{Items: []RelatedPage{}}
	if a.Related != nil {
		review, err := a.Related(r.Context(), id)
		if err == nil && review != nil {
			out.Items, err = a.Store.related(r.Context(), review.Pages[id], review.Sections)
		}
		if err != nil {
			refuse(w, r, err)
			return
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// correct handles PUT /api/v1/portal/knowledge/insights/{id}.
//
// @Summary      Correct one's own insight
// @Description  Changes the text, the kind or the tables of an insight that waits for a review (#3338). One that was declined goes back to the end of the review, with the earlier reason in view; it is refused when nothing is different. A part left out stays as it is. The text has 10 to 4,000 characters, and at most 10 tables, each of which the caller can open. If-Match takes the version, and undo takes the change back.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        id        path    string      true   "Insight id"
// @Param        If-Match  header  string      false  "The version the change began from"
// @Param        body      body    Correction  true   "What is true"
// @Success      200  {object}  itemView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id} [put]
func (a *api) correct(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	var in Correction
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with text, kind and tables")
		return
	}
	done, err := a.Correct(r.Context(), who, r.PathValue(idParam), in)
	if err != nil {
		refuse(w, r, err)
		return
	}
	a.answer(w, r, who, done.Undo)
}

type takenBack struct {
	ID   string       `json:"id" example:"c4f1"`
	Undo *undo.Ticket `json:"undo"`
}

// takeBack handles POST /api/v1/portal/knowledge/insights/{id}/take-back.
//
// @Summary      Take back one's own insight
// @Description  Removes an insight that waits from one's list and from the review, and the assistant stops using it (#3338). It is refused after a reviewer decided or another note replaced it, and the answer says which. It stays in Memory as forgotten for 90 days, and undo takes it back at once.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Insight id"
// @Success      200  {object}  takenBack
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id}/take-back [post]
func (a *api) takeBack(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reader(w, r)
	if !ok {
		return
	}
	done, err := a.TakeBack(r.Context(), who, r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, takenBack{ID: done.Applied[0], Undo: done.Undo})
}

// decide handles POST /api/v1/portal/knowledge/insights/{id}/decision.
//
// @Summary      Decide on an insight
// @Description  Approves an insight, declines it with a reason, or marks it as outdated with the page or insight that says it now, for whoever holds apply_knowledge (#3339). An approved one can still be declined until it is applied, and an applied one can be outdated. Approving changes no page and no table. The person who found it is told when the 10 minutes in which undo takes the decision back are over. If-Match takes the version, so that a decision is not made on a text that was corrected since.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        id        path    string   true   "Insight id"
// @Param        If-Match  header  string   false  "The version that was read"
// @Param        body      body    Verdict  true   "Decision, reason and replacement"
// @Success      200  {object}  itemView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/{id}/decision [post]
func (a *api) decide(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reviewer(w, r)
	if !ok {
		return
	}
	var in Verdict
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with decision, note and replaced_by")
		return
	}
	done, err := single(a.Decide(r.Context(), who, []string{r.PathValue(idParam)}, in))
	if err != nil {
		refuse(w, r, err)
		return
	}
	a.answer(w, r, who, done.Undo)
}

type bulkRequest struct {
	Action string   `json:"action" enums:"approve,decline" example:"decline" validate:"required"`
	IDs    []string `json:"ids" validate:"required"`
	// Versions are the versions that were read, by insight id. One that was
	// changed since is skipped, with who changed it; one without a version is
	// decided as it is.
	Versions map[string]string `json:"versions,omitempty" example:"ins_1:9f2c1a7be0d4c853"`
	Args     struct {
		Reason string `json:"reason" example:"It was true last year."`
	} `json:"args"`
}

type bulkView struct {
	bulkroute.Result
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// bulk handles POST /api/v1/portal/knowledge/insights/bulk.
//
// @Summary      Decide on several insights
// @Description  Approves or declines up to 500 insights at once, with one reason for all (#3339). One that was decided meanwhile, or changed since the version named for it in versions, is skipped, with why. undo takes all of it back.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        body  body  bulkRequest  true  "Action, ids and the reason"
// @Success      200  {object}  bulkView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/bulk [post]
func (a *api) bulk(w http.ResponseWriter, r *http.Request) {
	who, ok := a.reviewer(w, r)
	if !ok {
		return
	}
	var in bulkRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBulkBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with action, ids and args")
		return
	}
	ids := records.Distinct(in.IDs)
	switch {
	case in.Action != approve && in.Action != decline:
		httpjson.WriteError(w, http.StatusBadRequest, "unknown action "+strings.ToValidUTF8(in.Action, "")+": use approve or decline")
		return
	case len(ids) == 0 || len(ids) > bulkroute.MaxItems:
		httpjson.WriteError(w, http.StatusBadRequest, "ids names from 1 to 500 insights")
		return
	}
	done, err := a.Decide(r.Context(), who, ids, Verdict{Decision: in.Action, Note: in.Args.Reason, read: in.Versions})
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, bulkView{Action: in.Action, Requested: len(ids), Applied: done.Applied, Skipped: done.Skipped, Undo: done.Undo})
}
