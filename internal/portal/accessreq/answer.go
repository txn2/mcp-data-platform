package accessreq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// The kinds of change to a request that can be taken back.
const (
	answerKind   = "access-request-answer"
	withdrawKind = "access-request-withdrawal"
)

// ended is a request as an undo finds it: unchanged since, or left alone.
type ended struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

func (e ended) is(r *Request) bool {
	return r.Status == e.Status && r.DecidedAt != nil && r.DecidedAt.Equal(e.At)
}

// answering is a request the caller may answer, with the caller and the item.
type answering struct {
	user *access.User
	req  *Request
	item Target
	// after is run once the answer stands.
	after func()
}

var errGone = errors.New("this item was deleted, so access cannot be given; you can only decline the request")

// agentError refuses an agent what the person it acts for may do: who gets
// access is a person's decision, and so is taking that back.
type agentError struct{}

func (agentError) Error() string { return holder.AgentRefusal("answers a request for access") }

// Refusal is the error in words for a person, as an undo says it.
func (e agentError) Refusal() string { return e.Error() }

// mayDecide is mayAnswer for a change of the answer, which no agent makes. One
// that may not read the request is told that it is not there.
func (h *handler) mayDecide(ctx context.Context, user *access.User, id string) (*answering, error) {
	a, err := h.mayAnswer(ctx, user, id)
	if err == nil && selfcall.ByTool(ctx) {
		return nil, agentError{}
	}
	return a, err
}

// mayAnswer reads a request user may answer now. This is the one rule for
// everything that can be asked for, and for taking an answer back: whoever may
// give access to the item now, where it is now, or an administrator, and an
// administrator alone for the portal and its sections. Nobody answers their own
// request, an administrator neither. Who may not is told it is not there. The
// owner recorded with the request answers for an item deleted since.
func (h *handler) mayAnswer(ctx context.Context, user *access.User, id string) (*answering, error) {
	req, err := h.d.Store.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the request: %w", err)
	}
	if req.by(user) {
		return nil, ErrNotFound
	}
	a, may := &answering{user: user, req: req}, h.d.IsAdmin(user)
	switch req.TargetType {
	case TargetPortal:
		a.item.Name = portalName
	case TargetSection:
		a.item.Name = sectionNames[req.TargetID]
	default:
		if a.item, err = h.d.Resolve(ctx, req.TargetType, req.TargetID); err != nil {
			a.item, req.Gone = Target{OwnerEmail: req.OwnerEmail}, true
			may = may || same(req.OwnerEmail, user.Email)
		} else {
			may = may || h.d.MayGive(ctx, user, req.TargetType, req.TargetID)
		}
	}
	if !may {
		return nil, ErrNotFound
	}
	return a, nil
}

// by reports whether the request is user's own.
func (r *Request) by(user *access.User) bool {
	return r.RequesterID != "" && r.RequesterID == user.UserID || same(r.RequesterEmail, user.Email)
}

// same reports whether two addresses are one. No address is nobody's.
func same(a, b string) bool { return a != "" && strings.EqualFold(a, b) }

