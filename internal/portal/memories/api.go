package memories

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	base    = "/api/v1/portal/memory/records"
	idParam = "id"
	maxBody = 128 << 10
)

type api struct{ *Store }

// Mount returns the hook that registers the routes on the portal's mux.
func Mount(s *Store) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, _ *access.Checker) {
		a := &api{s}
		mux.HandleFunc("GET "+base+"/list", a.list)
		mux.HandleFunc("GET "+base+"/{id}", a.one)
		mux.HandleFunc("PUT "+base+"/{id}", a.correct)
		mux.HandleFunc("DELETE "+base+"/{id}", a.remove)
		mux.HandleFunc("POST "+base+"/{id}/forget", a.forget)
		mux.HandleFunc("POST "+base+"/{id}/remember", a.remember)
		mux.HandleFunc("POST "+base+"/{id}/still-right", a.stillRight)
		mux.HandleFunc("POST "+base+"/bulk", a.bulk)
	}
}

func caller(w http.ResponseWriter, r *http.Request) (string, bool) {
	user := access.GetUser(r.Context())
	if user == nil || user.Email == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	return user.Email, true
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	unlisted, badList := errors.AsType[*listquery.RefusedError](err)
	refused, bad := errors.AsType[*RefusedError](err)
	conflict, stays := errors.AsType[*ConflictError](err)
	switch {
	case basedon.Write(w, err):
	case badList:
		httpjson.WriteError(w, http.StatusBadRequest, unlisted.Msg)
	case bad:
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
	case stays:
		httpjson.WriteError(w, http.StatusConflict, conflict.Msg)
	case errors.Is(err, ErrNotThere):
		httpjson.WriteError(w, http.StatusNotFound, "This memory was deleted or you do not have access to it.")
	case errors.Is(err, context.Canceled):
	default:
		reqlog.FailedAt(r, "a request for memories failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "Something went wrong. No changes were made.")
	}
}

// list handles GET /api/v1/portal/memory/records/list.
//
// @Summary      List what the assistant remembers
// @Description  The caller's own memories (#3341), the newest first: in use, doubtful because a table changed, replaced by a newer one, and forgotten. q looks in the text and in the names of the tables.
// @Tags         Memory
// @Produce      json
// @Param        q         query  string    false  "Words to find, at most 200 characters"
// @Param        f.status  query  []string  false  "out_of_date, in_use, replaced or forgotten"  collectionFormat(multi)
// @Param        f.kind    query  []string  false  "personal_preference, episodic_event, business_knowledge, operational_rule or schema_entity"  collectionFormat(multi)
// @Param        f.table   query  []string  false  "References of tables"  collectionFormat(multi)
// @Param        f.since   query  []string  false  "1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        sort      query  string    false  "name, status, kind, since or table; a leading minus turns it around"
// @Param        page      query  int       false  "Page, from 1"
// @Param        per_page  query  int       false  "Memories a page, at most 200 (default 50)"
// @Param        tz        query  string    false  "The time zone days are in"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	who, ok := caller(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, listed.Fields())
	if err == nil {
		var page *Page
		if page, err = a.List(r.Context(), who, req); err == nil {
			httpjson.WriteJSON(w, http.StatusOK, page)
			return
		}
	}
	refuse(w, r, err)
}

type itemView struct {
	*Item
	Undo *undo.Ticket `json:"undo,omitempty"`
}

func (a *api) answer(w http.ResponseWriter, r *http.Request, who string, done *records.Changed, err error) {
	view := itemView{}
	if err == nil {
		view.Item, err = a.One(r.Context(), who, r.PathValue(idParam))
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	if done != nil {
		view.Undo = done.Undo
	}
	httpjson.WriteJSON(w, http.StatusOK, view)
}

// one handles GET /api/v1/portal/memory/records/{id}.
//
// @Summary      Get a memory
// @Description  One of the caller's own memories (#3341): the whole text, why it may be out of date, which newer one replaced it, where its insight stands, who can read it, which administrator changed it last (#3703), when a forgotten one is deleted, and what can be done with it now.
// @Tags         Memory
// @Produce      json
// @Param        id  path  string  true  "Memory id"
// @Success      200  {object}  itemView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/{id} [get]
func (a *api) one(w http.ResponseWriter, r *http.Request) {
	if who, ok := caller(w, r); ok {
		a.answer(w, r, who, nil, nil)
	}
}

// correct handles PUT /api/v1/portal/memory/records/{id}.
//
// @Summary      Correct a memory
// @Description  Changes the text or the kind of one of the caller's own memories (#3341), after which the assistant uses it as it is now. The text has 10 to 4,000 characters, and the kind is a preference, an event or the one it has. One that is also an insight is corrected there. If-Match takes the version, and undo takes the change back.
// @Tags         Memory
// @Accept       json
// @Produce      json
// @Param        id        path    string      true   "Memory id"
// @Param        If-Match  header  string      false  "The version the change began from"
// @Param        body      body    Correction  true   "What to remember"
// @Success      200  {object}  itemView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/{id} [put]
func (a *api) correct(w http.ResponseWriter, r *http.Request) {
	who, ok := caller(w, r)
	if !ok {
		return
	}
	var in Correction
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with text and kind")
		return
	}
	done, err := a.Correct(r.Context(), who, r.PathValue(idParam), in)
	a.answer(w, r, who, done, err)
}

