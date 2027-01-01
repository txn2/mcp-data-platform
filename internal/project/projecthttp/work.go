package projecthttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// registerWork mounts the routes of a project's epics and work items (#3259,
// #3261); with no work service it mounts none.
func (a *API) registerWork(route func(string, http.HandlerFunc)) {
	if a.Work == nil {
		return
	}
	route("GET "+base+"/{id}/work", a.board)
	route("POST "+base+"/{id}/work", a.createItem)
	route("GET "+base+"/{id}/work/{ref}", a.readWork)
	route("PATCH "+base+"/{id}/work/{ref}", a.changeWork)
	route("POST "+base+"/{id}/work/bulk", a.changeMany)
	a.registerArchive(route)
	route("GET "+base+"/{id}/epics", a.listEpics)
	route("POST "+base+"/{id}/epics", a.createEpic)
	route("GET "+base+"/{id}/standing", a.standing)
	route("PUT "+base+"/{id}/work-key", a.setKey)
	route("GET /api/v1/portal/work/{ref}", a.findWork)
	route("POST /api/v1/portal/work/bulk", a.changeAcross)
	route("GET /api/v1/portal/my-work", a.myWork)
	route("GET /api/v1/portal/my-work/count", a.myWorkCount)
}

// failWork answers a work error, and is fail for any other. Nothing there and
// something in a project the caller does not open answer the same 404.
func failWork(w http.ResponseWriter, r *http.Request, err error) {
	var refusal *workitem.RefusedError
	var missing *workitem.NotFoundError
	var amb *workitem.AmbiguousError
	var stale *workitem.ConflictError
	switch {
	case errors.As(err, &refusal):
		httpjson.WriteError(w, http.StatusBadRequest, refusal.Msg)
	case errors.As(err, &stale):
		body := basedon.Conflict{
			ChangedBy: stale.By,
			Type:      httpjson.ProblemTypePrefix + basedon.Code, Title: http.StatusText(http.StatusConflict), Status: http.StatusConflict, Detail: stale.Msg,
		}
		if !stale.At.IsZero() {
			body.ChangedAt = &stale.At
		}
		w.Header().Set("Content-Type", "application/problem+json")
		httpjson.WriteJSON(w, http.StatusConflict, body)
	case errors.As(err, &missing):
		httpjson.WriteError(w, http.StatusNotFound, "no such epic or work item")
	case errors.As(err, &amb):
		httpjson.WriteJSON(w, http.StatusConflict, Ambiguous{Error: amb.Error(), Matches: amb.Matches})
	case errors.Is(err, workitem.ErrNotAllowed):
		httpjson.WriteError(w, http.StatusForbidden, err.Error())
	default:
		Fail(w, r, err)
	}
}

// Ambiguous is the 409 body of a reference two of the caller's projects share.
type Ambiguous struct {
	Error   string           `json:"error"`
	Matches []workitem.Match `json:"matches"`
}

func answerWork(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		failWork(w, r, err)
		return
	}
	httpjson.WriteJSON(w, status, v)
}

// itemFilter reads a board's or list's filter from the query.
func itemFilter(r *http.Request) workitem.ItemFilter {
	in := r.URL.Query()
	late, _ := strconv.ParseBool(in.Get("late")) // anything else is false
	return workitem.ItemFilter{
		Epic: in.Get("epic"), States: httpjson.Values(r, "state"), Assignee: in.Get("assignee"), Late: late, Query: in.Get("q"),
		AllClosed: in.Get("closed") == "all", Attributes: workattr.Filter{Address: in["attr"]},
	}
}

