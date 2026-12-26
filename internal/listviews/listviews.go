// Package listviews keeps a person's own views of the portal's lists (#3584):
// a search, filters, an order and columns under a name. A view belongs to who
// made it and nobody else reads it.
package listviews

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	path = "/api/v1/portal/list-views"

	maxName  = 80
	maxLook  = 8 << 10
	maxBody  = 16 << 10
	maxViews = 50

	uniqueViolation = "23505"
)

// listName is a list as the portal names it, such as "assets" or
// "admin-events", or "catalog-data_product" for the definitions of one kind.
var listName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// View is one saved view.
type View struct {
	ID   string `json:"id" example:"5QYV0K3MZ1"`
	Name string `json:"name" example:"Drafts of my team"`
	// Look is what the page saved: its search, filters, order and columns.
	Look json.RawMessage `json:"look" swaggertype:"object"`
}

// Saved is a view as the page sends it. A change may leave out either part.
type Saved struct {
	List string          `json:"list,omitempty" example:"assets"`
	Name string          `json:"name,omitempty" example:"Drafts of my team"`
	Look json.RawMessage `json:"look,omitempty" swaggertype:"object"`
}

// Views is a person's views of one list, by name.
type Views struct {
	Views []View `json:"views"`
}

type api struct {
	db  *sql.DB
	who func(*http.Request) string
}

// Mount serves the views behind wrap. who names the caller, empty when nobody
// is signed in.
func Mount(mux *http.ServeMux, db *sql.DB, wrap func(http.Handler) http.Handler, who func(*http.Request) string) {
	a := &api{db: db, who: who}
	mux.Handle("GET "+path, wrap(a.signedIn(a.list)))
	mux.Handle("POST "+path, wrap(a.signedIn(a.create)))
	mux.Handle("PATCH "+path+"/{id}", wrap(a.signedIn(a.change)))
	mux.Handle("DELETE "+path+"/{id}", wrap(a.signedIn(a.remove)))
}

func (a *api) signedIn(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := strings.ToLower(a.who(r))
		if who == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r, who)
	})
}

// list handles GET /api/v1/portal/list-views.
//
// @Summary      List your saved views of a list
// @Description  Returns the views the caller saved for one list of the portal, by name. Nobody else sees them.
// @Tags         User
// @Produce      json
// @Param        list  query  string  true  "The list, such as assets"
// @Success      200  {object}  Views
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/list-views [get]
func (a *api) list(w http.ResponseWriter, r *http.Request, who string) {
	list := r.URL.Query().Get("list")
	if !listName.MatchString(list) {
		httpjson.WriteError(w, http.StatusBadRequest, "list names a list of the portal")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, name, look FROM list_views WHERE owner = $1 AND list = $2 ORDER BY lower(name)`, who, list)
	if err != nil {
		failed(w, r, "reading", err)
		return
	}
	defer func() { _ = rows.Close() }()
	out := Views{Views: []View{}}
	for rows.Next() {
		var v View
		if err := rows.Scan(&v.ID, &v.Name, &v.Look); err != nil {
			failed(w, r, "reading", err)
			return
		}
		out.Views = append(out.Views, v)
	}
	if err := rows.Err(); err != nil {
		failed(w, r, "reading", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// create handles POST /api/v1/portal/list-views.
//
// @Summary      Save a view of a list
// @Description  Keeps a search, filters, an order and columns under a name, for the caller alone. A name can be used once for each list, and a person has at most 50 views of one.
// @Tags         User
// @Accept       json
// @Produce      json
// @Param        body  body  Saved  true  "The view"
// @Success      201  {object}  View
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/list-views [post]
func (a *api) create(w http.ResponseWriter, r *http.Request, who string) {
	in, ok := read(w, r)
	if !ok {
		return
	}
	if !listName.MatchString(in.List) || in.Name == "" || in.Look == nil {
		httpjson.WriteError(w, http.StatusBadRequest, "a view needs list, name and look")
		return
	}
	v := View{ID: rand.Text(), Name: in.Name, Look: in.Look}
	res, err := a.db.ExecContext(r.Context(), `INSERT INTO list_views (id, owner, list, name, look)
		SELECT $1, $2, $3, $4, $5 WHERE (SELECT count(*) FROM list_views WHERE owner = $2 AND list = $3) < $6`,
		v.ID, who, in.List, v.Name, []byte(v.Look), maxViews)
	if a.refused(w, r, "saving", err) {
		return
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		httpjson.WriteError(w, http.StatusConflict, fmt.Sprintf("you have %d views of this list; delete one to save another", maxViews))
		return
	}
	httpjson.WriteJSON(w, http.StatusCreated, v)
}

// change handles PATCH /api/v1/portal/list-views/{id}.
//
// @Summary      Rename or replace a saved view
// @Description  Changes the name, the look or both of a view the caller saved.
// @Tags         User
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "The view"
// @Param        body  body  Saved   true  "What changes"
// @Success      200  {object}  View
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/list-views/{id} [patch]
func (a *api) change(w http.ResponseWriter, r *http.Request, who string) {
	in, ok := read(w, r)
	if !ok {
		return
	}
	var v View
	err := a.db.QueryRowContext(r.Context(), `UPDATE list_views SET name = COALESCE(NULLIF($3, ''), name), look = COALESCE($4::jsonb, look)
		WHERE id = $1 AND owner = $2 RETURNING id, name, look`,
		r.PathValue("id"), who, in.Name, sql.NullString{String: string(in.Look), Valid: in.Look != nil}).Scan(&v.ID, &v.Name, &v.Look)
	if a.refused(w, r, "changing", err) {
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, v)
}

// remove handles DELETE /api/v1/portal/list-views/{id}.
//
// @Summary      Delete a saved view
// @Description  Deletes a view the caller saved. The items of the list stay.
// @Tags         User
// @Produce      json
// @Param        id  path  string  true  "The view"
// @Success      200  {object}  httpjson.StatusResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/list-views/{id} [delete]
func (a *api) remove(w http.ResponseWriter, r *http.Request, who string) {
	var id string
	err := a.db.QueryRowContext(r.Context(), `DELETE FROM list_views WHERE id = $1 AND owner = $2 RETURNING id`, r.PathValue("id"), who).Scan(&id)
	if a.refused(w, r, "deleting", err) {
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, httpjson.StatusResponse{Status: "ok"})
}

func read(w http.ResponseWriter, r *http.Request) (Saved, bool) {
	var in Saved
	if err := httpjson.DecodeBody(w, r, &in, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return in, false
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > maxName {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("the name of a view has at most %d characters", maxName))
		return in, false
	}
	var look map[string]any
	if in.Look != nil && (len(in.Look) > maxLook || json.Unmarshal(in.Look, &look) != nil || look == nil) {
		httpjson.WriteError(w, http.StatusBadRequest, "look is an object of at most 8 KB")
		return in, false
	}
	return in, true
}

// refused answers what kept a statement from being carried out.
func (*api) refused(w http.ResponseWriter, r *http.Request, doing string, err error) bool {
	var pg *pq.Error
	switch {
	case err == nil:
		return false
	case errors.Is(err, sql.ErrNoRows):
		httpjson.WriteError(w, http.StatusNotFound, "you have no such view")
	case errors.As(err, &pg) && pg.Code == uniqueViolation:
		httpjson.WriteError(w, http.StatusConflict, "you already have a view by that name")
	default:
		failed(w, r, doing, err)
	}
	return true
}

func failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	reqlog.Failed(r, "list views: "+doing+" failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing+" your views failed; nothing was changed")
}
