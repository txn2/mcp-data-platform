package feedbackapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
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
	// validate it.
	NotifyValidationRequest(ctx context.Context, thread *threads.Thread, actorEmail string)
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
}

// threadUpdateResponse is the thread after a PATCH, with who the status
// change's notice reaches when the change made one.
type threadUpdateResponse struct {
	*threads.Thread
	// StatusNotice is whether the author is told, how many others are, and
	// when: the undo window's close.
	StatusNotice *threads.StatusTold `json:"status_notice,omitempty"`
}

// errAuthorCannotOpen refuses a validation request whose author can no
// longer open the thread's target: they would be asked about something they
// cannot read.
const errAuthorCannotOpen = "the person who raised this feedback can no longer open what it is about, " +
	"so they cannot be asked to validate it; share it with them first"

// errValidateOwn refuses a validation request from the feedback's author.
const errValidateOwn = "you raised this feedback; someone who acts on it asks you to validate it"

// viewOf is the thread with the caller's permissions on it.
func (h *Handler) viewOf(r *http.Request, user *access.User, thread *threads.Thread) threadView {
	status := h.canChangeStatus(r, user, thread)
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
// reaches now (#2908), who is told of every post and so handles it.
func (h *Handler) canChangeStatus(r *http.Request, user *access.User, thread *threads.Thread) bool {
	return h.canModerateThread(r, user, thread) || h.handlesGeneral(r.Context(), user, thread)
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
// its status. It answers as loadThreadForModerate does.
func (h *Handler) loadThreadForStatus(w http.ResponseWriter, r *http.Request) (*access.User, *threads.Thread) {
	return h.loadThreadWhere(w, r, h.canChangeStatus)
}

// statusOnly refuses a PATCH from a person whose only standing is the General
// feedback list when it changes anything but the status: who sees the thread
// and whether it needs resolution stay with its author and the moderators.
func (h *Handler) statusOnly(w http.ResponseWriter, r *http.Request, user *access.User, thread *threads.Thread, req updateThreadRequest) bool {
	if (req.RequiresResolution == nil && req.Visibility == nil) || h.canModerateThread(r, user, thread) {
		return true
	}
	httpjson.WriteError(w, http.StatusForbidden, "people on the General feedback list change a General thread's status, nothing else")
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
// @Description  Asks a thread's author to confirm it was resolved correctly: the thread waits on their validation, is listed in their Inbox under Waiting on you as a validation, and they are told. Allowed for anyone who may change the thread's status other than its author (its target's owner or editor, an administrator, or on a General thread a person on the General feedback list). Refused when the author can no longer open the thread's target. The MCP tool manage_feedback asks through this route with action=request_validation.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Thread ID"
// @Success      200  {object}  threadView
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
	err := h.cfg.Threads.RequestValidation(r.Context(), thread.ID, user.UserID, user.Email)
	h.auditThread(r, user, "request_validation", map[string]any{auditKeyThread: thread.ID}, err)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to request validation")
		return
	}
	updated, err := h.cfg.Threads.GetThread(r.Context(), thread.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load updated thread")
		return
	}
	if sn, ok := h.cfg.Notifier.(StatusNotifier); ok {
		sn.NotifyValidationRequest(r.Context(), updated, user.Email)
	}
	httpjson.WriteJSON(w, http.StatusOK, h.viewOf(r, user, updated))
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
// @Description  The feedback author marks a thread validated or disputed (with an optional reason). Disputing re-opens the thread.
// @Tags         Feedback
// @Accept       json
// @Produce      json
// @Param        id    path  string                    true  "Thread ID"
// @Param        body  body  respondValidationRequest  true  "Validation outcome"
// @Success      200  {object}  threads.Thread
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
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
	if err := h.cfg.Threads.RespondValidation(r.Context(), thread.ID,
		threads.ValidationResponse(req), user.UserID, user.Email); err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to record validation")
		return
	}
	updated, err := h.cfg.Threads.GetThread(r.Context(), thread.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load updated thread")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, updated)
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
	if err != nil || thread == nil {
		httpjson.WriteError(w, http.StatusNotFound, "thread not found")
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
	if thread.AuthorID == user.UserID {
		return true
	}
	return user.Email != "" && strings.EqualFold(thread.AuthorEmail, user.Email)
}