// board handles GET /api/v1/portal/projects/{id}/work.
//
// @Summary      A project's work board
// @Description  The project's work items, each with its state, assignee, due date, epic and rank (its place in its column, lowest first), and its epics with how their work stands (#3259). Closed items are those closed in the last 14 days unless closed=all; closed_hidden counts the older closed items the filters would show, and hidden the items the filters leave out. Read again every poll_seconds while the board is open. can_write is whether the caller changes work here (Member or Lead); a Viewer reads. can_archive is whether they archive it (Lead). Archived items are left out: GET .../work-archive lists them (#3575).
// @Tags         Projects
// @Produce      json
// @Param        id        path   string    true   "Project id"
// @Param        epic      query  string    false  "Only this epic's items, by reference or id"
// @Param        state     query  []string  false  "Only items in these states"  Enums(backlog, todo, blocked, closed)
// @Param        assignee  query  string    false  "Only this person's items, by email; me for the caller's, none for unassigned"
// @Param        late      query  boolean   false  "Only open items past their due date"
// @Param        q         query  string    false  "Only items whose title, text or discussion holds this, or the item it names by reference"
// @Param        closed    query  string    false  "all for every closed item, not only those closed in the last 14 days"  Enums(all)
// @Param        attr      query  []string  false  "Only items whose attribute matches: <group>.<attribute>:<comparison>:<value>, each one given has to hold (#3711)"
// @Success      200  {object}  workitem.Board
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work [get]
func (a *API) board(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		b, err := a.Work.BoardOf(r.Context(), actor, r.PathValue(pathID), itemFilter(r))
		answerWork(w, r, http.StatusOK, b, err)
	}
}

// ItemRequest is the body of POST /api/v1/portal/projects/{id}/work.
type ItemRequest struct {
	// Epic is the epic it goes in, by reference or id; the project's ongoing
	// epic when left out.
	Epic          string `json:"epic,omitempty" example:"WEB-3"`
	Title         string `json:"title" example:"Send the survey text after the sale" validate:"required"`
	Text          string `json:"text,omitempty"`
	State         string `json:"state,omitempty" example:"todo"`
	Assignee      string `json:"assignee,omitempty" example:"sam@example.com"`
	Start         string `json:"start,omitempty" example:"2026-12-14"`
	Due           string `json:"due,omitempty" example:"2026-12-19"`
	BlockedReason string `json:"blocked_reason,omitempty"`
	BlockedBy     string `json:"blocked_by,omitempty" example:"WEB-41"`
	Outcome       string `json:"outcome,omitempty"`
	// Attributes is values by the keys of a group and an attribute (#3711).
	Attributes json.RawMessage `json:"attributes,omitempty" swaggertype:"object"`
}

// createItem handles POST /api/v1/portal/projects/{id}/work.
//
// @Summary      Add a work item
// @Description  Adds a work item to an epic of the project, numbered after the project's key (#3259). Member or Lead. Blocked needs a reason, Closed an outcome; the assignee must be able to open the project. start is the day work begins and due the day it is due, start not after due (#3591). A credential in the title, text, reason or a value is refused. attributes fills in the attributes the project has on for its work items.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Project id"
// @Param        body  body  ItemRequest  true  "The work item"
// @Success      201  {object}  NewItem
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work [post]
func (a *API) createItem(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in ItemRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	out, err := a.Work.CreateItem(r.Context(), actor, workitem.ItemInput{
		Project: r.PathValue(pathID), Epic: in.Epic, Title: in.Title, Text: in.Text, State: in.State, Assignee: in.Assignee,
		Start: in.Start, Due: in.Due, BlockedReason: in.BlockedReason, BlockedBy: in.BlockedBy, Outcome: in.Outcome, Attributes: in.Attributes,
	})
	if err != nil {
		failWork(w, r, err)
		return
	}
	answerWork(w, r, http.StatusCreated, NewItem{Item: out, Undo: a.UndoNew.Created(r.Context(), actor.Email, out.Project, out.ID)}, nil)
}

