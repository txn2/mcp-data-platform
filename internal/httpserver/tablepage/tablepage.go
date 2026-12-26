// Package tablepage is the pages of scratch tables: the list, one table with
// its first rows, and making, changing and removing one (#3430, #3432).
package tablepage

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/platform/tablefiles"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// Tables changes tables; tableregister.Registrar does.
type Tables interface {
	Check(ctx context.Context, caller tableregister.Caller, connection, name string) (tableregister.Target, error)
	Remake(ctx context.Context, caller tableregister.Caller, id string, src tableregister.Source, ch tableregister.Change) (*tableregister.Result, error)
	SetFollow(ctx context.Context, caller tableregister.Caller, id string, c tableregister.FollowChoice) error
	Remove(ctx context.Context, caller tableregister.Caller, id, source string) (left bool, err error)
}

// Config is what the pages read and act through.
type Config struct {
	Store  tablelist.Store
	Picker tablefiles.Picker
	Tables Tables
	// Caller is who asks, and Visible the connections their persona has.
	Caller  func(*portal.User) tableregister.Caller
	Visible func(ctx context.Context, c tableregister.Caller) (connections []string, all bool)
	// Files finds a file by its kind as somebody who may change it.
	Files map[string]tableregister.Subject
	// Objects reads the stored files of a kind.
	Objects map[string]tableregister.ObjectReader
	// Connections are those the caller has, each with why it holds no tables.
	Connections func(*http.Request, tableregister.Caller) []Connection
	Query       Query
}

type api struct{ Config }

// Mount registers the routes, each behind wrap, the sign-in of the portal.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	a := &api{cfg}
	mux.Handle("GET /api/v1/tables/list", wrap(http.HandlerFunc(a.list)))
	mux.Handle("GET /api/v1/tables/connections", wrap(http.HandlerFunc(a.connections)))
	mux.Handle("GET /api/v1/tables/name-available", wrap(http.HandlerFunc(a.nameAvailable)))
	mux.Handle("GET /api/v1/tables/files", wrap(http.HandlerFunc(a.files)))
	mux.Handle("GET /api/v1/tables/files/{kind}/{id}/preview", wrap(http.HandlerFunc(a.preview)))
	mux.Handle("GET /api/v1/tables/{regID}/detail", wrap(http.HandlerFunc(a.detail)))
	mux.Handle("GET /api/v1/tables/{regID}/rows", wrap(http.HandlerFunc(a.rows)))
	mux.Handle("POST /api/v1/tables/{regID}/update", wrap(http.HandlerFunc(a.update)))
	mux.Handle("PATCH /api/v1/tables/{regID}", wrap(http.HandlerFunc(a.change)))
	mux.Handle("DELETE /api/v1/tables/{regID}", wrap(http.HandlerFunc(a.remove)))
}

// notFound is the answer for a table that is not there and for one on a
// connection the caller does not have.
const notFound = "Table not found. It may have been removed, or you do not have access to its connection."

func (a *api) viewer(w http.ResponseWriter, r *http.Request) (v tablelist.Viewer, ok bool) {
	user := portal.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "Sign in to continue.")
		return v, false
	}
	v.Caller = a.Caller(user)
	v.Connections, v.Everything = a.Visible(r.Context(), v.Caller)
	v.OpensAutomations = portalperm.Admits(r.Context(), http.MethodGet, "/api/v1/portal/scripts/list")
	v.OpensPrompts = portalperm.Admits(r.Context(), http.MethodGet, "/api/v1/portal/prompts/list")
	return v, true
}

func failed(w http.ResponseWriter, doing string, err error) {
	var refused *listquery.RefusedError
	switch {
	case errors.As(err, &refused):
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
	case errors.Is(err, tablelist.ErrNoTable):
		httpjson.WriteError(w, http.StatusNotFound, notFound)
	default:
		slog.Warn(doing+" failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "Something went wrong. Try again.")
	}
}

// list handles GET /api/v1/tables/list.
//
// @Summary      List scratch tables with filters and counts
// @Description  The tables on the connections the caller has, a page at a time (#3430). Each says what it shows: ok (the newest version of its file), live (a webhook's), pinned, older, stuck (could not be updated), making, updating, failed (could not be made) or file_gone. source.may_open is whether the caller may open the file or the webhook it was made from. The search looks at the name of the table, its file and who made it.
// @Tags         Tables
// @Produce      json
// @Param        q             query  string    false  "Words to find"
// @Param        f.state       query  []string  false  "ok, live, pinned, older, stuck, making, updating, failed or file_gone"  collectionFormat(multi)
// @Param        f.from        query  []string  false  "resource, asset or webhook"  collectionFormat(multi)
// @Param        f.connection  query  []string  false  "Names of connections"  collectionFormat(multi)
// @Param        f.made_by     query  []string  false  "Addresses of the people who made them"  collectionFormat(multi)
// @Param        sort          query  string    false  "name, file, state, connection, columns, made_by or made; a leading minus turns it around. Without it, the newest first, or the best match while searching"
// @Param        page          query  int       false  "Page, from 1"
// @Param        per_page      query  int       false  "Tables a page, at most 200 (default 50)"
// @Success      200  {object}  tablelist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	v, ok := a.viewer(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, a.Store.List(v).Fields())
	var page *tablelist.Page
	if err == nil {
		page, err = a.Store.Read(r.Context(), v, req)
	}
	if err == nil {
		sources := make([]*tablelist.Source, len(page.Items))
		for i := range page.Items {
			sources[i] = &page.Items[i].Source
		}
		err = a.Picker.MarkOpen(r.Context(), v.Caller, sources)
	}
	if err != nil {
		failed(w, "listing scratch tables", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

// detail handles GET /api/v1/tables/{regID}/detail.
//
// @Summary      Get the page of a scratch table
// @Description  A table with its columns, its file, a query to start from, what uses it and its place in the list the same parameters give at /tables/list (#3432). used_by holds automations, with their schedules in words, and prompts whose text names the table; hidden_automations and hidden_prompts are the numbers of those the caller cannot open, and hidden is their sum.
// @Tags         Tables
// @Produce      json
// @Param        regID  path  string  true  "Table ID"
// @Success      200  {object}  tablelist.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/{regID}/detail [get]
func (a *api) detail(w http.ResponseWriter, r *http.Request) {
	if v, ok := a.viewer(w, r); ok {
		a.answer(w, r, v)
	}
}

// answer is a table as it is now: what opening its page and every change of it
// answers.
func (a *api) answer(w http.ResponseWriter, r *http.Request, v tablelist.Viewer) {
	req, err := listquery.Read(r, a.Store.List(v).Fields())
	var d *tablelist.Detail
	if err == nil {
		d, err = a.Store.Detail(r.Context(), v, r.PathValue("regID"), req)
	}
	if err == nil {
		err = a.Picker.MarkOpen(r.Context(), v.Caller, []*tablelist.Source{&d.Source})
	}
	if err != nil {
		failed(w, "reading a scratch table", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, d)
}
