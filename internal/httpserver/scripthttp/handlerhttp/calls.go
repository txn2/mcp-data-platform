package handlerhttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
)

// pathConnection is the path value a connection route names its connection by.
const pathConnection = "connection"

// maxTestBytes bounds a tested call with an answer to change: 200,000
// characters of it, four bytes each at most, beside the call.
const maxTestBytes = 1 << 20

// Tester answers the test panel (callrun.Evaluator).
type Tester interface {
	Test(ctx context.Context, req callhandler.TestRequest) (map[string]any, error)
}

// registerCalls mounts the routes of the tool-call handlers (#2436): a
// handler's failures, and a connection's handlers, test panel and transform
// order. Every one is an administrator's; anyone else is answered as if it
// held nothing.
func (h *Handler) registerCalls(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/portal/handlers/{id}/failures", wrap(http.HandlerFunc(h.failures)))
	mux.Handle("GET /api/v1/portal/connections/{connection}/handlers", wrap(http.HandlerFunc(h.connectionHandlers)))
	mux.Handle("POST /api/v1/portal/connections/{connection}/handlers/test", wrap(http.HandlerFunc(h.testCall)))
	mux.Handle("PUT /api/v1/portal/connections/{connection}/handlers/order", wrap(http.HandlerFunc(h.orderTransforms)))
	mux.Handle("GET /api/v1/portal/handler-scripts", wrap(http.HandlerFunc(h.handlerScripts)))
}

// handlerScripts lists the scripts a tool-call handler of a kind can run.
//
// @Summary      List the scripts a tool-call handler can run
// @Description  The scripts the Add handler dialog offers for kind policy, transform or watch (#2650): those that run (not libraries) whose latest version defines the kind's entry, matching q, at most 50, each with its first line, projects, parameters, latest version, the version approved for handlers and whether that version defines the entry too, and whether it already holds the most handlers of the kind. others match q and are not written for the kind (#3463). looked is how many scripts were read to find them. An administrator's only.
// @Tags         Scripts
// @Produce      json
// @Param        kind  query  string  true   "policy, transform or watch"
// @Param        q     query  string  false  "Words of the name, the first line of the description, the owner or a project"
// @Success      200  {object}  scripthandler.HandlerScripts
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/handler-scripts [get]
func (h *Handler) handlerScripts(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.deps.Handlers.HandlerScripts(r.Context(), r.URL.Query().Get("kind"), r.URL.Query().Get("q"), c)
	write(w, r, http.StatusOK, out, err)
}

// FailureList is a tool-call handler's newest failures.
type FailureList struct {
	Data []callhandler.Failure `json:"data"`
}

// failures lists a tool-call handler's newest failures.
//
// @Summary      List a tool-call handler's failures
// @Description  The newest failures of a policy or transform, kept seven days: the call it was given (its arguments as the caller sent them, a stored secret still its placeholder), what its script printed, the error and how the call was then treated. An administrator's only; anyone else, the script's owner included, is answered 404.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Handler ID"
// @Success      200  {object}  FailureList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/handlers/{id}/failures [get]
func (h *Handler) failures(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	list, err := h.deps.Handlers.Failures(r.Context(), r.PathValue(pathID), c)
	write(w, r, http.StatusOK, FailureList{Data: list}, err)
}

// ConnectionHandlerList is every tool-call handler on a connection.
type ConnectionHandlerList struct {
	// Connection is the name the connection's calls carry, the one a handler
	// added from its page names (#2649): an MCP connection's connection_name
	// when the path names the instance it is stored under.
	Connection string           `json:"connection" example:"mcptest"`
	Data       []map[string]any `json:"data"`
}

// connectionHandlers lists a connection's tool-call handlers.
//
// @Summary      List a connection's tool-call handlers
// @Description  Every policy, transform and watch that applies to the connection, as its page lists them: policies, transforms in the order they run, then watches, each with its match (operations, personas, users, conditions), settings, state, the version it runs and who approved it, the version waiting for approval, automation (its name, first line and owner), cannot_run (why the version it runs cannot be a handler of its kind, empty when it can), version (what a change of it is based on, sent as If-Match to PUT /portal/handlers/{id}) and stats, its last 24 hours from the audit rows of the calls it matched (matched, denied, held, errors, queued, p50_ms, p99_ms). An administrator's only.
// @Tags         Scripts
// @Produce      json
// @Param        connection  path  string  true  "Connection name"
// @Success      200  {object}  ConnectionHandlerList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/connections/{connection}/handlers [get]
func (h *Handler) connectionHandlers(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	h.writeConnection(w, r, c)
}