// answer finds the request a route names and answers it with how, which says
// what the request becomes. The answer is recorded once: with who was first in
// the refusal when somebody else was.
func (h *handler) answer(w http.ResponseWriter, r *http.Request, how giving) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return
	}
	a, err := h.mayDecide(r.Context(), user, r.PathValue("id"))
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	out := Answer{}
	req, err := h.d.Store.Change(r.Context(), a.req.ID, func(ctx context.Context, on undo.Execer, req *Request) error {
		if req.Status != StatusPending {
			return &AnsweredError{Request: *req}
		}
		if err := how(ctx, on, a, req); err != nil {
			return err
		}
		at := time.Now().UTC().Truncate(time.Microsecond)
		req.DecidedBy, req.DecidedAt = user.Email, &at
		out.Undo, err = h.keep(ctx, on, answerKind, req)
		return err
	})
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	out.Request = req
	if a.after != nil {
		a.after()
	}
	h.d.ended(r.Context(), req.ID)
	if h.d.NotifyRequester != nil {
		h.d.NotifyRequester(r.Context(), req, a.item.Name)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// giving says what a request becomes, writing what goes with it on the
// transaction of the answer.
type giving func(ctx context.Context, on undo.Execer, a *answering, r *Request) error

// keep stores how a request that ended now is brought back.
func (h *handler) keep(ctx context.Context, on undo.Execer, kind string, req *Request) (*undo.Ticket, error) {
	t, err := h.d.Steps.Keep(ctx, on, undo.Step{Kind: kind, Subject: req.ID, By: req.DecidedBy, Before: ended{req.Status, *req.DecidedAt}})
	if err != nil {
		return nil, fmt.Errorf("keeping the request as it was: %w", err)
	}
	return t, nil
}

// approve handles POST /api/v1/portal/access-requests/{id}/approve.
//
// @Summary      Approve an access request
// @Description  Creates a person share of the item for the requester with the permission given, viewer or editor, recorded with origin access_request (#2090), and tells the requester. Whoever may give access to the item now, where it is now: the owner of an asset, collection or prompt, who manages a site, who can open and change a file without a share of it, or an administrator. Nobody answers their own request: 404, as for everybody else. 403 when their persona withholds sharing, 409 for a prompt that is not personal any more, which has nothing to share. The share and the answer are written together. A site asked for from its own address (#3535) is approved as viewer, for the environment that was asked for. A request for the portal or a section (#3434) takes no body and gives nothing by itself: an administrator gives the person access on their own page, and this tells them it was done. The answer can be taken back with undo, which ends the share. 409 says who answered first, and when. An agent is refused with 409 APPROVAL_REQUIRED, and nothing changes.
// @Tags         Access requests
// @Accept       json
// @Produce      json
// @Param        id    path  string         true   "Request id"
// @Param        body  body  DecideRequest  false  "The permission, for an item"
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Answered
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/access-requests/{id}/approve [post]
func (h *handler) approve(w http.ResponseWriter, r *http.Request) {
	var in DecideRequest
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	h.answer(w, r, func(ctx context.Context, on undo.Execer, a *answering, req *Request) error {
		if req.TargetType != TargetPortal && req.TargetType != TargetSection {
			if err := h.share(ctx, on, a, req, in.Permission); err != nil {
				return err
			}
		}
		req.Status = StatusApproved
		return nil
	})
}

var (
	errPermission = errors.New("permission must be viewer or editor")
	errSiteView   = errors.New("a request for a site is approved as viewer; who manages the site is changed on the site itself")
	errNoSharing  = errors.New(access.ErrSharingNotAllowed)
	errPublic     = errors.New("this prompt is not personal any more, so there is nothing to share; the request can only be declined")
)

// share gives the requester of an item the permission.
func (h *handler) share(ctx context.Context, on undo.Execer, a *answering, req *Request, permission string) (err error) {
	switch {
	case permission != WantView && permission != WantEdit:
		return errPermission
	case a.req.Gone:
		return errGone
	case a.item.Public:
		return errPublic
	case h.d.CanShare != nil && !h.d.IsAdmin(a.user) && !h.d.CanShare(a.user):
		return errNoSharing
	}
	req.Permission = permission
	if req.TargetType == TargetSite {
		return h.shareSite(ctx, on, a, req)
	}
	if req.ShareID, err = h.d.Share(ctx, on, a.user, req); err != nil {
		return fmt.Errorf("sharing what was asked for: %w", err)
	}
	return nil
}

// shareSite gives the requester of a site what they asked for.
func (h *handler) shareSite(ctx context.Context, on undo.Execer, a *answering, req *Request) (err error) {
	switch {
	case req.Permission != WantView:
		return errSiteView
	case h.d.ShareSite == nil:
		return errGone
	}
	if req.ShareID, a.after, err = h.d.ShareSite(ctx, on, a.user, req); err != nil {
		return fmt.Errorf("sharing the site that was asked for: %w", err)
	}
	return nil
}

// decline handles POST /api/v1/portal/access-requests/{id}/decline.
//
// @Summary      Decline an access request
// @Description  Closes the request without a share and tells the requester (#2090), with the reason when one is given, up to 500 characters (#3306). Whoever may give access to the item now, or an administrator, and never the person who asked. The answer can be taken back with undo. 409 says who answered first, and when. An agent is refused with 409 APPROVAL_REQUIRED, and nothing changes.
// @Tags         Access requests
// @Accept       json
// @Produce      json
// @Param        id    path  string          true   "Request id"
// @Param        body  body  DeclineRequest  false  "Why"
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Answered
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/access-requests/{id}/decline [post]
func (h *handler) decline(w http.ResponseWriter, r *http.Request) {
	var in DeclineRequest
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	reason, err := clean(in.Reason, "reason", maxReasonLen)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.answer(w, r, func(_ context.Context, _ undo.Execer, _ *answering, req *Request) error {
		req.Status, req.Reason = StatusDeclined, reason
		return nil
	})
}

// withdraw handles DELETE /api/v1/portal/access-requests/{id}.
//
// @Summary      Take back a request for access
// @Description  Ends the caller's own request while it waits (#3306): nobody can answer it any more. It still counts as one of the three a day. undo makes it wait again. Somebody else's request is 404; one that was answered is 409 with who answered it, and when.
// @Tags         Access requests
// @Produce      json
// @Param        id  path  string  true  "Request id"
// @Success      200  {object}  Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Answered
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/access-requests/{id} [delete]
func (h *handler) withdraw(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return
	}
	out := Answer{}
	var err error
	out.Request, err = h.d.Store.Change(r.Context(), r.PathValue("id"), func(ctx context.Context, on undo.Execer, req *Request) (err error) {
		if req.RequesterID != user.UserID {
			return ErrNotFound
		}
		if req.Status != StatusPending {
			return &AnsweredError{Request: *req}
		}
		at := time.Now().UTC().Truncate(time.Microsecond)
		req.Status, req.DecidedBy, req.DecidedAt = StatusWithdrawn, user.Email, &at
		out.Undo, err = h.keep(ctx, on, withdrawKind, req)
		return err
	})
	if answered, ok := errors.AsType[*AnsweredError](err); ok {
		answered.Request = *h.told(user, &answered.Request)
	}
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	h.d.ended(r.Context(), out.ID)
	out.Request = h.told(user, out.Request)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// waitAgain puts a request back to waiting, as if it had not ended.
func waitAgain(r *Request) {
	r.Status, r.Permission, r.Reason, r.DecidedBy, r.DecidedAt, r.ShareID = StatusPending, "", "", "", nil, ""
}

// mayUnanswer lets an answer be taken back by whoever could give it now, never
// by an agent.
func (h *handler) mayUnanswer(ctx context.Context, _, id string, _ json.RawMessage) error {
	user := access.GetUser(ctx)
	if user == nil {
		return undo.ErrNotAllowed
	}
	_, err := h.mayDecide(ctx, user, id)
	if errors.Is(err, ErrNotFound) {
		return undo.ErrNotAllowed
	}
	return err
}

// unanswer takes an answer back: the request waits again, and a share the
// answer made ends. A share changed since is left, and so is the answer.
func (h *handler) unanswer(ctx context.Context, by, id string, before json.RawMessage) error {
	user := access.GetUser(ctx)
	var was ended
	if err := json.Unmarshal(before, &was); err != nil || user == nil {
		return undo.ErrChanged
	}
	a, err := h.mayDecide(ctx, user, id)
	if err != nil {
		return err
	}
	req, err := h.d.Store.Change(ctx, id, func(ctx context.Context, on undo.Execer, req *Request) error {
		if !was.is(req) {
			return undo.ErrChanged
		}
		if req.ShareID != "" {
			if ok, err := h.d.Unshare(ctx, on, req.ShareID, req.Permission, by); err != nil {
				return err
			} else if !ok {
				return undo.ErrChanged
			}
		}
		waitAgain(req)
		return nil
	})
	if err != nil {
		return fmt.Errorf("taking the answer back: %w", err)
	}
	if h.d.NotifyRequester != nil {
		// They were told the answer, so they are told it no longer holds.
		req.DecidedBy = by
		h.d.NotifyRequester(ctx, req, a.item.Name)
	}
	return nil
}

// askAgain makes a request its sender took back wait again.
func (h *handler) askAgain(ctx context.Context, _, id string, before json.RawMessage) error {
	var was ended
	if err := json.Unmarshal(before, &was); err != nil {
		return undo.ErrChanged
	}
	_, err := h.d.Store.Change(ctx, id, func(_ context.Context, _ undo.Execer, req *Request) error {
		if !was.is(req) {
			return undo.ErrChanged
		}
		waitAgain(req)
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("asking again: %w", err)
	}
	return nil
}

// writeRefused answers a change of a request that was refused or failed.
func writeRefused(w http.ResponseWriter, r *http.Request, err error) {
	var answered *AnsweredError
	switch {
	case errors.As(err, &answered):
		was := answered.Request
		httpjson.WriteProblem(w, http.StatusConflict, Answered{
			ProblemDetail: httpjson.Problem(http.StatusConflict, answered.Error()),
			Outcome:       was.Status, DecidedBy: was.DecidedBy, DecidedAt: was.DecidedAt,
		})
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
	case errors.Is(err, errPermission):
		httpjson.WriteError(w, http.StatusBadRequest, errPermission.Error())
	case errors.Is(err, errSiteView):
		httpjson.WriteError(w, http.StatusBadRequest, errSiteView.Error())
	case errors.Is(err, errNoSharing):
		httpjson.WriteError(w, http.StatusForbidden, errNoSharing.Error())
	case errors.Is(err, errGone):
		httpjson.WriteError(w, http.StatusConflict, errGone.Error())
	case errors.Is(err, ErrNoEnvironment):
		httpjson.WriteError(w, http.StatusConflict, ErrNoEnvironment.Error())
	case errors.Is(err, agentError{}):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, errPublic):
		httpjson.WriteError(w, http.StatusConflict, errPublic.Error())
	default:
		fail(w, r, err)
	}
}
