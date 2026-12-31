// Package loghttp serves the logbooks (#3712), what is recorded in them and against
// a budget (#3713), the reports over them and over work items (#3714, #3739), and
// the reports people saved: to everyone with a session, and their definitions to
// administrators.
package loghttp

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/attributehttp"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// API serves the routes.
type API struct {
	Entries *worklog.Service
	Reports *logreport.Service
	// Saved is the reports kept under a name.
	Saved *savedreport.Service
	// Actor is the signed-in caller, false when there is none.
	Actor func(r *http.Request) (project.Actor, bool)
	// Author is the administrator an admin route runs for.
	Author func(r *http.Request) string
}

const (
	portal  = "/api/v1/portal/"
	admin   = "/api/v1/admin/logs"
	entries = portal + "log-entries"
	report  = portal + "log-report"
	saved   = portal + "reports"
	// maxBody is the largest body read: the most entries sent at once, each with
	// the longest note.
	maxBody = 1 << 20
)

// asked is a route's work for a known caller: its answer, written as JSON.
type asked func(r *http.Request, who project.Actor) (any, error)

// Register mounts the routes behind wrap, and the ones that define logbooks behind
// adminWrap, nil on a deployment without the admin API.
func (a *API) Register(mux *http.ServeMux, wrap, adminWrap func(http.Handler) http.Handler) {
	route := func(pattern string, h asked) { mux.Handle(pattern, wrap(a.signedIn(h))) }
	route("GET "+portal+"logs", a.logs)
	route("GET "+portal+"projects/{id}/logs", a.inProject)
	route("PUT "+portal+"projects/{id}/logs/{log}", a.turn)
	route("GET "+closed, a.closing)
	route("PUT "+closed, a.close)
	route("DELETE "+closed, a.open)
	route("GET "+portal+"logged", a.logged)
	route("GET "+entries, a.list)
	route("POST "+entries, a.add)
	route("PATCH "+entries+"/{id}", a.change)
	route("DELETE "+entries+"/{id}", a.remove)
	route("GET "+entries+"/{id}/history", a.history)
	route("GET "+portal+"my-entries", a.mine)
	route("GET "+report, a.report)
	route("GET "+report+"/entries", a.behind)
	mux.Handle("GET "+report+".csv", wrap(http.HandlerFunc(a.file)))
	route("GET "+saved, a.savedList)
	route("POST "+saved, a.saveReport)
	route("PATCH "+saved+"/{id}", a.changeReport)
	route("DELETE "+saved+"/{id}", a.removeReport)
	if adminWrap == nil {
		return
	}
	manage := func(pattern string, h asked) { mux.Handle(pattern, adminWrap(a.administrator(h))) }
	manage("GET "+admin, a.settings)
	manage("POST "+admin, a.create)
	manage("PUT "+admin+"/{log}", a.save)
	manage("DELETE "+admin+"/{log}", a.delete)
}

// created is an answer to a request that made something.
type created struct{ body any }

// caller is the signed-in caller, or an answer of 401.
func (a *API) caller(w http.ResponseWriter, r *http.Request) (project.Actor, bool) {
	who, ok := a.Actor(r)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
	}
	return who, ok
}

func (a *API) signedIn(h asked) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if who, ok := a.caller(w, r); ok {
			answer(w, r, h, who)
		}
	})
}

// administrator runs h for the administrator the admin API let in.
func (a *API) administrator(h asked) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := project.Actor{Admin: true}
		if a.Author != nil {
			who.Email = a.Author(r)
		}
		answer(w, r.WithContext(configlog.WithAuthor(r.Context(), who.Email)), h, who)
	})
}

// errBody is a body a route does not read.
var errBody = &worklog.RefusedError{Msg: "the body is not the JSON this route reads", Entry: -1}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody)).Decode(v); err != nil {
		return errBody
	}
	return nil
}

func answer(w http.ResponseWriter, r *http.Request, h asked, who project.Actor) {
	v, err := h(r, who)
	if err != nil {
		fail(w, r, err)
		return
	}
	if made, ok := v.(created); ok {
		httpjson.WriteJSON(w, http.StatusCreated, made.body)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, v)
}

// Refusal is the answer to a request the rules refuse, with what it is about.
type Refusal struct {
	httpjson.ProblemDetail
	// Entry is which of the entries sent it is about, the first being 0, and
	// Field the field of the logbook, or currency where one has to be chosen.
	Entry *int   `json:"entry,omitempty" example:"0"`
	Field string `json:"field,omitempty" example:"hours"`
	// Currencies is the ones to choose from.
	Currencies []string `json:"currencies,omitempty" example:"USD,EUR"`
	// Missing is which choice of a report names something that is not there, or
	// that the caller does not read: log, show, rows, columns or project.
	Missing string `json:"missing,omitempty" enums:"log,show,rows,columns,project" example:"rows"`
}

func refuse(w http.ResponseWriter, status int, msg string, about Refusal) {
	about.ProblemDetail = httpjson.Problem(status, msg)
	httpjson.WriteProblem(w, status, about)
}

// fail answers an error. What a caller does not open and what does not exist
// answer alike.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	if basedon.Write(w, err) || refusedEntry(w, err) || refusedLog(w, err) || refusedSaved(w, err) {
		return
	}
	switch {
	case errors.Is(err, worklog.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "no such project, epic, work item or entry")
	case errors.Is(err, logdef.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "there is no logbook by that name")
	case errors.Is(err, worklog.ErrNotAllowed), errors.Is(err, attribute.ErrNotAllowed):
		httpjson.WriteError(w, http.StatusForbidden, err.Error())
	default:
		reqlog.Failed(r, "log request failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the logbooks could not be read or changed")
	}
}

// refusedEntry answers a refusal of an entry or of a report.
func refusedEntry(w http.ResponseWriter, err error) bool {
	var no *worklog.RefusedError
	var counted *worklog.RecountedError
	var unread *logreport.RefusedError
	switch {
	case errors.As(err, &counted):
		httpjson.WriteJSON(w, http.StatusConflict, Recounted{Detail: counted.Error(), Entries: counted.Entries})
	case errors.As(err, &no):
		about := Refusal{Field: no.Field}
		if no.Entry >= 0 {
			about.Entry = &no.Entry
		}
		refuse(w, http.StatusBadRequest, no.Msg, about)
	case errors.As(err, &unread) && unread.Missing:
		refuse(w, http.StatusNotFound, unread.Msg, Refusal{Missing: unread.Part})
	case errors.As(err, &unread) && len(unread.Currencies) > 0:
		refuse(w, http.StatusBadRequest, unread.Msg, Refusal{Field: "currency", Currencies: unread.Currencies})
	case errors.As(err, &unread):
		httpjson.WriteError(w, http.StatusBadRequest, unread.Msg)
	default:
		return false
	}
	return true
}

// refusedLog answers a refusal of a logbook's definition.
func refusedLog(w http.ResponseWriter, err error) bool {
	var no *logdef.RefusedError
	var of *attribute.RefusedError
	var alike *attribute.AlikeError
	switch {
	case errors.As(err, &alike):
		httpjson.WriteJSON(w, http.StatusConflict, attributehttp.AlikeAnswer{Detail: alike.Error(), Names: alike.Names})
	case errors.As(err, &no) && no.Conflict:
		httpjson.WriteError(w, http.StatusConflict, no.Msg)
	case errors.As(err, &no):
		httpjson.WriteError(w, http.StatusBadRequest, no.Msg)
	case errors.As(err, &of):
		httpjson.WriteError(w, http.StatusBadRequest, of.Msg)
	default:
		return false
	}
	return true
}
