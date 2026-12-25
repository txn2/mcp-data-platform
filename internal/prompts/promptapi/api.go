// Package promptapi serves the pages of prompts (#3426 to #3429, #3451): the
// lists, one prompt with its versions, writing one, offering one to others, and
// what administrators do with several at once.
package promptapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	portal = "/api/v1/portal/prompts"
	admin  = "/api/v1/admin/prompts"

	// maxBody bounds a prompt as JSON: its longest text in the longest encoding,
	// and everything beside it.
	maxBody = 2 << 20

	pathID      = "id"
	pathVersion = "version"
)

// API serves the routes.
type API struct {
	Lists *promptlist.Store
	Edits *promptedit.Service
	// Caller is who asks on the portal's routes, and Admin on the
	// administration's; false when nobody is signed in.
	Caller, Admin func(r *http.Request) (promptedit.Actor, bool)
	// PersonaName is what people call a persona.
	PersonaName func(name string) string
	// Routes serves the single routes a bulk action goes through.
	Routes http.Handler
}

// Mount registers the routes, those of the administration behind adminWrap.
func (a *API) Mount(mux *http.ServeMux, wrap, adminWrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+portal+"/list", wrap(as(a.Caller, a.list)))
	mux.Handle("GET "+portal+"/name-available", wrap(as(a.Caller, a.nameAvailable)))
	mux.Handle("GET "+portal+"/{id}/detail", wrap(as(a.Caller, a.detail)))
	mux.Handle("GET "+portal+"/{id}/history", wrap(as(a.Caller, a.history)))
	mux.Handle("GET "+portal+"/{id}/history/{version}", wrap(as(a.Caller, a.version)))
	mux.Handle("POST "+portal+"/create", wrap(as(a.Caller, a.create)))
	mux.Handle("PATCH "+portal+"/{id}", wrap(as(a.Caller, a.save)))
	mux.Handle("POST "+portal+"/{id}/history/{version}/use", wrap(as(a.Caller, a.useAgain)))
	mux.Handle("POST "+portal+"/{id}/offer", wrap(as(a.Caller, a.offer)))
	mux.Handle("DELETE "+portal+"/{id}/offer", wrap(as(a.Caller, a.takeBack)))
	mux.Handle("POST "+portal+"/bulk", wrap(as(a.Caller, a.bulk)))
	if adminWrap == nil {
		return // the administration is off
	}
	mux.Handle("GET "+admin+"/list", adminWrap(as(a.Admin, a.adminList)))
	mux.Handle("GET "+admin+"/name-available", adminWrap(as(a.Admin, a.adminNameAvailable)))
	mux.Handle("GET "+admin+"/{id}/detail", adminWrap(as(a.Admin, a.adminDetail)))
	mux.Handle("POST "+admin+"/create", adminWrap(as(a.Admin, a.adminCreate)))
	mux.Handle("PATCH "+admin+"/{id}", adminWrap(as(a.Admin, a.adminSave)))
	mux.Handle("POST "+admin+"/{id}/decide", adminWrap(as(a.Admin, a.decide)))
	mux.Handle("POST "+admin+"/bulk", adminWrap(as(a.Admin, a.adminBulk)))
}

type handler func(w http.ResponseWriter, r *http.Request, who promptedit.Actor)

func as(caller func(r *http.Request) (promptedit.Actor, bool), fn handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, ok := caller(r)
		if !ok {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		fn(w, r, who)
	})
}

func (a *API) viewer(who promptedit.Actor) promptlist.Viewer {
	return promptlist.Viewer{UserID: who.UserID, Email: who.Email, Persona: who.Persona, Everything: who.Admin, PersonaName: a.PersonaName}
}

// refusal is an answer that names the field it is about.
type refusal struct {
	httpjson.ProblemDetail
	Field string `json:"field,omitempty" example:"name"`
}

// Decided is the answer to somebody who decides a request second.
type Decided struct {
	basedon.Conflict
	Approved bool `json:"approved"`
}

// CodeDecided names a request that somebody else answered first.
const CodeDecided = "already-decided"

