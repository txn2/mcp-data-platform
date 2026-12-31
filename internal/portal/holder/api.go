package holder

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	route   = "/api/v1/portal/waiting/{kind}/{id}/holder"
	maxBody = 8 << 10
)

// What each change is audited as.
const (
	auditTake    = "waiting.take"
	auditHand    = "waiting.hand"
	auditPutBack = "waiting.put_back"
	auditRemind  = "waiting.remind"
)

// People are those who may decide a request.
type People struct {
	People []Decider `json:"people"`
}

// Register mounts the routes behind wrap, the portal's authentication. A nil
// Service mounts none.
func (s *Service) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if s == nil {
		return
	}
	mux.Handle("GET "+route, wrap(http.HandlerFunc(s.serveHolder)))
	mux.Handle("GET "+route+"/people", wrap(http.HandlerFunc(s.servePeople)))
	mux.Handle("POST "+route, wrap(http.HandlerFunc(s.serveHold)))
	mux.Handle("DELETE "+route, wrap(http.HandlerFunc(s.servePutBack)))
	mux.Handle("POST "+route+"/remind", wrap(http.HandlerFunc(s.serveRemind)))
}

// asks opens the request a route names, writing the refusal of a caller who may
// not read it.
func (s *Service) asks(w http.ResponseWriter, r *http.Request) *asked {
	me := access.GetUser(r.Context())
	if me == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return nil
	}
	a, err := s.open(r, me, r.PathValue("kind"), r.PathValue("id"))
	if err != nil {
		writeRefused(w, r, err)
		return nil
	}
	return a
}

// writeRefused answers a request that was refused or failed.
func writeRefused(w http.ResponseWriter, r *http.Request, err error) {
	refused, is := errors.AsType[*refusedError](err)
	switch {
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case is:
		httpjson.WriteError(w, refused.status, refused.msg)
	default:
		reqlog.Failed(r, "who a request waits on", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "who this request waits on could not be read or changed")
	}
}

// answerHolder answers a change with who the request waits on since.
func (s *Service) answerHolder(w http.ResponseWriter, a *asked, notified bool) {
	err := a.read(a.req.ID)
	if err != nil {
		writeRefused(w, a.r, err)
		return
	}
	out, err := s.holder(a)
	if err != nil {
		writeRefused(w, a.r, err)
		return
	}
	out.Notified = notified
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// serveHolder handles GET /api/v1/portal/waiting/{kind}/{id}/holder.
//
// @Summary      Who a request waits on
// @Description  Who a request waits on now (waits_on), for whoever may read the request, an agent included (#3710), and for whoever may decide it every change of whose it is (changes): who took it, handed it over or put it back, when, and what was written to the person it was handed to. waits_on.why is named, asked, owner or queue by the rules, and taken or handed once somebody made it theirs: then by and at say who and when. days is how many days it waits on them, once that is the period of Settings > Approvals after which the others see it too, and reminded_at when they were reminded in the last 24 hours. A request that ended has no waits_on. 404 for a request the caller may not read, as for one that does not exist.
// @Tags         Inbox
// @Produce      json
// @Param        kind  path  string  true  "approval or access_request"
// @Param        id    path  string  true  "Request id"
// @Success      200  {object}  Holder
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/waiting/{kind}/{id}/holder [get]
func (s *Service) serveHolder(w http.ResponseWriter, r *http.Request) {
	a := s.asks(w, r)
	if a == nil {
		return
	}
	out, err := s.holder(a)
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// servePeople handles GET /api/v1/portal/waiting/{kind}/{id}/holder/people.
//
// @Summary      Who may decide a request
// @Description  Everybody who may decide the request now, by name, for whoever may decide it themselves (#3710): the people it can be handed to. Nobody of an external persona is among them, and a request that ended has none. 403 for somebody who reads the request and may not decide it, 404 for a request the caller may not read.
// @Tags         Inbox
// @Produce      json
// @Param        kind  path  string  true  "approval or access_request"
// @Param        id    path  string  true  "Request id"
// @Success      200  {object}  People
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/waiting/{kind}/{id}/holder/people [get]
func (s *Service) servePeople(w http.ResponseWriter, r *http.Request) {
	a := s.asks(w, r)
	if a == nil {
		return
	}
	people, err := s.deciders(a)
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, People{People: people})
}

// serveHold handles POST /api/v1/portal/waiting/{kind}/{id}/holder.
//
// @Summary      Take a request or hand it over
// @Description  Makes a request that waits the caller's, or with person somebody else's (#3710). It decides nothing: whoever could decide the request still can, and is asked the same when they do. The request then waits on that person by name, and is in the queue of the others as well, with who has it. Only somebody who may decide a request takes it or hands it over, and only to a person who may decide it, who gets a notice with the note. held_by is who had it when the caller looked, empty for nobody: 409 with who has it now when that changed, so of two people who take it at once one gets it. Taking a request that is already the caller's changes nothing. 409 for a request that ended, and for an agent (APPROVAL_REQUIRED). kind is approval or access_request; the other kinds of the Inbox are written to one person (422). 404 for a request the caller may not read.
// @Tags         Inbox
// @Accept       json
// @Produce      json
// @Param        kind  path  string  true   "approval or access_request"
// @Param        id    path  string  true   "Request id"
// @Param        body  body  Hold    false  "Whom to hand it to"
// @Success      200  {object}  Holder
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/waiting/{kind}/{id}/holder [post]
func (s *Service) serveHold(w http.ResponseWriter, r *http.Request) {
	a := s.asks(w, r)
	if a == nil {
		return
	}
	var in Hold
	if r.ContentLength != 0 {
		if err := httpjson.DecodeBody(w, r, &in, maxBody); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "the request body is not the JSON this route takes")
			return
		}
	}
	tool, person := auditTake, a.me.Email
	if in.Person != "" {
		tool, person = auditHand, in.Person
	}
	err := a.mayChange()
	told := false
	if err == nil {
		told, err = s.hold(a, in)
	}
	s.record(a, tool, strings.ToLower(strings.TrimSpace(person)), err)
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	s.answerHolder(w, a, told)
}