// writeConnection answers the handlers of the connection in the path, each with
// the version a change of it is based on.
func (h *Handler) writeConnection(w http.ResponseWriter, r *http.Request, c scripthandler.Caller) {
	name := r.PathValue(pathConnection)
	list, err := h.deps.Handlers.ConnectionHandlers(r.Context(), name, c)
	if facts := h.deps.Handlers.Facts; err == nil && facts != nil && len(list) > 0 {
		ids := make([]string, 0, len(list))
		for _, one := range list {
			id, _ := one[fieldHandler].(string)
			ids = append(ids, id)
		}
		versions, readErr := facts.Versions(r.Context(), ids)
		if readErr != nil {
			err = notRead(readErr)
		}
		for i, one := range list {
			one["version"] = versions[ids[i]]
		}
	}
	write(w, r, http.StatusOK, ConnectionHandlerList{Connection: h.deps.Handlers.CallName(name), Data: list}, err)
}

// TestRequest is a call the test panel asks about.
type TestRequest struct {
	Tool      string         `json:"tool" example:"api_invoke_endpoint"`
	Arguments map[string]any `json:"arguments,omitempty"`
	AsUser    string         `json:"as_user,omitempty" example:"jo@example.com"`
	AsPersona string         `json:"as_persona,omitempty" example:"marketing"`
	At        string         `json:"at,omitempty" example:"2026-11-13T15:40:00Z"`
	Result    any            `json:"result,omitempty"`
}

// testCall answers the test panel.
//
// @Summary      Test a call against a connection's handlers
// @Description  What every handler on the connection would make of a call, without the upstream being called or any count or allowance spent; a handler's own reads run. Answers the outcome (runs, held or denied), each matching handler in order with what it did, how long it took and why its code failed, not_applying (every other handler on the connection with why: off, person, operation or condition), the persona the person holds (person_known false for an address nobody has), a refusal's reason (protected_column when the statement uses a column a transform protects), the watches it would start, a hold's approvers and message, and, given a result, what the transforms would make of it. An administrator's only.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        connection  path  string       true  "Connection name"
// @Param        body        body  TestRequest  true  "The call"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/connections/{connection}/handlers/test [post]
func (h *Handler) testCall(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	if !c.Admin {
		httpjson.WriteError(w, http.StatusForbidden, "the test panel is an administrator's")
		return
	}
	if h.deps.Tester == nil {
		httpjson.WriteError(w, http.StatusBadRequest, "this deployment cannot test calls against handlers")
		return
	}
	var body TestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTestBytes)).Decode(&body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not a call: "+err.Error())
		return
	}
	out, err := h.deps.Tester.Test(r.Context(), callhandler.TestRequest{
		Connection: h.deps.Handlers.CallName(r.PathValue(pathConnection)), Tool: body.Tool, Arguments: body.Arguments,
		User: body.AsUser, Persona: body.AsPersona, At: body.At, Result: body.Result,
	})
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// OrderRequest is the order a connection's transforms run in.
type OrderRequest struct {
	IDs []string `json:"ids"`
}

// orderTransforms sets the order a connection's transforms run in.
//
// @Summary      Order a connection's transforms
// @Description  Sets the order the connection's transforms run in: ids, first to last, each of the ones the connection has now. A transform has one order: on a transform that works on several connections it counts for all of them. Answers the connection's handlers as GET /portal/connections/{connection}/handlers does. An administrator's only.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        connection  path  string        true  "Connection name"
// @Param        body        body  OrderRequest  true  "The transforms' ids, first to last"
// @Success      200  {object}  ConnectionHandlerList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/connections/{connection}/handlers/order [put]
func (h *Handler) orderTransforms(w http.ResponseWriter, r *http.Request) {
	c, ok := h.caller(w, r)
	if !ok {
		return
	}
	var body OrderRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not an order: "+err.Error())
		return
	}
	if err := h.deps.Handlers.OrderTransforms(r.Context(), r.PathValue(pathConnection), body.IDs, c); err != nil {
		write(w, r, http.StatusOK, nil, err)
		return
	}
	h.writeConnection(w, r, c)
}