// fail answers err: a refusal in its own words, and anything else as what was
// not done, with the cause in the log.
func fail(w http.ResponseWriter, r *http.Request, err error, failure string) {
	if basedon.Write(w, err) {
		return
	}
	if list, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, list.Msg)
		return
	}
	if e, ok := errors.AsType[*promptedit.RefusedError](err); ok {
		httpjson.WriteProblem(w, e.Status, refusal{ProblemDetail: httpjson.Problem(e.Status, e.Msg), Field: e.Field})
		return
	}
	if e, ok := errors.AsType[*promptedit.DecidedError](err); ok {
		out := Decided{ProblemDetail: httpjson.Problem(http.StatusConflict, e.Error()), ChangedBy: e.By, Approved: e.Approved}
		if out.Type = httpjson.ProblemTypePrefix + CodeDecided; !e.At.IsZero() {
			out.ChangedAt = &e.At
		}
		httpjson.WriteProblem(w, http.StatusConflict, out)
		return
	}
	reqlog.Failed(r, "prompts: "+failure, err)
	httpjson.WriteError(w, http.StatusInternalServerError, failure+" Try again.")
}

func read[T any](w http.ResponseWriter, r *http.Request) (in T, ok bool) {
	if err := httpjson.DecodeBody(w, r, &in, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return in, false
	}
	return in, true
}

func answer(w http.ResponseWriter, r *http.Request, v any, err error, failure string) {
	if err != nil {
		fail(w, r, err, failure)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, v)
}

// VisibleCounts is how many prompts of each collection the caller of r sees.
func (a *API) VisibleCounts(r *http.Request) (map[string]int, error) {
	who, ok := a.Caller(r)
	if !ok {
		return map[string]int{}, nil
	}
	rows, err := a.Lists.Rows(r.Context(), a.viewer(who), "")
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for i := range rows {
		out[rows[i].CollectionID]++
	}
	return out, nil
}

// one answers with the page of a prompt.
func (a *API) one(w http.ResponseWriter, r *http.Request, who promptedit.Actor, id string) {
	d, err := a.page(r.Context(), who, id)
	answer(w, r, d, err, failedPage)
}

func (a *API) page(ctx context.Context, who promptedit.Actor, id string) (*promptlist.Detail, error) {
	v := a.viewer(who)
	v.OpensAutomations = who.Admin || portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/scripts/list")
	d, err := a.Lists.Detail(ctx, v, id)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, promptedit.ErrNotFound
	}
	if d.Request != nil && d.Request.Kind != promptlist.AskText {
		scope := "global"
		if d.Request.Kind == promptlist.AskPersonas {
			scope = "persona"
		}
		if d.BlockedFiles, err = a.Edits.Blocked(ctx, d.ID, scope, d.Request.Personas); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func versionOf(r *http.Request) int {
	n, err := strconv.Atoi(r.PathValue(pathVersion))
	if err != nil || n < 1 {
		return -1
	}
	return n
}

// Bulk is a change to several prompts.
type Bulk struct {
	Action string   `json:"action" enums:"owner,people,collection,off,on,outdated,replace,again,approve,delete,project" example:"collection" validate:"required"`
	IDs    []string `json:"ids" validate:"required"`
	Args   BulkArgs `json:"args"`
}

// BulkArgs are what an action needs.
type BulkArgs struct {
	promptedit.Args
	// ProjectID is where they are added, for project.
	ProjectID string `json:"project_id,omitempty"`
}

// toProject links each prompt to a project through the project's own route, so
// the project says who may do it.
func (a *API) toProject(w http.ResponseWriter, r *http.Request, in Bulk) {
	if in.Args.ProjectID == "" || len(in.IDs) == 0 || len(in.IDs) > bulkroute.MaxItems {
		httpjson.WriteError(w, http.StatusBadRequest, "Name a project and from 1 to 500 prompts.")
		return
	}
	calls := make([]bulkroute.Call, len(in.IDs))
	for i, id := range in.IDs {
		calls[i] = bulkroute.Call{
			Method: http.MethodPost, Path: "/api/v1/portal/projects/" + url.PathEscape(in.Args.ProjectID) + "/links",
			Body: map[string]string{"kind": "prompt", "item": id},
		}
	}
	out := promptedit.Changed{Action: in.Action, Requested: len(in.IDs), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	for i, reason := range bulkroute.Run(r, a.Routes, calls) {
		if reason == "" {
			out.Applied = append(out.Applied, in.IDs[i])
			continue
		}
		out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: in.IDs[i], Reason: reason})
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
