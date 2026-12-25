// Package calltry runs the code of a policy or a transform before the handler
// is saved (#3414): a policy on calls that were made, a transform on an answer
// the administrator pastes. Nothing is sent, stored or counted.
//
// Who may ask: administrators, whose own rights the code runs with, so that
// trying a version approved by somebody else lends nobody that person's. The
// past calls are what the audit log keeps of them, with every secret left out
// as it is there, and what was asked is recorded without them.
package calltry

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/conncalls"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	// maxBody holds a pasted answer.
	maxBody = 1 << 20
	days    = 7
	// maxConnections is how many connections of a pattern past calls are read
	// from.
	maxConnections = 10
	// longest bounds one request.
	longest = 90 * time.Second
	// maxLine is in characters.
	maxLine = 200
)

// Deps is what the route reads.
type Deps struct {
	DB *sql.DB
	// Evaluator is nil on a deployment that runs no handlers.
	Evaluator *callrun.Evaluator
	Scripts   interface {
		GetByID(ctx context.Context, id string) (*script.Script, error)
		GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
	}
	// Approved is the version approved for handlers, false for none.
	Approved func(ctx context.Context, scriptID string) (version int, ok bool)
	// Connections are the names the calls of every connection carry.
	Connections func(ctx context.Context) []string
	// Admin is who asks.
	Admin func(*http.Request) (email string, roles []string)
	// Record writes what was asked to the audit log.
	Record func(ctx context.Context, by, tool string, params map[string]any, failed error)
}

type api struct{ Deps }

// Mount serves the route under prefix behind the administrators' sign-in.
func Mount(mux *http.ServeMux, prefix string, auth func(http.Handler) http.Handler, d Deps) {
	a := &api{d}
	mux.Handle("POST "+prefix+"/scripts/{id}/call-try", auth(http.HandlerFunc(a.try)))
}

// Asked is a handler as its form has it, saved or not.
type Asked struct {
	Kind string `json:"kind" enums:"policy,transform" example:"policy"`
	// Handler is the saved handler being changed: what it has counted counts.
	Handler    string                  `json:"handler,omitempty"`
	Connection string                  `json:"connection" example:"billing"`
	Operations []string                `json:"operations" example:"createRefund"`
	Personas   []string                `json:"personas"`
	Users      []string                `json:"users"`
	Conditions []callhandler.Condition `json:"conditions"`
	Args       map[string]any          `json:"args"`
	TimeoutMS  int                     `json:"timeout_ms" example:"2000"`
	OnFailure  string                  `json:"on_failure" example:"hold"`
	ItemsPath  string                  `json:"items_path"`
	Writes     map[string]bool         `json:"writes"`
	// Approve tries the newest version, which saving would approve.
	Approve bool `json:"approve"`
	// Answer is what a transform is tried on.
	Answer map[string]any `json:"answer,omitempty"`
}

// The problems of a version that cannot be tried.
const (
	noneApproved = "none_approved"
	noFunction   = "no_function"
)

// Tried is what the code did.
type Tried struct {
	// Version is the one that was tried, and Problem why none could be.
	Version int    `json:"version" example:"4"`
	Problem string `json:"problem,omitempty" enums:"none_approved,no_function"`
	// Calls are what a policy or a watch makes of the newest calls that it fits, and
	// NotKept how many more fit whose contents the log does not have.
	Calls   []Call `json:"calls"`
	NotKept int    `json:"not_kept" example:"0"`
	// Answer is what a transform makes of the pasted answer.
	Answer map[string]any `json:"answer,omitempty"`
	// Error is why a transform failed.
	Error *Failure `json:"error,omitempty"`
}

// Call is one past call and what the policy makes of it.
type Call struct {
	ID        string    `json:"id" example:"evt_7f3a9c21"`
	At        time.Time `json:"at"`
	Person    string    `json:"person" example:"dana@example.com"`
	Operation string    `json:"operation" example:"createRefund"`
	Line      string    `json:"line,omitempty" example:"POST /refunds"`
	// Does is sent, refused or waits for a policy: with an Error it is what the
	// handler does when its code fails. For a watch it is starts, or nothing
	// for a call that did not work, which a watch leaves alone.
	Does string `json:"does" enums:"sent,refused,waits,starts,nothing" example:"waits"`
	// Says is the reason of the refusal, or what the approver is told.
	Says      string   `json:"says,omitempty" example:"This refund is over $500."`
	Approvers []string `json:"approvers,omitempty" example:"finance"`
	Error     *Failure `json:"error,omitempty"`
}

