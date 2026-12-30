package apprhttp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist"
	"github.com/txn2/mcp-data-platform/internal/approval/apprtool"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// registerPages mounts what the Approvals pages read and decide with (#3331,
// #3332).
func (h *handler) registerPages(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+Prefix+"/list", wrap(http.HandlerFunc(h.pageOfList)))
	mux.Handle("GET "+Prefix+"/{id}/page", wrap(http.HandlerFunc(h.page)))
	mux.Handle("POST "+Prefix+"/{id}/approve", wrap(http.HandlerFunc(h.approve)))
	mux.Handle("POST "+Prefix+"/{id}/decline", wrap(http.HandlerFunc(h.decline)))
	mux.Handle("POST "+Prefix+"/{id}/withdraw", wrap(http.HandlerFunc(h.withdraw)))
}

// pageOfList answers one part of the list.
//
// @Summary      List approval requests by part
// @Description  A page of requests, each with what it asks for in a sentence, what the caller may do with it and, while it waits, who it waits on (waits_on, #3600). part is decide (what waits for the caller's decision, what ends soonest first), asked (what the caller asked for) or all (everything they may read, which for an administrator is every request); the last two are newest first. parts counts each part, whole and with the same search and filters. q searches what is asked, the reason, who asked, who decided and the request's id. Filters: f.type, f.status (pending, approved, denied, withdrawn, expired), f.by (an address), f.at and f.closed (1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05), f.decided_by (an address, not_yet, or nobody for a request that was taken back or ran out) and f.agent (yes, no). Sorts: name (what is asked), ends, at, closed, by and decided_by (by the name shown), status, type.
// @Tags         Approvals
// @Produce      json
// @Param        part          query  string    false  "decide (default), asked or all"
// @Param        q             query  string    false  "Words"
// @Param        f.type        query  []string  false  "One of the types the answer lists"
// @Param        f.status      query  []string  false  "pending, approved, denied, withdrawn or expired"
// @Param        f.by          query  []string  false  "Who asked, by address"
// @Param        f.at          query  []string  false  "When it was asked"
// @Param        f.closed      query  []string  false  "When it was decided, taken back or ran out"
// @Param        f.decided_by  query  []string  false  "Who decided, by address, or not_yet or nobody"
// @Param        f.agent       query  []string  false  "yes for a request an assistant made"
// @Param        sort          query  string    false  "name, ends, at, closed, by, decided_by, status or type; a leading minus for the other direction"
// @Param        page          query  integer   false  "Page, from 1"
// @Param        per_page      query  integer   false  "Requests on a page (default 50, at most 200)"
// @Param        tz            query  string    false  "Time zone of the days, such as Europe/Berlin"
// @Success      200  {object}  apprlist.List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/approvals/list [get]
func (h *handler) pageOfList(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.person(w, r)
	if !ok {
		return
	}
	part := r.URL.Query().Get("part")
	switch part {
	case "":
		part = apprlist.PartDecide
	case apprlist.PartDecide, apprlist.PartAsked, apprlist.PartAll:
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "part is decide, asked or all")
		return
	}
	req, err := listquery.Read(r, apprlist.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := h.cfg.Lists.List(r.Context(), actor, part, req)
	answer(w, out, err)
}

// person is the caller, who has an address: a request belongs to one, and a
// caller without one would match the requests that have none.
func (h *handler) person(w http.ResponseWriter, r *http.Request) (approval.Actor, bool) {
	actor, ok := h.actor(w, r)
	if ok && strings.TrimSpace(actor.Email) == "" {
		httpjson.WriteError(w, http.StatusForbidden, "Approvals require an account with an email address.")
		return actor, false
	}
	return actor, ok
}

// page answers one request as its page shows it.
//
// @Summary      Read the page of an approval request
// @Description  One request with what is asked in a sentence, what a yes and a no do, how the thing it is about stands now, whether an approved change was carried out, what the caller may do, who it waits on (waits_on: the people it names, whoever asked when they may decide it, the owner of what it is about when they may, or a queue; #3600), and where it stands among the requests that wait for them. words.blocked says why a request can only be declined: its file version or its connection was deleted since. A request the caller may not read answers as one that is not there.
// @Tags         Approvals
// @Produce      json
// @Param        id  path  string  true  "Request id"
// @Success      200  {object}  apprlist.Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/approvals/{id}/page [get]
func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.person(w, r)
	if !ok {
		return
	}
	req, err := h.cfg.Service.Get(r.Context(), actor, r.PathValue("id"))
	h.answerPage(w, r, actor, req, err)
}

func (h *handler) answerPage(w http.ResponseWriter, r *http.Request, actor approval.Actor, req *approval.Request, err error) {
	if err != nil {
		h.refuse(w, r, actor, err)
		return
	}
	out, err := h.cfg.Lists.Page(r.Context(), actor, req)
	if err == nil {
		out.CanOpen, err = h.opens(r, req)
	}
	answer(w, out, err)
}