// NewItem is a work item just made.
type NewItem struct {
	*workitem.Item
	// Undo takes it back for a few minutes, while nothing else has happened to
	// it (#3318).
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// NewEpic is an epic just made.
type NewEpic struct {
	*workitem.Epic
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// WorkView is an epic or a work item: one of the two is set.
type WorkView struct {
	Epic     *workitem.Epic `json:"epic,omitempty"`
	WorkItem *workitem.Item `json:"work_item,omitempty"`
}

// readWork handles GET /api/v1/portal/projects/{id}/work/{ref}.
//
// @Summary      An epic or a work item
// @Description  The epic or work item ref names in the project, by reference (WEB-42) or id, with its text and the attributes the caller sees (#3259, #3711). An archived work item answers with archived_at and archived_by (#3575). Its discussion is the knowledge page thread of its id. One in a project the caller does not open answers as one that does not exist.
// @Tags         Projects
// @Produce      json
// @Param        id   path  string  true  "Project id"
// @Param        ref  path  string  true  "Reference or id"
// @Success      200  {object}  WorkView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work/{ref} [get]
func (a *API) readWork(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		e, it, err := a.Work.Get(r.Context(), actor, r.PathValue("ref"), r.PathValue(pathID))
		answerWork(w, r, http.StatusOK, WorkView{Epic: e, WorkItem: it}, err)
	}
}

// findWork handles GET /api/v1/portal/work/{ref}.
//
// @Summary      Find an epic or a work item by reference
// @Description  The epic or work item a reference names among every project the caller opens (#3259), so a reference pasted anywhere opens. A reference two of their projects share answers 409 with both. One in a project the caller does not open answers as one that does not exist.
// @Tags         Projects
// @Produce      json
// @Param        ref  path  string  true  "Reference or id"
// @Success      200  {object}  WorkView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Ambiguous
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/work/{ref} [get]
func (a *API) findWork(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		e, it, err := a.Work.Get(r.Context(), actor, r.PathValue("ref"), "")
		answerWork(w, r, http.StatusOK, WorkView{Epic: e, WorkItem: it}, err)
	}
}

// WorkPatch is the body of PATCH /api/v1/portal/projects/{id}/work/{ref}. A
// field left out is left as it is; an empty string clears it.
type WorkPatch struct {
	Title *string `json:"title,omitempty"`
	Text  *string `json:"text,omitempty"`
	// BaseVersion is the version the change was made against; one that is
	// no longer current is refused with 409. Left out, nothing is checked.
	BaseVersion int `json:"base_version,omitempty"`
	// A work item's.
	State         *string `json:"state,omitempty" example:"blocked"`
	BlockedReason *string `json:"blocked_reason,omitempty" example:"Waiting on the vendor's API key"`
	BlockedBy     *string `json:"blocked_by,omitempty" example:"WEB-41"`
	Outcome       *string `json:"outcome,omitempty" example:"done"`
	Assignee      *string `json:"assignee,omitempty"`
	// Epic moves a work item to another epic of its project.
	Epic *string `json:"epic,omitempty"`
	// Rank places a work item in its column; before and after place it
	// beside another item of its project, by reference.
	Rank   *float64 `json:"rank,omitempty"`
	Before string   `json:"before,omitempty" example:"WEB-40"`
	After  string   `json:"after,omitempty"`
	// An epic's.
	Status     *string `json:"status,omitempty" example:"closed"`
	Owner      *string `json:"owner,omitempty"`
	SubProject *string `json:"sub_project,omitempty"`
	// MoveOpenTo closes or archives an epic with its open work items moved to
	// another epic of the project, as one change (#3321); open is the number of
	// them the person was shown, and another number now changes nothing.
	MoveOpenTo string `json:"move_open_to,omitempty" example:"WEB-5"`
	Open       int    `json:"open,omitempty" example:"7"`
	// Both. Sent together, the two dates are one change (#3591).
	Start *string `json:"start,omitempty" example:"2027-01-04"`
	Due   *string `json:"due,omitempty" example:"2027-01-15"`
	// Attributes is new values by the keys of a group and an attribute; null
	// clears one and the ones left out stay (#3711).
	Attributes json.RawMessage `json:"attributes,omitempty" swaggertype:"object"`
}

