// Package autoact turns an automation on and off from the portal and carries
// out one action on many automations, runs or handlers (#3399 to #3403,
// #3405), each through the route that acts on one of them.
package autoact

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const base = "/api/v1/portal"

// Deps is what the routes need.
type Deps struct {
	// Edit applies mutate to the automation in the path for its owner or an
	// administrator, writing any refusal itself.
	Edit func(w http.ResponseWriter, r *http.Request, mutate func(*script.Script)) (*script.Script, bool)
	// Routes serves the routes that act on one item.
	Routes http.Handler
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("POST /api/v1/portal/scripts/{id}/enable", wrap(http.HandlerFunc(a.enable)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/disable", wrap(http.HandlerFunc(a.disable)))
	mux.Handle("POST /api/v1/portal/scripts/bulk", wrap(http.HandlerFunc(a.scripts)))
	mux.Handle("POST /api/v1/portal/scripts/runs/bulk", wrap(http.HandlerFunc(a.runs)))
	mux.Handle("POST /api/v1/portal/handlers/bulk", wrap(http.HandlerFunc(a.handlers)))
}

// Switched is an automation turned on or off.
type Switched struct {
	Enabled bool `json:"enabled"`
	// Version is the automation's version now, for If-Match of the next save.
	Version int `json:"version" example:"9"`
	// Message says what that means.
	Message string `json:"message" example:"The automation is turned off. It does not start, and its endpoints and forms do not respond, until it is turned on again."`
}

// enable turns an automation on.
//
// @Summary      Turn an automation on
// @Description  Turns an automation on again: what starts it starts it again. Restricted to its owner and administrators. The opposite is POST .../disable.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Automation id"
// @Success      200  {object}  Switched
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/enable [post]
func (a *api) enable(w http.ResponseWriter, r *http.Request) {
	a.set(w, r, true, "The automation is turned on.")
}

// disable turns an automation off.
//
// @Summary      Turn an automation off
// @Description  Turns an automation off: nothing starts it, and its endpoints and forms do not answer. Its schedules, handlers and history stay. Rules and checks of tool calls that use it go on. Restricted to its owner and administrators.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Automation id"
// @Success      200  {object}  Switched
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/disable [post]
func (a *api) disable(w http.ResponseWriter, r *http.Request) {
	a.set(w, r, false, "The automation is turned off. It does not start, and its endpoints and forms do not respond, until it is turned on again.")
}

func (a *api) set(w http.ResponseWriter, r *http.Request, on bool, said string) {
	if sc, ok := a.Edit(w, r, func(sc *script.Script) { sc.Enabled = on }); ok {
		httpjson.WriteJSON(w, http.StatusOK, Switched{Enabled: sc.Enabled, Version: sc.Version, Message: said})
	}
}

// scripts acts on several automations.
//
// @Summary      Change several automations
// @Description  One action on up to 500 automations by id: enable, disable, add_to_project and remove_from_project (args.project, the project's id), or delete. Each is allowed or refused as its own route does; one refused is left as it was, with the reason. To pause or resume schedules, send their ids to POST /portal/handlers/bulk.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "Which, and the action"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/bulk [post]
func (a *api) scripts(w http.ResponseWriter, r *http.Request) {
	at := func(method, end string) bulkroute.Action {
		return func(id string, _ json.RawMessage) (bulkroute.Call, error) {
			return bulkroute.Call{Method: method, Path: base + "/scripts/" + url.PathEscape(id) + end}, nil
		}
	}
	bulkroute.Handler(a.Routes, map[string]bulkroute.Action{
		"enable":              at(http.MethodPost, "/enable"),
		"disable":             at(http.MethodPost, "/disable"),
		"delete":              at(http.MethodDelete, ""),
		"add_to_project":      link(http.MethodPost),
		"remove_from_project": link(http.MethodDelete),
	})(w, r)
}

// link is the call that puts one automation into a project or takes it out.
func link(method string) bulkroute.Action {
	return func(id string, args json.RawMessage) (bulkroute.Call, error) {
		var in struct {
			Project string `json:"project"`
		}
		if err := json.Unmarshal(args, &in); err != nil || in.Project == "" {
			return bulkroute.Call{}, errors.New("choose a project: args.project is its id")
		}
		return bulkroute.Call{
			Method: method, Path: base + "/projects/" + url.PathEscape(in.Project) + "/links", Body: map[string]string{"kind": "automation", "item": id},
		}, nil
	}
}

// runs acts on several runs.
//
// @Summary      Mark several failed runs as looked at
// @Description  Marks up to 500 failed runs as looked at with one note (action looked, args.note, needed, at most 2,000 characters). Each is allowed or refused as PUT .../runs/{runID}/looked does: the automation's owner and administrators mark a run.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "Which, and the note"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/runs/bulk [post]
func (a *api) runs(w http.ResponseWriter, r *http.Request) {
	bulkroute.Handler(a.Routes, map[string]bulkroute.Action{
		"looked": func(id string, args json.RawMessage) (bulkroute.Call, error) {
			return bulkroute.Call{Method: http.MethodPut, Path: base + "/scripts/runs/" + url.PathEscape(id) + "/looked", Body: args}, nil
		},
	})(w, r)
}

// handlers acts on several handlers.
//
// @Summary      Turn several handlers on or off
// @Description  Turns up to 500 handlers (schedules, forms, endpoints, webhooks, data events, project events, policies, transforms, watches) on or off by id: action enable or disable. Each is allowed or refused as its own route does.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "Which, and the action"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/handlers/bulk [post]
func (a *api) handlers(w http.ResponseWriter, r *http.Request) {
	turn := func(end string) bulkroute.Action {
		return func(id string, _ json.RawMessage) (bulkroute.Call, error) {
			return bulkroute.Call{Method: http.MethodPost, Path: base + "/handlers/" + url.PathEscape(id) + end}, nil
		}
	}
	bulkroute.Handler(a.Routes, map[string]bulkroute.Action{"enable": turn("/enable"), "disable": turn("/disable")})(w, r)
}
