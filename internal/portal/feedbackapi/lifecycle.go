package feedbackapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// A thread's lifecycle past its messages (#2908): who may change its status,
// the notice a status change sends once its undo window closes, asking its
// author to validate, and what the caller may do with it. The portal and
// manage_feedback reach all of it through these routes, so the two cannot
// disagree about any of it.

// StatusNotifier tells the people a thread involves about a change to it. The
// platform notifier implements it; a notifier that does not tells nobody.
type StatusNotifier interface {
	// NotifyThreadStatus queues the notice of a status change, shown and
	// sent when the undo window closes, and reports who it reaches.
	NotifyThreadStatus(ctx context.Context, n threads.StatusNotice) threads.StatusTold
	// WithdrawThreadStatus drops the unsent notice of a change that was
	// undone.
	WithdrawThreadStatus(ctx context.Context, eventID string)
	// NotifyValidationRequest tells the thread's author they are asked to
	// validate it, when the undo window closes.
	NotifyValidationRequest(ctx context.Context, n threads.StatusNotice)
	// NotifyValidationAnswer tells the person who asked what the author
	// answered: a yes when its undo window closes, a no at once.
	NotifyValidationAnswer(ctx context.Context, n threads.StatusNotice, to, reason string)
}

// threadPermissions is what the caller may do with a thread, so a client
// offers exactly the actions the routes allow.
type threadPermissions struct {
	// ChangeStatus: the author, the target's owner or editor, an
	// administrator, or on a General thread a person on the General
	// feedback list.
	ChangeStatus bool `json:"change_status"`
	// RequestValidation: anyone who may change the status, other than the
	// author, while no request is waiting.
	RequestValidation bool `json:"request_validation"`
	// RespondValidation: the author, or an administrator, while a request
	// is waiting.
	RespondValidation bool `json:"respond_validation"`
}