// Failure is why the code stopped.
type Failure struct {
	Message string `json:"message" example:"key \"amount\" is missing"`
	Line    int    `json:"line,omitempty" example:"14"`
}

var does = map[string]string{callrun.VerdictRuns: "sent", callrun.VerdictDenied: "refused", callrun.VerdictHeld: "waits"}

// try handles POST /api/v1/admin/scripts/{id}/call-try.
//
// @Summary      Try a policy or a transform before it is saved
// @Description  Runs the code of a policy on the newest five calls of the last 7 days that the choice fits, or a transform on an answer that is sent along (#3414). The version is the one approved for handlers, or the newest with approve, as after saving. Nothing is sent, counted, stored or announced; what the code reads, it does read, with the rights of the administrator who asks. Recorded in the audit log. For a watch, no code runs: each call says whether it would start a run. POST /admin/connections/{kind}/{name}/calls/fit counts the calls of each kind.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Automation id"
// @Param        body  body  Asked   true  "The handler as the form has it"
// @Success      200  {object}  Tried
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/scripts/{id}/call-try [post]
func (a *api) try(w http.ResponseWriter, r *http.Request) {
	var in Asked
	if err := httpjson.DecodeBody(w, r, &in, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The answer is not valid JSON, or it is larger than 1 MB.")
		return
	}
	h, refusal := in.handler(r.PathValue("id"))
	if refusal != "" {
		httpjson.WriteError(w, http.StatusBadRequest, refusal)
		return
	}
	if a.Evaluator == nil {
		httpjson.WriteError(w, http.StatusConflict, "This portal runs no handlers: it has no database, or approvals are not set up.")
		return
	}
	ctx, done := context.WithTimeout(r.Context(), longest)
	defer done()
	by, roles := a.Admin(r)
	out, err := a.run(ctx, h, in, approval.RunAs{Approver: by, Roles: roles})
	a.Record(r.Context(), by, "call_handler_try", map[string]any{
		"script": h.ScriptID, "kind": h.Kind, "connection": h.Connection, "operations": h.Operations,
	}, err)
	switch {
	case errors.Is(err, script.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "This automation was deleted.")
	case err != nil:
		slog.WarnContext(r.Context(), "trying a handler failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "It could not be tried. Try again.")
	default:
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}

// handler is what is asked as a handler, or why it cannot be one.
func (in Asked) handler(scriptID string) (h callhandler.Handler, refusal string) {
	switch {
	case in.Kind == callhandler.KindTransform && in.Answer == nil:
		return h, "Paste an answer, to see what people would get."
	case uuid.Validate(scriptID) != nil, in.Handler != "" && uuid.Validate(in.Handler) != nil:
		return h, "Choose the automation and the handler by their ids."
	}
	h = callhandler.Handler{
		ID: in.Handler, ScriptID: scriptID, Kind: in.Kind, Connection: in.Connection, Operations: in.Operations, Personas: in.Personas,
		Users: in.Users, Conditions: in.Conditions, Args: in.Args, TimeoutMS: in.TimeoutMS, OnFailure: in.OnFailure,
		ItemsPath: in.ItemsPath, Writes: in.Writes, Enabled: true,
	}
	h.Normalize()
	if err := h.Validate(); err != nil {
		return h, strings.TrimSuffix(err.Error(), ": "+callhandler.ErrInvalid.Error())
	}
	return h, ""
}

func (a *api) run(ctx context.Context, h callhandler.Handler, in Asked, as approval.RunAs) (*Tried, error) {
	out := &Tried{Calls: []Call{}}
	source, err := a.version(ctx, h.ScriptID, in.Approve, out)
	if err != nil || out.Problem != "" {
		return out, err
	}
	if !serves(source, h.Kind) {
		out.Problem = noFunction
		return out, nil
	}
	as.Version = out.Version
	trial := a.Evaluator.Trial(h, as)
	found, err := a.newest(ctx, h, out)
	if err != nil {
		return out, err
	}
	switch h.Kind {
	case callhandler.KindWatch:
		for _, f := range found {
			out.Calls = append(out.Calls, watched(f))
		}
	case callhandler.KindTransform:
		c := &callhandler.Call{Connection: h.Connection, User: as.Approver, Time: time.Now().UTC(), Arguments: map[string]any{}}
		if len(found) > 0 {
			c = found[0].call
		}
		out.transform(ctx, trial, c, in.Answer)
	default:
		out.Calls = policies(ctx, trial, found)
	}
	return out, nil
}

// transform puts what the code makes of answer on out, or why it failed.
func (out *Tried) transform(ctx context.Context, t *callrun.Trial, c *callhandler.Call, answer map[string]any) {
	var err error
	if out.Answer, err = t.Transform(ctx, c, answer); err != nil {
		out.Error = failure(err.Error())
	}
	out.NotKept = 0
}

// policies tries the policy on the calls found, at the same time.
func policies(ctx context.Context, t *callrun.Trial, found []past) []Call {
	out := make([]Call, len(found))
	var wg sync.WaitGroup
	for i, f := range found {
		wg.Go(func() { out[i] = policy(ctx, t, f) })
	}
	wg.Wait()
	return out
}

// checks say whether code can serve a kind. A watch starts a run as anything
// else does.
var checks = map[string]func(string) error{callhandler.KindPolicy: callhandler.CheckPolicy, callhandler.KindTransform: callhandler.CheckTransform}

func serves(source, kind string) bool {
	check := checks[kind]
	return check == nil || check(source) == nil
}

// version puts the version to try on out, and answers its code.
func (a *api) version(ctx context.Context, id string, newest bool, out *Tried) (string, error) {
	sc, err := a.Scripts.GetByID(ctx, id)
	if err == nil && sc == nil {
		err = script.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading the automation: %w", err)
	}
	out.Version = sc.Version
	if !newest {
		n, ok := a.Approved(ctx, id)
		if !ok {
			out.Version, out.Problem = 0, noneApproved
			return "", nil
		}
		out.Version = n
	}
	v, err := a.Scripts.GetVersion(ctx, id, out.Version)
	if err == nil && v == nil {
		err = script.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading the version: %w", err)
	}
	return v.Source, nil
}

// past is a call from the log, as handlers are given it.
type past struct {
	conncalls.Call
	call *callhandler.Call
}

// newest is the newest calls h fits whose contents the log has.
func (a *api) newest(ctx context.Context, h callhandler.Handler, out *Tried) ([]past, error) {
	found, read, unread := []past{}, 0, h
	unread.Conditions = nil // values that are not in the log cannot be compared
	for _, name := range a.Connections(ctx) {
		if !callhandler.ConnectionMatches(h.Connection, name) {
			continue
		}
		read++
		if read > maxConnections {
			break
		}
		_, err := conncalls.Each(ctx, a.DB, name, time.Now().AddDate(0, 0, -days), func(c conncalls.Call) {
			pc := &middleware.PlatformContext{Connection: name, UserEmail: c.User, PersonaName: c.Persona, ToolkitKind: c.Kind}
			call := a.Evaluator.BuildCall(ctx, pc, c.Tool, c.Args)
			call.Time = c.At
			switch {
			case !c.Whole:
				if unread.Matches(call) {
					out.NotKept++
				}
			case h.Matches(call):
				found = keepNewest(found, past{c, call})
			}
		})
		if err != nil {
			return nil, fmt.Errorf("looking for past calls: %w", err)
		}
	}
	return found, nil
}

// keepNewest is the newest calls with p among them, no more than are tried.
func keepNewest(have []past, p past) []past {
	at := len(have)
	for at > 0 && p.At.After(have[at-1].At) {
		at--
	}
	if at == callrun.TryAtOnce {
		return have
	}
	have = append(have[:at:at], append([]past{p}, have[at:]...)...)
	return have[:min(len(have), callrun.TryAtOnce)]
}

func asked(f past) Call {
	return Call{ID: f.ID, At: f.At, Person: f.User, Operation: cmp.Or(f.call.Operation, f.Tool), Line: line(f.call)}
}

func watched(f past) Call {
	out := asked(f)
	out.Does = "nothing"
	if f.Worked {
		out.Does = "starts"
	}
	return out
}

func policy(ctx context.Context, t *callrun.Trial, f past) Call {
	out := asked(f)
	v, failed := t.Policy(ctx, f.call)
	out.Does, out.Says, out.Approvers = does[v.Outcome], v.Reason, v.Approvers
	if len(v.Asks) > 0 {
		out.Says = v.Asks[0].Summary
	}
	if failed != "" {
		out.Error, out.Says = failure(failed), ""
	}
	return out
}

func failure(text string) *Failure {
	return &Failure{Message: runfact.Message(text), Line: runfact.Line(text)}
}

// line says shortly what a call was.
func line(c *callhandler.Call) string {
	text := []rune(strings.Join(strings.Fields(cmp.Or(strings.TrimSpace(c.Method+" "+c.Path), c.SQL)), " "))
	if len(text) > maxLine {
		return string(text[:maxLine-1]) + "…"
	}
	return string(text)
}
