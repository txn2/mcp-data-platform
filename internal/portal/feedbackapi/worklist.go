package feedbackapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Worklists / inbox (Phase 3 / #603). Two self-scoped cross-artifact views so
// no feedback is dropped:
//   - practitioner: open threads that require resolution across every artifact
//     the caller owns or can edit, and General threads for a person on the
//     General feedback list (#2908).
//   - SME: threads awaiting the caller's validation (validation_state=pending on
//     threads the caller authored, i.e. the requests routed back to them).

// practitionerWorklist handles GET /api/v1/portal/worklist/practitioner.
//
// @Summary      Practitioner worklist
// @Description  Open, resolution-required feedback threads across every artifact the caller owns or can edit, and General threads when the General feedback list reaches the caller. The MCP tool manage_feedback lists these as pending with action=list and no target.
// @Tags         Feedback
// @Produce      json
// @Success      200  {object}  pagedResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/worklist/practitioner [get]
func (h *Handler) practitionerWorklist(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	filter, scoped, err := h.practitionerFilter(r.Context(), user)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to resolve your artifacts")
		return
	}
	// Nothing to act on: nothing to do (do not fall through to an unscoped
	// query).
	if !scoped {
		httpjson.WriteJSON(w, http.StatusOK, pagedResponse{Data: []threads.ThreadWithMeta{}, Limit: threads.DefaultThreadLimit})
		return
	}
	filter.Limit = intParam(r, paramLimit, threads.DefaultThreadLimit)
	filter.Offset = intParam(r, paramOffset, 0)
	h.writeWorklist(w, r, filter)
}

// practitionerFilter is the filter of the threads needing resolution that
// Waiting on you lists: open threads needing resolution on what the user owns
// or can edit, and General threads for a person the General feedback list
// reaches (#2908). scoped is false when
// there is nothing for the user to act on, which must not fall through to an
// unscoped query.
func (h *Handler) practitionerFilter(ctx context.Context, user *access.User) (filter threads.ThreadFilter, scoped bool, err error) {
	assetIDs, collIDs, err := h.ownedOrEditableTargets(ctx, user)
	if err != nil {
		return threads.ThreadFilter{}, false, err
	}
	general := h.onGeneralList(ctx, user)
	requires := true
	return threads.ThreadFilter{
		TargetAssetIDs:      assetIDs,
		TargetCollectionIDs: collIDs,
		IncludeStandalone:   general,
		Status:              threads.ThreadStatusOpen,
		RequiresResolution:  &requires,
		SharedOnly:          h.external(user),
	}, len(assetIDs) > 0 || len(collIDs) > 0 || general, nil
}

// smeFilter is the filter of the validations Waiting on you lists: the
// user's threads a validation request waits on.
func (h *Handler) smeFilter(user *access.User) threads.ThreadFilter {
	return threads.ThreadFilter{
		AuthorID:        user.UserID,
		AuthorEmail:     user.Email,
		ValidationState: threads.ValidationStatePending,
		SharedOnly:      h.external(user),
	}
}

// smeWorklist handles GET /api/v1/portal/worklist/sme.
//
// @Summary      SME validation worklist
// @Description  Threads awaiting the caller's validation (validation requests routed back to the feedback author).
// @Tags         Feedback
// @Produce      json
// @Success      200  {object}  pagedResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/worklist/sme [get]
func (h *Handler) smeWorklist(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	filter := h.smeFilter(user)
	filter.Limit = intParam(r, paramLimit, threads.DefaultThreadLimit)
	filter.Offset = intParam(r, paramOffset, 0)
	h.writeWorklist(w, r, filter)
}

// writeWorklist runs a worklist filter and writes the paginated result, each
// row labeled with its target the way the activity feed labels it.
func (h *Handler) writeWorklist(w http.ResponseWriter, r *http.Request, filter threads.ThreadFilter) {
	found, total, err := h.cfg.Threads.ListThreads(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load worklist")
		return
	}
	// Each row names its target (#2513): a worklist spans every artifact the
	// caller can act on, and a thread without a title is known by its first
	// message and where it was left.
	httpjson.WriteJSON(w, http.StatusOK, pagedResponse{
		Data: h.labelActivityThreads(r.Context(), found), Total: total, Limit: filter.EffectiveLimit(), Offset: filter.Offset,
	})
}

// ownedOrEditableTargets returns the ids of every asset and collection the user
// owns or holds an active editor share on (the worklist's "I can act on it"
// scope). Delegates to the shared gather helpers; the activity feed uses the
// same helpers with KeepAnyShare for its broader "I can view it" scope.
func (h *Handler) ownedOrEditableTargets(ctx context.Context, user *access.User) (assetIDs, collIDs []string, err error) {
	g := h.targetGatherer(user)
	assetIDs, err = g.AssetIDs(ctx, KeepEditorShares)
	if err != nil {
		return nil, nil, err
	}
	collIDs, err = g.CollectionIDs(ctx, KeepEditorShares)
	if err != nil {
		return nil, nil, err
	}
	return assetIDs, collIDs, nil
}

// targetGatherer builds a TargetGatherer from the handler's stores for the user.
func (h *Handler) targetGatherer(user *access.User) TargetGatherer {
	return TargetGatherer{
		Assets:      h.cfg.Assets,
		Collections: h.cfg.Collections,
		Shares:      h.cfg.Shares,
		UserID:      user.UserID,
		Email:       user.Email,
	}
}

// The feedback half of the Inbox's Waiting on you (#2907): the two Worklist
// lists, chosen by the same filters and the same area check as their routes.