// stillRight handles POST /api/v1/portal/memory/records/{id}/still-right.
//
// @Summary      Say that a memory is still right
// @Description  The assistant uses a doubtful memory again, and it is not marked again for the tables it is about (#3341).
// @Tags         Memory
// @Produce      json
// @Param        id  path  string  true  "Memory id"
// @Success      200  {object}  itemView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/{id}/still-right [post]
func (a *api) stillRight(w http.ResponseWriter, r *http.Request) {
	if who, ok := caller(w, r); ok {
		done, err := a.StillRight(r.Context(), who, r.PathValue(idParam))
		a.answer(w, r, who, done, err)
	}
}

// remember handles POST /api/v1/portal/memory/records/{id}/remember.
//
// @Summary      Remember a memory again
// @Description  Brings back a forgotten memory (#3341). An insight that waited for a review goes back to it.
// @Tags         Memory
// @Produce      json
// @Param        id  path  string  true  "Memory id"
// @Success      200  {object}  itemView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/{id}/remember [post]
func (a *api) remember(w http.ResponseWriter, r *http.Request) {
	if who, ok := caller(w, r); ok {
		done, err := a.Remember(r.Context(), who, r.PathValue(idParam))
		a.answer(w, r, who, done, err)
	}
}

// forget handles POST /api/v1/portal/memory/records/{id}/forget.
//
// @Summary      Forget a memory
// @Description  The assistant stops using a memory of the caller, which can be brought back until it is deleted by itself (#3341). An insight that waits leaves the review, and others no longer find one that was applied; what was written into pages and tables stays.
// @Tags         Memory
// @Produce      json
// @Param        id  path  string  true  "Memory id"
// @Success      200  {object}  itemView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/{id}/forget [post]
func (a *api) forget(w http.ResponseWriter, r *http.Request) {
	who, ok := caller(w, r)
	if !ok {
		return
	}
	done, err := a.Forget(r.Context(), who, []string{r.PathValue(idParam)})
	if err == nil && len(done.Skipped) > 0 {
		if err = ErrNotThere; done.Skipped[0].Reason != bulkroute.ReasonHidden {
			err = &ConflictError{done.Skipped[0].Reason}
		}
	}
	a.answer(w, r, who, done, err)
}

// remove handles DELETE /api/v1/portal/memory/records/{id}.
//
// @Summary      Delete a memory permanently
// @Description  Deletes a memory of the caller that is forgotten or replaced, with its text and the insight it is (#3341). It cannot be undone. What was written into pages and tables stays.
// @Tags         Memory
// @Param        id        path    string  true   "Memory id"
// @Param        If-Match  header  string  false  "The version that was read"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/{id} [delete]
func (a *api) remove(w http.ResponseWriter, r *http.Request) {
	who, ok := caller(w, r)
	if !ok {
		return
	}
	if err := a.Delete(r.Context(), who, r.PathValue(idParam)); err != nil {
		refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type bulkRequest struct {
	Action string   `json:"action" enums:"forget" example:"forget" validate:"required"`
	IDs    []string `json:"ids" validate:"required"`
}

type bulkView struct {
	bulkroute.Result
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// bulk handles POST /api/v1/portal/memory/records/bulk.
//
// @Summary      Forget several memories
// @Description  Forgets up to 500 memories of the caller at once (#3341). One that was not in use is skipped, with why. undo takes all of it back.
// @Tags         Memory
// @Accept       json
// @Produce      json
// @Param        body  body  bulkRequest  true  "Action and ids"
// @Success      200  {object}  bulkView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/bulk [post]
func (a *api) bulk(w http.ResponseWriter, r *http.Request) {
	who, ok := caller(w, r)
	if !ok {
		return
	}
	var in bulkRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with action and ids")
		return
	}
	ids := records.Distinct(in.IDs)
	if in.Action != "forget" || len(ids) == 0 || len(ids) > bulkroute.MaxItems {
		httpjson.WriteError(w, http.StatusBadRequest, "action must be forget, and ids name from 1 to 500 memories")
		return
	}
	done, err := a.Forget(r.Context(), who, ids)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, bulkView{
		Action: in.Action, Requested: len(ids), Applied: done.Applied, Skipped: done.Skipped, Undo: done.Undo,
	})
}