// threadView is a thread with what the caller may do with it.
type threadView struct {
	*threads.Thread
	Permissions threadPermissions `json:"permissions"`
	// Undo takes back the change that was just made.
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// threadUpdateResponse is the thread after a PATCH, with who the status
// change's notice reaches when the change made one.
type threadUpdateResponse struct {
	*threads.Thread
	// StatusNotice is whether the author is told, how many others are, and
	// when: the undo window's close.
	StatusNotice *threads.StatusTold `json:"status_notice,omitempty"`
	// Undo takes the status change back (#3306).
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// validationAnswered is the thread after its author answered, and the way back
// from a yes.
type validationAnswered struct {
	*threads.Thread
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// overtakenBody is what somebody else did while the caller was writing.
type overtakenBody struct {
	httpjson.ProblemDetail
	// Event is what they did last; its body is what they wrote.
	Event threads.ThreadEvent `json:"event"`
	// Newest is the id to send as after once the caller has read it.
	Newest       string `json:"newest" example:"evt_01HK7R8Z"`
	ThreadStatus string `json:"thread_status" example:"answered"`
}

// readUpTo is the thread store for a change by user, who sent after as the
// newest event they have read: it refuses the change when somebody else wrote
// since (#3306), which failWrite answers.
func (h *Handler) readUpTo(user *access.User, after string) threads.ThreadStore {
	if c, ok := h.cfg.Threads.(threads.Comparing); ok && after != "" {
		return c.ReadUpTo(threads.Reader{After: after, ID: user.UserID, Email: user.Email})
	}
	return h.cfg.Threads
}

// writeOvertaken answers a change that somebody else was faster than.
func writeOvertaken(w http.ResponseWriter, o *threads.OvertakenError) {
	httpjson.WriteProblem(w, http.StatusConflict, overtakenBody{
		Type: httpjson.ProblemTypePrefix + basedon.Code, Title: http.StatusText(http.StatusConflict), Status: http.StatusConflict,
		Detail: o.Error(), Event: o.Last, Newest: o.Newest, ThreadStatus: o.Status,
	})
}

// errAuthorCannotOpen refuses a validation request whose author can no
// longer open the thread's target: they would be asked about something they
// cannot read.
const errAuthorCannotOpen = "the author of this feedback no longer has access to the item, " +
	"so they cannot confirm the fix; share the item with them first"

// errValidateOwn refuses a validation request from the feedback's author.
const errValidateOwn = "you are the author of this feedback; confirmation can be requested only by someone else"

// viewOf is the thread with the caller's permissions on it.
func (h *Handler) viewOf(r *http.Request, user *access.User, thread *threads.Thread) threadView {
	status := h.canChangeStatus(r.Context(), user, thread)
	author := isThreadAuthor(user, thread)
	pending := thread.ValidationState == threads.ValidationStatePending
	return threadView{Thread: thread, Permissions: threadPermissions{
		ChangeStatus:      status,
		RequestValidation: status && !author && !pending,
		RespondValidation: pending && (author || h.userIsAdmin(user)),
	}}
}

// canChangeStatus reports whether the user may change a thread's status: a
// moderator, or on a General thread a person the General feedback list
// reaches now (#2908), who is told of every post and so handles it. On a page
// of a project everyone who opens it resolves a thread and opens it again
// (#3596). A topic is open or closed, and its own routes change that.
func (h *Handler) canChangeStatus(ctx context.Context, user *access.User, thread *threads.Thread) bool {
	if thread.IsTopic() {
		return false
	}
	return h.canModerateThread(ctx, user, thread) || h.handlesGeneral(ctx, user, thread) || h.standing(ctx, thread).ProjectID != ""
}

// handlesGeneral reports whether the user is on the General feedback list
// and the thread is a General one.
func (h *Handler) handlesGeneral(ctx context.Context, user *access.User, thread *threads.Thread) bool {
	return thread.TargetType == portaldomain.TargetTypeStandalone && h.onGeneralList(ctx, user)
}

// onGeneralList reports whether the General feedback list reaches the user
// now.
func (h *Handler) onGeneralList(ctx context.Context, user *access.User) bool {
	if h.cfg.GeneralPeople == nil || user == nil || user.Email == "" {
		return false
	}
	for _, p := range h.cfg.GeneralPeople(ctx) {
		if strings.EqualFold(strings.TrimSpace(p), user.Email) {
			return true
		}
	}
	return false
}

// loadThreadForStatus loads the thread and verifies the caller may change
// its status. It answers as loadThreadForModerate does, and whoever opens a
// topic of a project is told where that is changed.
func (h *Handler) loadThreadForStatus(w http.ResponseWriter, r *http.Request) (*access.User, *threads.Thread) {
	user, thread := h.loadThreadWhere(w, r, func(ctx context.Context, u *access.User, t *threads.Thread) bool {
		return t.IsTopic() || h.canChangeStatus(ctx, u, t)
	})
	if thread == nil || notATopic(w, thread) {
		return nil, nil
	}
	return user, thread
}

// statusOnly refuses a PATCH from a person whose only standing is the General
// feedback list when it changes anything but the status: who sees the thread
// and whether it needs resolution stay with its author and the moderators.
func (h *Handler) statusOnly(w http.ResponseWriter, r *http.Request, user *access.User, thread *threads.Thread, req updateThreadRequest) bool {
	if (req.RequiresResolution == nil && req.Visibility == nil) || h.canModerateThread(r.Context(), user, thread) {
		return true
	}
	httpjson.WriteError(w, http.StatusForbidden, "people on the General feedback list can change only the status of a General thread")
	return false
}

// tellStatus queues the notice of a status change and returns who it
// reaches, or nil with no notifier able to send one.
func (h *Handler) tellStatus(ctx context.Context, user *access.User, updated *threads.Thread, eventID string) *threads.StatusTold {
	sn, ok := h.cfg.Notifier.(StatusNotifier)
	if !ok {
		return nil
	}
	told := sn.NotifyThreadStatus(ctx, threads.StatusNotice{
		Thread: updated, EventID: eventID, ActorEmail: user.Email, Status: updated.Status, At: now(),
	})
	return &told
}

// withdrawStatus drops the notice of an undone status change.
func (h *Handler) withdrawStatus(ctx context.Context, eventID string) {
	if sn, ok := h.cfg.Notifier.(StatusNotifier); ok {
		sn.WithdrawThreadStatus(ctx, eventID)
	}
}

// requestValidation handles POST /api/v1/portal/threads/{id}/validation-request.
//
// @Summary      Ask the author to validate
// @Description  Asks a thread's author to confirm it was resolved correctly: the thread waits on their validation, is listed in their Inbox under Waiting on you as a validation, and they are told when the 10 minutes in which undo takes the request back are over. Allowed for anyone who may change the thread's status other than its author (its target's owner or editor, an administrator, or on a General thread a person on the General feedback list). Refused when the author can no longer open the thread's target. A topic of a project answers 400. The MCP tool manage_feedback asks through this route with action=request_validation.
// @Tags         Feedback
// @Produce      json
// @Param        id     path   string  true   "Thread ID"
// @Param        after  query  string  false  "The newest event the caller has read; something newer by somebody else refuses with 409"
// @Success      200  {object}  threadView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/validation-request [post]
func (h *Handler) requestValidation(w http.ResponseWriter, r *http.Request) {
	user, thread := h.loadThreadForStatus(w, r)
	if thread == nil {
		return
	}
	if isThreadAuthor(user, thread) {
		httpjson.WriteError(w, http.StatusForbidden, errValidateOwn)
		return
	}
	if !h.authorCanOpen(r.Context(), thread) {
		httpjson.WriteError(w, http.StatusConflict, errAuthorCannotOpen)
		return
	}
	err := h.readUpTo(user, r.URL.Query().Get("after")).RequestValidation(r.Context(), thread.ID, user.UserID, user.Email)
	h.auditThread(r, user, "request_validation", map[string]any{auditKeyThread: thread.ID}, err)
	if err != nil {
		failWrite(w, err, "failed to request validation")
		return
	}
	updated, err := h.cfg.Threads.GetThread(r.Context(), thread.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load updated thread")
		return
	}
	asked := h.lastOf(r.Context(), thread.ID, threads.EventTypeValidationRequest)
	if sn, ok := h.cfg.Notifier.(StatusNotifier); ok {
		sn.NotifyValidationRequest(r.Context(), threads.StatusNotice{Thread: updated, EventID: asked.ID, ActorEmail: user.Email, At: now()})
	}
	view := h.viewOf(r, user, updated)
	if asked.ID != "" {
		view.Undo = h.keepUndo(r.Context(), user, undoChange, deletedOf(updated, asked.ID))
	}
	httpjson.WriteJSON(w, http.StatusOK, view)
}

// lastOf is the newest event of a kind in a thread, a zero one when it cannot
// be read: the change it belongs to stands, without a way back.
func (h *Handler) lastOf(ctx context.Context, threadID, kind string) threads.ThreadEvent {
	events, err := h.cfg.Threads.ListEvents(ctx, threadID)
	if err != nil {
		slog.WarnContext(ctx, "reading a thread's events failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return threads.ThreadEvent{}
	}
	for _, e := range slices.Backward(events) {
		if e.EventType == kind {
			return e
		}
	}
	return threads.ThreadEvent{}
}

// authorCanOpen reports whether the thread's author can open its target now.
// Everyone signed in reads a General thread, its author included whether or
// not the directory holds them.
func (h *Handler) authorCanOpen(ctx context.Context, thread *threads.Thread) bool {
	if thread.TargetType == portaldomain.TargetTypeStandalone {
		return true
	}
	return h.reach.CanOpen(ctx, thread.AuthorEmail, thread.TargetType, thread.TargetID())
}

// respondValidationRequest is the body for POST /threads/{id}/validation.
type respondValidationRequest struct {
	Result string `json:"result"` // validated | disputed
	Reason string `json:"reason,omitempty"`
}

// respondValidation handles POST /api/v1/portal/threads/{id}/validation
// (Phase 3 / #603): the original feedback author records a validation outcome.
// Disputing re-opens the thread. This is the human counterpart of the
// manage_feedback respond_validation action.
//
// @Summary      Respond to a validation request
// @Description  The feedback author marks a thread validated or disputed (with an optional reason). Disputing re-opens the thread. The person who asked is told: of a no at once, of a yes when the 10 minutes in which undo takes it back are over. 409 when nobody waits for an answer any longer.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        id    path  string                    true  "Thread ID"
// @Param        body  body  respondValidationRequest  true  "Validation outcome"
// @Success      200  {object}  validationAnswered
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/{id}/validation [post]
func (h *Handler) respondValidation(w http.ResponseWriter, r *http.Request) {
	user, thread := h.loadThreadForValidationResponse(w, r)
	if thread == nil {
		return
	}
	var req respondValidationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Result != threads.ValidationStateValidated && req.Result != threads.ValidationStateDisputed {
		httpjson.WriteError(w, http.StatusBadRequest, "result must be 'validated' or 'disputed'")
		return
	}
	if tooLong(w, "reason", req.Reason) {
		return
	}
	if thread.ValidationState != threads.ValidationStatePending {
		httpjson.WriteError(w, http.StatusConflict, "this confirmation is no longer needed; the thread was not changed")
		return
	}
	asked := h.lastOf(r.Context(), thread.ID, threads.EventTypeValidationRequest)
	if err := h.cfg.Threads.RespondValidation(r.Context(), thread.ID,
		threads.ValidationResponse(req), user.UserID, user.Email); err != nil {
		failWrite(w, err, "failed to record validation")
		return
	}
	updated, err := h.cfg.Threads.GetThread(r.Context(), thread.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load updated thread")
		return
	}
	out := validationAnswered{Thread: updated}
	answer := h.lastOf(r.Context(), thread.ID, threads.EventTypeValidationResult)
	if sn, ok := h.cfg.Notifier.(StatusNotifier); ok && answer.ID != "" {
		sn.NotifyValidationAnswer(r.Context(), threads.StatusNotice{
			Thread: updated, EventID: answer.ID, ActorEmail: user.Email, Status: req.Result, At: now(),
		}, asked.AuthorEmail, req.Reason)
	}
	if answer.ID != "" && req.Result == threads.ValidationStateValidated {
		out.Undo = h.keepUndo(r.Context(), user, undoChange, deletedOf(updated, answer.ID))
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// loadThreadForValidationResponse fetches the thread and verifies the caller is
// its author (or an admin) — the only party allowed to answer a validation
// request. Writes the error and returns nil on failure.
func (h *Handler) loadThreadForValidationResponse(w http.ResponseWriter, r *http.Request) (*access.User, *threads.Thread) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, nil
	}
	thread, err := h.cfg.Threads.GetThread(r.Context(), r.PathValue("id"))
	if err != nil || thread == nil || h.standing(r.Context(), thread).Closed {
		httpjson.WriteError(w, http.StatusNotFound, errThreadNotFound)
		return nil, nil
	}
	if !h.userIsAdmin(user) && !isThreadAuthor(user, thread) {
		httpjson.WriteError(w, http.StatusForbidden, "only the feedback author can respond to a validation request")
		return nil, nil
	}
	return user, thread
}

// isThreadAuthor reports whether the user authored the thread, matching by user
// id or case-insensitive email (the same predicate as the manage_feedback
// respond_validation action, so the two surfaces agree on who the author is).
func isThreadAuthor(user *access.User, thread *threads.Thread) bool {
	return user.Wrote(thread.AuthorID, thread.AuthorEmail)
}