const (
	worklistPractitionerRoute = "/api/v1/portal/worklist/practitioner"
	worklistSMERoute          = "/api/v1/portal/worklist/sme"
	// knowledgePagesRoute is the knowledge pages' list, whose area decides
	// whether a page's threads are listed.
	knowledgePagesRoute = "/api/v1/portal/knowledge-pages"
	// topicsRoute is the topics of a project, whose area decides whether any
	// project's are listed.
	topicsRoute = "/api/v1/portal/projects/-/topics/list"
	// threadLinkPrefix opens a thread in the Inbox, whatever it is on.
	threadLinkPrefix = "/portal/feedback#thread-"
)

// WaitingSources are the threads needing resolution on what the person owns
// or edits (and General threads for the General feedback list's people), and
// the threads awaiting their validation. A persona without the Feedback area
// gets neither.
func (h *Handler) WaitingSources() []waiting.Source {
	if h.cfg.Threads == nil {
		return nil
	}
	return []waiting.Source{
		waiting.From(waiting.KindFeedback, h.waitingResolution),
		waiting.From(waiting.KindValidation, h.waitingValidation),
	}
}

func (h *Handler) waitingResolution(r *http.Request, user *access.User, most int) (waiting.Found, error) {
	if !portalperm.Admits(r.Context(), http.MethodGet, worklistPractitionerRoute) {
		return waiting.Found{}, nil
	}
	filter, scoped, err := h.practitionerFilter(r.Context(), user)
	if err != nil {
		return waiting.Found{}, fmt.Errorf("resolving what you own or edit: %w", err)
	}
	if !scoped {
		return waiting.Found{}, nil
	}
	return h.waitingThreads(r.Context(), filter, waiting.KindFeedback, most)
}

func (h *Handler) waitingValidation(r *http.Request, user *access.User, most int) (waiting.Found, error) {
	if !portalperm.Admits(r.Context(), http.MethodGet, worklistSMERoute) {
		return waiting.Found{}, nil
	}
	return h.waitingThreads(r.Context(), h.smeFilter(user), waiting.KindValidation, most)
}

// waitingThreads lists filter's threads as entries of kind, each labeled with
// its target as the Worklist labels it.
func (h *Handler) waitingThreads(ctx context.Context, filter threads.ThreadFilter, kind string, most int) (waiting.Found, error) {
	total := 0
	found, err := waiting.Newest(most, threads.MaxThreadLimit, func(limit, offset int) (page []threads.ThreadWithMeta, err error) {
		filter.Limit, filter.Offset = limit, offset
		page, total, err = h.cfg.Threads.ListThreads(ctx, filter)
		return page, err
	})
	if err != nil {
		return waiting.Found{}, fmt.Errorf("listing threads: %w", err)
	}
	items := h.labelActivityThreads(ctx, found)
	out := make([]waiting.Entry, 0, len(items))
	for _, it := range items {
		// A thread needing resolution waits since its latest message; a
		// validation request since it was asked, which is the thread's last
		// change.
		// A validation request is the reader's own feedback: its author is
		// the reader, not the person asking, so it names nobody.
		since, askedBy := firstSet(it.LastEventAt, it.CreatedAt), it.AuthorEmail
		if kind == waiting.KindValidation {
			since, askedBy = firstSet(it.UpdatedAt, since), ""
		}
		out = append(out, waiting.Entry{
			Kind: kind, ID: it.ID, Title: cmp.Or(it.Title, it.FirstMessage), AskedBy: askedBy,
			About: &waiting.About{Type: it.TargetType, ID: it.TargetID(), Title: it.TargetLabel},
			Since: since, Link: threadLinkPrefix + it.ID, Record: it, Thread: it.ID,
		})
	}
	return waiting.Found{Entries: out, Total: total}, nil
}

// firstSet is the first time that is set.
func firstSet(times ...time.Time) time.Time {
	for _, t := range times {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// The bounds of a list of threads that carries their events (#3745).
const (
	paramMessages  = "messages"
	maxThreadsRead = 50
	maxEventsRead  = 200
)

// threadRead is a thread of a list with its events, as a read of that thread
// alone answers them.
type threadRead struct {
	threads.ThreadWithMeta
	Events []threads.ThreadEvent `json:"events"`
	// LeftOut is how many older events the thread has beside these.
	LeftOut int `json:"events_left_out,omitempty"`
}

// listWithMessages answers a page of threads with the events of each. The
// threads are the ones the caller's list holds, so nothing here is of one they
// may not open.
func (h *Handler) listWithMessages(w http.ResponseWriter, r *http.Request, found []threads.ThreadWithMeta, page pagedResponse) {
	of, err := h.cfg.Threads.NewestEvents(r.Context(), shareOut(found, maxEventsRead))
	if err != nil {
		h.logFailed(r.Context(), "reading the messages of threads failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list the messages")
		return
	}
	var all []threads.ThreadEvent
	for i := range found {
		all = append(all, of[found[i].ID]...)
	}
	if !h.fill(w, r, all) {
		return
	}
	out := make([]threadRead, len(found))
	for i := range found {
		n := len(of[found[i].ID])
		out[i] = threadRead{ThreadWithMeta: found[i], Events: append([]threads.ThreadEvent{}, all[:n]...), LeftOut: max(found[i].EventCount-n, 0)}
		all = all[n:]
	}
	page.Data = out
	httpjson.WriteJSON(w, http.StatusOK, page)
}

// shareOut is how many events are read of each thread, at most most together:
// a short thread whole, and what is left shared by the long ones.
func shareOut(found []threads.ThreadWithMeta, most int) map[string]int {
	take := make(map[string]int, len(found))
	for open := len(found); most > 0 && open > 0; {
		each := max(most/open, 1)
		open = 0
		for i := range found {
			id := found[i].ID
			n := min(each, found[i].EventCount-take[id], most)
			take[id] += n
			most -= n
			if take[id] < found[i].EventCount {
				open++
			}
		}
	}
	return take
}