// opens reports whether the caller may open the file version req is about.
func (h *handler) opens(r *http.Request, req *approval.Request) (bool, error) {
	if req.File == nil || !req.File.Kept || h.cfg.Service.Opens == nil || h.cfg.As == nil {
		return false, nil
	}
	_, err := h.cfg.Service.Opens(h.cfg.As(r), req.File.Reference, req.File.Version)
	if errors.Is(err, approval.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

type (
	approveRequest struct {
		// Note is for the person who asked, at most 2,000 characters.
		Note string `json:"note,omitempty" example:"Tell me how many come."`
		// Calls and Until are what approving a call grants: that many calls (at
		// most what was asked; 0 is what was asked) until a deadline (24 hours
		// from now when omitted, at most 90 days).
		Calls int        `json:"calls,omitempty" example:"3"`
		Until *time.Time `json:"until,omitempty"`
	}
	declineRequest struct {
		// Reason is what the person who asked reads, at most 2,000 characters.
		Reason string `json:"reason" example:"Not before Monday." validate:"required"`
	}
	// Decided is the answer to a decision that came second: the error, and
	// what was decided first.
	Decided struct {
		httpjson.ProblemDetail
		Status    string     `json:"decided_status" example:"approved"`
		DecidedBy string     `json:"decided_by,omitempty" example:"dana@example.com"`
		DecidedAt *time.Time `json:"decided_at,omitempty"`
		Note      string     `json:"note,omitempty"`
	}
)

// approve says yes to a request.
//
// @Summary      Approve a request
// @Description  Approves a waiting request and answers its page. For a site or an application this allows the change and does not make it: the person who asked, or their assistant, makes it afterwards. A call is allowed calls times until a deadline; a plan starts at once, and a file version lets the runs that wait for it go on. Decided by the people the request names or an administrator; an administrator can approve their own. 409 with who decided when somebody else was first. 422 when what it is about is gone.
// @Tags         Approvals
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Request id"
// @Param        body  body  approveRequest  true  "A note, and for a call how many and until when"
// @Success      200  {object}  apprlist.Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Decided
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/approvals/{id}/approve [post]
func (h *handler) approve(w http.ResponseWriter, r *http.Request) {
	var in approveRequest
	actor, ok := h.person(w, r)
	if !ok || !decode(w, r, &in) {
		return
	}
	h.rule(w, r, actor, approval.Ruling{Decision: approval.DecisionApprove, Comment: in.Note, Allowance: approval.Allowance{Calls: in.Calls, Until: in.Until}})
}

// decline says no to a request, with the reason.
//
// @Summary      Decline a request
// @Description  Declines a waiting request with a reason, which the person who asked reads, and answers its page. A reason is needed here; the tool manage_approval takes a decision without one. 409 with who decided when somebody else was first.
// @Tags         Approvals
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Request id"
// @Param        body  body  declineRequest  true  "Why not"
// @Success      200  {object}  apprlist.Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Decided
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/approvals/{id}/decline [post]
func (h *handler) decline(w http.ResponseWriter, r *http.Request) {
	var in declineRequest
	actor, ok := h.person(w, r)
	if !ok || !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Reason) == "" {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "Enter a reason.")
		return
	}
	h.rule(w, r, actor, approval.Ruling{Decision: approval.DecisionDeny, Comment: in.Reason})
}

// withdraw takes a request back.
//
// @Summary      Take a request back
// @Description  Ends a waiting request of the caller's own, of a run or a file version, and answers its page. The other types cannot be taken back, and neither can a file version that another person's automation waits for (403).
// @Tags         Approvals
// @Produce      json
// @Param        id  path  string  true  "Request id"
// @Success      200  {object}  apprlist.Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Decided
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/approvals/{id}/withdraw [post]
func (h *handler) withdraw(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.person(w, r)
	if !ok {
		return
	}
	h.rule(w, r, actor, approval.Ruling{Decision: approval.DecisionWithdraw})
}

// rule records a decision and answers the request's page. Whoever may not
// read a request is told nothing about it.
func (h *handler) rule(w http.ResponseWriter, r *http.Request, actor approval.Actor, in approval.Ruling) {
	id := r.PathValue("id")
	_, err := h.cfg.Service.Get(r.Context(), actor, id)
	if err != nil {
		h.refuse(w, r, actor, err)
		return
	}
	req, err := h.cfg.Service.DecideAllowance(r.Context(), actor, id, in)
	h.record(r, actor, apprtool.CmdDecide, map[string]any{"id": id, "decision": in.Decision, "calls": in.Allowance.Calls}, err)
	h.answerPage(w, r, actor, req, err)
}

// refuse answers a decision that was not made: one that came second says who
// was first.
func (h *handler) refuse(w http.ResponseWriter, r *http.Request, actor approval.Actor, err error) {
	if !errors.Is(err, approval.ErrDecided) {
		answer(w, nil, err)
		return
	}
	first, readErr := h.cfg.Service.Get(r.Context(), actor, r.PathValue("id"))
	if readErr != nil {
		answer(w, nil, readErr)
		return
	}
	httpjson.WriteJSON(w, http.StatusConflict, Decided{
		ProblemDetail: httpjson.Problem(http.StatusConflict, "This request was already "+approval.Said(first.Status)+"."),
		Status:        first.Status, DecidedBy: first.DecidedBy, DecidedAt: first.DecidedAt, Note: first.DecisionComment,
	})
}

// waits reads the requests that wait for actor, as their pages show them.
func (c Config) waits(ctx context.Context, actor approval.Actor, most int) (apprlist.Waiting, error) {
	return c.Lists.Waits(ctx, actor, most, func(ctx context.Context, ids []string) ([]approval.Request, error) {
		out := make([]approval.Request, 0, len(ids))
		for some := range slices.Chunk(ids, approval.MaxLimit) {
			read, err := c.Service.List(ctx, actor, approval.Filter{IDs: some, Limit: len(some)})
			if err != nil {
				return nil, err
			}
			out = append(out, read...)
		}
		return out, nil
	})
}
