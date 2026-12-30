package projecthttp

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// registerArchive mounts the routes of a project's archived work items
// (#3575).
func (a *API) registerArchive(route func(string, http.HandlerFunc)) {
	route("GET "+base+"/{id}/work-archive", a.archived)
	route("POST "+base+"/{id}/work-archive", a.archiveItems)
	route("POST "+base+"/{id}/work-restore", a.restoreItems)
	route("GET "+base+"/{id}/work-archive/closed-before", a.closedBefore)
	route("POST "+base+"/{id}/work-archive/closed-before", a.archiveClosedBefore)
}

func (a *API) archive() *workarchive.Service {
	return &workarchive.Service{DB: a.Work.DB, Work: a.Work, Undo: a.UndoArchive}
}

// archived handles GET /api/v1/portal/projects/{id}/work-archive.
//
// @Summary      A project's archived work items
// @Description  The project's archived work items, a page at a time, with how many the filters keep (#3575). Each keeps the state, outcome, epic and reference it had, with archived_at and archived_by. Anyone who opens the project reads them. can_archive is whether the caller restores them (Lead). A date is a day in UTC, and both ends of a range are in it.
// @Tags         Projects
// @Produce      json
// @Param        id             path   string   true   "Project id"
// @Param        q              query  string   false  "Only items whose title, text or discussion holds this, or the item it names by reference"
// @Param        epic           query  string   false  "Only this epic's items, by reference or id"
// @Param        assignee       query  string   false  "Only this person's items, by email; me for the caller's, none for unassigned"
// @Param        outcome        query  string   false  "Only items closed as done or dropped, or archived from Backlog"  Enums(done, dropped, backlog)
// @Param        closed_from    query  string   false  "Closed on or after this date, YYYY-MM-DD"
// @Param        closed_to      query  string   false  "Closed on or before this date"
// @Param        archived_from  query  string   false  "Archived on or after this date"
// @Param        archived_to    query  string   false  "Archived on or before this date"
// @Param        attr           query  []string  false  "Only items whose attribute matches: <group>.<attribute>:<comparison>:<value>, each one given has to hold (#3711)"
// @Param        sort           query  string   false  "The order; archived when left out"  Enums(archived, closed, reference, title)
// @Param        order          query  string   false  "desc when left out"  Enums(asc, desc)
// @Param        limit          query  integer  false  "Page size, 50 when left out and 200 at most"
// @Param        offset         query  integer  false  "How many to pass over"
// @Success      200  {object}  workitem.ArchivePage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work-archive [get]
func (a *API) archived(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		page, err := a.Work.ArchiveOf(r.Context(), actor, r.PathValue(pathID), archiveFilter(r))
		answerWork(w, r, http.StatusOK, page, err)
	}
}

// archiveFilter reads the archive's filter from the query.
func archiveFilter(r *http.Request) workitem.ItemFilter {
	in := r.URL.Query()
	limit, _ := strconv.Atoi(in.Get("limit"))   // anything else is the default
	offset, _ := strconv.Atoi(in.Get("offset")) // anything else is the first page
	return workitem.ItemFilter{
		Epic: in.Get("epic"), Assignee: in.Get("assignee"), Query: in.Get("q"), Limit: limit,
		Attributes: workattr.Filter{Address: in["attr"]},
		Archive: workitem.ArchiveFilter{
			Outcome: in.Get("outcome"), ClosedFrom: in.Get("closed_from"), ClosedTo: in.Get("closed_to"),
			ArchivedFrom: in.Get("archived_from"), ArchivedTo: in.Get("archived_to"),
			Sort: in.Get("sort"), Ascending: in.Get("order") == "asc", Offset: offset,
		},
	}
}

// ArchiveRequest names the work items to archive or restore.
type ArchiveRequest struct {
	// Refs is at most 200 work items of the project, by reference or id.
	Refs []string `json:"refs" example:"WEB-42"`
}