// changeWork handles PATCH /api/v1/portal/projects/{id}/work/{ref}.
//
// @Summary      Change an epic or a work item
// @Description  Changes the epic or work item ref names (#3259): a work item's state, reason, outcome, assignee, start and due dates, epic, place in its column (rank, or before or after another item), title and text; an epic's status, owner, start and due dates, sub-project, title and text. A start after the due date is refused; both dates sent together are one change (#3591). Member or Lead: a Viewer is refused. Every change raises version; one sent with a base_version that is no longer current is refused with 409, saying who changed it since and what they changed. Blocked needs a reason and Closed an outcome; an ongoing epic is never closed and has no due date, and a project keeps one active; a dated epic closes with no open work in it; an item moves only between epics of its project. move_open_to closes or archives an epic with its open work items moved to another one, as one change: open is the number of them the caller was shown, and when there are more or fewer now nothing is changed (409); moved names them in the answer. Each change of state, assignee, owner, dates or epic is in the project's Timeline. attributes sets the values of the groups the project has on for it, checked by their types; the Timeline names each attribute changed and never its value. An archived work item is refused until a Lead restores it (#3575).
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string     true  "Project id"
// @Param        ref   path  string     true  "Reference or id"
// @Param        body  body  WorkPatch  true  "The change"
// @Success      200  {object}  WorkView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work/{ref} [patch]
func (a *API) changeWork(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in WorkPatch
	if !ok || !Decode(w, r, &in) {
		return
	}
	ctx, id, ref := r.Context(), r.PathValue(pathID), r.PathValue("ref")
	kind, page, err := a.Work.KindOf(ctx, actor, ref, id)
	if err != nil {
		failWork(w, r, err)
		return
	}
	var out WorkView
	if kind == workitem.KindEpic {
		out.Epic, err = a.Work.UpdateEpic(ctx, actor, page, id, workitem.EpicChange{
			Title: in.Title, Text: in.Text, BaseVersion: in.BaseVersion, Status: in.Status, Owner: in.Owner, Start: in.Start, Due: in.Due, SubProject: in.SubProject,
			MoveOpenTo: in.MoveOpenTo, Open: in.Open, Attributes: in.Attributes,
		})
	} else {
		out.WorkItem, err = a.Work.UpdateItem(ctx, actor, ref, id, in.itemChange())
	}
	answerWork(w, r, http.StatusOK, out, err)
}

// changeMany handles POST /api/v1/portal/projects/{id}/work/bulk.
//
// @Summary      Change several epics and work items
// @Description  Makes one change to up to 500 epics and work items of the project, by reference or id (#3319): action change, with args the body of PATCH .../work/{ref}. Each is allowed or refused as its own route does; one refused is left as it was, with the reason.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string             true  "Project id"
// @Param        body  body  bulkroute.Request  true  "Which, and the change"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work/bulk [post]
func (a *API) changeMany(w http.ResponseWriter, r *http.Request) {
	at := base + "/" + url.PathEscape(r.PathValue(pathID)) + "/work/"
	bulkroute.Handler(a.routes, map[string]bulkroute.Action{
		"change": func(ref string, args json.RawMessage) (bulkroute.Call, error) {
			return bulkroute.Call{Method: http.MethodPatch, Path: at + url.PathEscape(ref), Body: args}, nil
		},
	})(w, r)
}

// EpicList is the body of GET /api/v1/portal/projects/{id}/epics.
type EpicList struct {
	Epics []workitem.Epic `json:"epics"`
}

// listEpics handles GET /api/v1/portal/projects/{id}/epics.
//
// @Summary      A project's epics
// @Description  The project's epics, open first, each with its status, owner, due date, whether it is late, how its work stands and the open work due after it (#3259).
// @Tags         Projects
// @Produce      json
// @Param        id    path   string   true   "Project id"
// @Param        open  query  boolean  false  "Leave out closed and archived epics"
// @Success      200  {object}  EpicList
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/epics [get]
func (a *API) listEpics(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		open, _ := strconv.ParseBool(r.URL.Query().Get("open")) // anything else lists every epic
		list, err := a.Work.Epics(r.Context(), actor, r.PathValue(pathID), open)
		answerWork(w, r, http.StatusOK, EpicList{Epics: list}, err)
	}
}

// EpicRequest is the body of POST /api/v1/portal/projects/{id}/epics.
type EpicRequest struct {
	Title string `json:"title" example:"Survey launch" validate:"required"`
	Text  string `json:"text,omitempty"`
	// Owner is the caller when left out.
	Owner string `json:"owner,omitempty"`
	Start string `json:"start,omitempty" example:"2027-01-04"`
	Due   string `json:"due,omitempty" example:"2027-01-15"`
	// Ongoing makes an epic with no due date that is never closed, active or
	// archived, as Ongoing work is.
	Ongoing bool `json:"ongoing,omitempty"`
	// Attributes is values by the keys of a group and an attribute (#3711).
	Attributes json.RawMessage `json:"attributes,omitempty" swaggertype:"object"`
}