// servePutBack handles DELETE /api/v1/portal/waiting/{kind}/{id}/holder.
//
// @Summary      Put a request back
// @Description  Gives a request the caller took or was handed back to everybody who may decide it (#3710): it waits on nobody by name, and is in their queue. Only the person who has it puts it back; 409 names who has it otherwise. 409 for a request that ended, and for an agent (APPROVAL_REQUIRED). 404 for a request the caller may not read.
// @Tags         Inbox
// @Produce      json
// @Param        kind  path  string  true  "approval or access_request"
// @Param        id    path  string  true  "Request id"
// @Success      200  {object}  Holder
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/waiting/{kind}/{id}/holder [delete]
func (s *Service) servePutBack(w http.ResponseWriter, r *http.Request) {
	a := s.asks(w, r)
	if a == nil {
		return
	}
	err := a.mayChange()
	if err == nil {
		err = s.putBack(a)
	}
	s.record(a, auditPutBack, "", err)
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	s.answerHolder(w, a, false)
}

// serveRemind handles POST /api/v1/portal/waiting/{kind}/{id}/holder/remind.
//
// @Summary      Remind whom a request waits on
// @Description  Sends the people a request waits on by name a notice that it waits (#3710), for whoever may decide it. A person is reminded of a request once in 24 hours, whoever asks and the platform's own reminder included: 429 with when the next one can be sent. 409 for a request that waits on nobody by name, on the caller or no more, when the person cannot be notified, and for an agent (APPROVAL_REQUIRED). 404 for a request the caller may not read.
// @Tags         Inbox
// @Produce      json
// @Param        kind  path  string  true  "approval or access_request"
// @Param        id    path  string  true  "Request id"
// @Success      200  {object}  Reminded
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      429  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/waiting/{kind}/{id}/holder/remind [post]
func (s *Service) serveRemind(w http.ResponseWriter, r *http.Request) {
	a := s.asks(w, r)
	if a == nil {
		return
	}
	var out *Reminded
	err := a.mayChange()
	if err == nil {
		out, err = s.remind(a)
	}
	person := ""
	if out != nil {
		person = strings.Join(out.People, ", ")
	}
	s.record(a, auditRemind, person, err)
	if err != nil {
		writeRefused(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// record audits one change, refused or made: which request and which person,
// never what was written to them. An agent's call is audited as the tool call
// it is.
func (s *Service) record(a *asked, tool, person string, opErr error) {
	ctx := a.r.Context()
	if s.Audit == nil || selfcall.ByTool(ctx) {
		return
	}
	params := map[string]any{"kind": a.kindName, "id": a.req.ID}
	if person != "" {
		params["person"] = person
	}
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: tool, Source: "portal", Transport: "http",
		Authorized: true, Success: opErr == nil, UserID: a.me.UserID, UserEmail: a.me.Email, Parameters: params,
	}
	if s.PersonaName != nil {
		ev.Persona = s.PersonaName(a.me.Roles)
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := s.Audit.Log(ctx, ev); err != nil {
		slog.WarnContext(ctx, "a change of who has a request was not audited",
			"tool", tool, "error", logsan.SanitizeForLog(err.Error()))
	}
}

// Hold is what taking a request, or handing it over, says.
type Hold struct {
	// Person is whom it is handed to, empty to take it.
	Person string `json:"person,omitempty" example:"dana@example.com"`
	// Note is what they are told, up to 500 characters.
	Note string `json:"note,omitempty" example:"You know this site better."`
	// HeldBy is who had taken it or been handed it when the caller looked, empty
	// for nobody. The change is refused when that is somebody else now.
	HeldBy string `json:"held_by,omitempty" example:"sam@example.com"`
}