// ArchiveResult is what archiving or restoring several work items came to.
type ArchiveResult struct {
	// Items is the ones changed, as they now read.
	Items []workitem.Item `json:"items"`
	// Refused is the ones left as they were, each with why.
	Refused []RefusedItem `json:"refused"`
	// Undo takes the archiving back for a few minutes, each item to the place
	// it had (#3318); restoring has none.
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// RefusedItem is a work item a change left as it was.
type RefusedItem struct {
	Ref    string `json:"ref" example:"WEB-42"`
	Reason string `json:"reason" example:"WEB-42 is in To Do, which is still work in hand: close it or move it to Backlog, then archive it"`
}

// archiveItems handles POST /api/v1/portal/projects/{id}/work-archive.
//
// @Summary      Archive work items
// @Description  Archives the work items named, each Closed or in Backlog (#3575). Lead. A To Do or Blocked item is left as it is and listed in refused with why; the others are archived. An archived item is out of the board, the lists, My work, the counts and searches that do not ask for it; its reference still opens it, and it is only read until it is restored. Each is recorded in the item's history and the project's Timeline.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Project id"
// @Param        body  body  ArchiveRequest  true  "The work items"
// @Success      200  {object}  ArchiveResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work-archive [post]
func (a *API) archiveItems(w http.ResponseWriter, r *http.Request) {
	a.moveItems(w, r, a.archive().ArchiveKept)
}

// restoreItems handles POST /api/v1/portal/projects/{id}/work-restore.
//
// @Summary      Restore archived work items
// @Description  Returns the archived work items named to the end of the column each was in, with the reference, text, discussion, state, outcome and epic they had (#3575). Lead. One archived from Backlog is refused while its epic is closed or archived. Each is recorded in the item's history and the project's Timeline.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Project id"
// @Param        body  body  ArchiveRequest  true  "The work items"
// @Success      200  {object}  ArchiveResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work-restore [post]
func (a *API) restoreItems(w http.ResponseWriter, r *http.Request) {
	a.moveItems(w, r, func(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, *undo.Ticket, error) {
		list, err := a.archive().Restore(ctx, actor, refs, in)
		return list, nil, err
	})
}

// mover is Archive or Restore.
type mover func(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, *undo.Ticket, error)

// moveItems archives or restores the items a request names. A caller who does
// not lead the project is refused whole, before any item is named.
func (a *API) moveItems(w http.ResponseWriter, r *http.Request, move mover) {
	actor, ok := a.actor(w, r)
	var in ArchiveRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	id := r.PathValue(pathID)
	who, err := a.Work.Writing(r.Context(), actor)
	if err == nil {
		err = who.LeadOf(id, "archiving and restoring")
	}
	if err != nil {
		failWork(w, r, err)
		return
	}
	list, kept, err := move(r.Context(), actor, in.Refs, id)
	out := resultOf(in.Refs, list)
	out.Undo = kept
	answerWork(w, r, http.StatusOK, out, err)
}

func resultOf(refs []string, list []workitem.Changed) ArchiveResult {
	out := ArchiveResult{Items: []workitem.Item{}, Refused: []RefusedItem{}}
	for i, c := range list {
		if c.Err != nil {
			out.Refused = append(out.Refused, RefusedItem{Ref: refs[i], Reason: reasonOf(c.Err)})
			continue
		}
		out.Items = append(out.Items, *c.Item)
	}
	return out
}

// reasonOf is why an item was left as it was, in the words of a rule that
// refused it; a failure below the rules is not repeated.
func reasonOf(err error) string {
	var refusal *workitem.RefusedError
	var missing *workitem.NotFoundError
	var amb *workitem.AmbiguousError
	var stale *workitem.ConflictError
	if errors.As(err, &refusal) || errors.As(err, &stale) || errors.As(err, &missing) || errors.As(err, &amb) || errors.Is(err, workitem.ErrNotAllowed) {
		return err.Error()
	}
	return "the change could not be saved; try again"
}

// closedBefore handles GET /api/v1/portal/projects/{id}/work-archive/closed-before.
//
// @Summary      Count the work items closed before a date
// @Description  How many of the project's work items were closed before a date and are not archived: what POST to the same address archives (#3575). Lead. The date is a day in UTC, and an item closed on it is not counted.
// @Tags         Projects
// @Produce      json
// @Param        id    path   string  true  "Project id"
// @Param        date  query  string  true  "YYYY-MM-DD"
// @Success      200  {object}  workarchive.Clearing
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work-archive/closed-before [get]
func (a *API) closedBefore(w http.ResponseWriter, r *http.Request) {
	if actor, ok := a.actor(w, r); ok {
		c, err := a.archive().ClosedBefore(r.Context(), actor, r.PathValue(pathID), r.URL.Query().Get("date"))
		answerWork(w, r, http.StatusOK, c, err)
	}
}

// ClosedBeforeRequest archives the work items closed before a date.
type ClosedBeforeRequest struct {
	Date string `json:"date" example:"2026-12-01"`
	// Count is the number the GET of the same address answered.
	Count int `json:"count" example:"128"`
}

// archiveClosedBefore handles POST /api/v1/portal/projects/{id}/work-archive/closed-before.
//
// @Summary      Archive the work items closed before a date
// @Description  Archives every work item of the project closed before a date, in one change (#3575). Lead. count is the number the caller was shown; when it is no longer the number there are, nothing is archived and the 409 says how many there are now. The answer's count is how many were archived.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string               true  "Project id"
// @Param        body  body  ClosedBeforeRequest  true  "The date, and the number shown for it"
// @Success      200  {object}  workarchive.Clearing
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/work-archive/closed-before [post]
func (a *API) archiveClosedBefore(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in ClosedBeforeRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	c, err := a.archive().ArchiveClosedBefore(r.Context(), actor, r.PathValue(pathID), in.Date, in.Count)
	answerWork(w, r, http.StatusOK, c, err)
}