// createEpic handles POST /api/v1/portal/projects/{id}/epics.
//
// @Summary      Add an epic
// @Description  Adds an epic to the project (#3259): dated, open until it is closed, or ongoing, active with no due date and never closed. Either has a start date when one is given (#3591). Member or Lead. The owner must be able to open the project.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Project id"
// @Param        body  body  EpicRequest  true  "The epic"
// @Success      201  {object}  NewEpic
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/epics [post]
func (a *API) createEpic(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in EpicRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	e, err := a.Work.CreateEpic(r.Context(), actor, workitem.EpicInput{
		Project: r.PathValue(pathID), Title: in.Title, Text: in.Text, Owner: in.Owner, Start: in.Start, Due: in.Due, Ongoing: in.Ongoing, Attributes: in.Attributes,
	})
	if err != nil {
		failWork(w, r, err)
		return
	}
	answerWork(w, r, http.StatusCreated, NewEpic{Epic: e, Undo: a.UndoNew.Created(r.Context(), actor.Email, e.Project, e.ID)}, nil)
}

// standing handles GET /api/v1/portal/projects/{id}/standing.
//
// @Summary      How a project's work stands
// @Description  The project's open epics, or one epic's, with the totals, the late and blocked work, the work closed in the last 14 days, the open work due after its epic, and the standing in one sentence (#3261).
// @Tags         Projects
// @Produce      json
// @Param        id    path   string  true   "Project id"
// @Param        epic  query  string  false  "One epic, by reference or id"
// @Success      200  {object}  workitem.Standing
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/standing [get]
func (a *API) standing(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		st, err := a.Work.StandingOf(r.Context(), actor, r.PathValue(pathID), r.URL.Query().Get("epic"))
		answerWork(w, r, http.StatusOK, st, err)
	}
}

// KeyRequest is the body of PUT /api/v1/portal/projects/{id}/work-key, and
// its answer.
type KeyRequest struct {
	Key string `json:"key" example:"WEB" validate:"required"`
}

// setKey handles PUT /api/v1/portal/projects/{id}/work-key.
//
// @Summary      Change a project's work key
// @Description  The key the project's references start with, as WEB in WEB-42: 1 to 10 capital letters and digits, starting with a letter (#3259). Lead. Two projects may share a key. The numbers stay.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string      true  "Project id"
// @Param        body  body  KeyRequest  true  "The key"
// @Success      200  {object}  KeyRequest
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work-key [put]
func (a *API) setKey(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in KeyRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	key, err := a.Work.SetKey(r.Context(), actor, r.PathValue(pathID), strings.TrimSpace(in.Key))
	answerWork(w, r, http.StatusOK, KeyRequest{Key: key}, err)
}

// myWork handles GET /api/v1/portal/my-work.
//
// @Summary      My work
// @Description  The work assigned to the caller across every project they open now (#3261), under the first of Late, Due this week, Blocked, To Do and Backlog that fits, with the open count and how much is late.
// @Tags         Projects
// @Produce      json
// @Success      200  {object}  workitem.MyWork
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-work [get]
func (a *API) myWork(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		mine, err := a.Work.MyWorkOf(r.Context(), actor)
		answerWork(w, r, http.StatusOK, mine, err)
	}
}

// myWorkCount handles GET /api/v1/portal/my-work/count.
//
// @Summary      How much work is assigned to me
// @Description  The open work assigned to the caller and how much of it is late, across every project they open now (#3261): the number beside My work in the menu.
// @Tags         Projects
// @Produce      json
// @Success      200  {object}  workitem.Count
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-work/count [get]
func (a *API) myWorkCount(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		c, err := a.Work.CountOf(r.Context(), actor)
		answerWork(w, r, http.StatusOK, c, err)
	}
}
