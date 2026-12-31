// Package calllist serves the pages of the portal that list recorded calls and
// open one (#3313, #3314): a person's own under /api/v1/portal/calls, and
// everyone's for administrators under /api/v1/admin/calls. It reads the call
// catalog (internal/platform/callrecord), whose rules say what became of a
// call.
//
// Who may see what: a person's routes carry their user id in every statement,
// the numbers beside a filter included, and a call of somebody else answers as
// one that is not there. The administrators' routes stand behind their
// authentication and reach every call.
package calllist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Records is the call catalog as these pages read it.
type Records interface {
	callrecord.Store
	ByIDs(ctx context.Context, ids []string) ([]callrecord.Record, error)
}

// Titler names a session by what it was about.
type Titler func(ctx context.Context, sessionID string) (title string, err error)

// Deps is what the routes need.
type Deps struct {
	DB    *sql.DB
	Calls Records
	// Promoter publishes calls, nil for a deployment that has nowhere to.
	Promoter *callrecord.Promoter
	Session  Titler
	// Wrap is the portal's authentication, and Caller the id of who asks, ""
	// for nobody.
	Wrap   func(http.Handler) http.Handler
	Caller func(*http.Request) string
	// AdminWrap is the administrators' authentication, nil without their API.
	AdminWrap func(http.Handler) http.Handler
	// RetentionDays is how long a call that nothing came of is kept.
	RetentionDays int
	// ToolTitle is what a person reads for a tool.
	ToolTitle func(ctx context.Context, tool string) string
	// Describe is the operation of an API as its catalog describes it, for who
	// asks; everyones is a request to the administrators' route. False when it
	// is not described, or the caller may not use it.
	Describe func(r *http.Request, connection, operation string, everyones bool) (Asked, bool)
}

type api struct{ Deps }

// Mount serves the routes. Without a catalog of calls there are none.
func Mount(mux *http.ServeMux, d Deps) {
	if d.DB == nil || d.Calls == nil {
		return
	}
	a := &api{d}
	mux.Handle("GET /api/v1/portal/calls/list", d.Wrap(a.own(a.list)))
	mux.Handle("GET /api/v1/portal/calls/{id}/page", d.Wrap(a.own(a.page)))
	if d.AdminWrap != nil {
		mux.Handle("GET /api/v1/admin/calls/list", d.AdminWrap(everyones(a.list)))
		mux.Handle("GET /api/v1/admin/calls/{id}/page", d.AdminWrap(everyones(a.page)))
	}
	if d.Promoter == nil {
		return
	}
	mux.Handle("POST /api/v1/portal/calls/{id}/unpublish", d.Wrap(a.own(a.unpublish)))
	mux.Handle("POST /api/v1/portal/calls/{id}/put-back", d.Wrap(a.own(a.putBack)))
	if d.AdminWrap != nil {
		mux.Handle("POST /api/v1/admin/calls/{id}/unpublish", d.AdminWrap(everyones(a.unpublish)))
		mux.Handle("POST /api/v1/admin/calls/{id}/put-back", d.AdminWrap(everyones(a.putBack)))
	}
}

// scope is whose calls a request may see: one person's, or everyone's.
type scope struct {
	user string
	all  bool
}

type scoped func(http.ResponseWriter, *http.Request, scope)

func (a *api) own(next scoped) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := a.Caller(r)
		if user == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r, scope{user: user})
	})
}

func everyones(next scoped) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next(w, r, scope{all: true}) })
}

func (s scope) reach() sq.Sqlizer {
	if s.all {
		return sq.Expr("TRUE")
	}
	return sq.Eq{"r.user_id": s.user}
}

func (s scope) of(r *http.Request) callrecord.Scope {
	return callrecord.Scope{ID: r.PathValue("id"), UserID: s.user}
}

// Item is one call, and where it stands with the reviewers.
type Item struct {
	callrecord.Record
	// Review is waiting, published, declined, never for a kind the catalog
	// cannot list, or empty for a call nothing was made from.
	Review string `json:"review" example:"waiting" enums:"waiting,published,declined,never"`
}

// List is a page of calls.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// RetentionDays is after how many days a call that nothing came of is
	// deleted. One that something came of stays.
	RetentionDays int `json:"retention_days" example:"90"`
}

const personExpr = "COALESCE(NULLIF(r.user_email, ''), r.user_id)"

func (s scope) calls() listquery.SQL {
	from, words, who := callrecord.ListFrom, []string{"r.purpose", "r.statement", "r.method", "r.path", "r.operation_id"}, []listquery.Owner(nil)
	l := listquery.SQL{
		Interpreted: true,
		Reach:       s.reach(),
		Filters: map[string]listquery.Filter{
			"at":         {Time: "r.created_at"},
			"connection": {Column: "r.connection"},
			"result":     {Column: callrecord.ListOutcome},
			"review":     {Column: callrecord.ListReview},
			"kind":       {Column: "r.kind"},
			"session":    {Column: "r.session_id"},
			"tool":       {Column: "r.tool_name"},
		},
		Sorts: map[string]string{
			"at": "r.created_at", "connection": "r.connection", "result": callrecord.ListOutcome,
			"reuse": callrecord.ListReuse, "kind": "r.kind", "review": callrecord.ListReview,
		},
		Default: "r.created_at DESC", Tie: "r.event_id DESC",
	}
	if s.all {
		from += " LEFT JOIN users u ON u.email = lower(r.user_email)"
		words = append(words, "u.first_name", "u.last_name")
		who = []listquery.Owner{{Address: "r.user_email", Name: "r.user_id"}}
		l.Filters["person"] = listquery.Filter{Column: personExpr}
		// By the name that is shown, or the address of somebody without one.
		l.Sorts["person"] = "LOWER(COALESCE(NULLIF(TRIM(concat_ws(' ', u.first_name, u.last_name)), ''), " + personExpr + "))"
	}
	l.From = from
	l.Search = func(text string) sq.Sqlizer { return listquery.Owned(text, who, words...) }
	return l
}

// list answers a page of calls.
//
// @Summary      List recorded calls
// @Description  Queries and API requests, the newest first: the caller's own, or everyone's on the administrators' route. q searches what a call was for and what ran, and for administrators its person. Filters: f.at (1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05), f.connection, f.result (satisfied: a result was saved from it; ran; superseded: a later call of the session asked the same again; failed), f.review (waiting, published, declined, never, or empty for not yet), f.kind (sql, api, graphql), f.session, f.tool, and f.person for administrators. Sorts: at, connection, result, reuse, kind, review, and person, by the name shown, for administrators. The calls waiting for review, the most used first: f.review=waiting&sort=-reuse. retention_days is after how many days a call that nothing came of is deleted.
// @Tags         Calls
// @Produce      json
// @Param        q             query  string    false  "Words"
// @Param        f.at          query  []string  false  "When it ran"
// @Param        f.connection  query  []string  false  "Connection"
// @Param        f.result      query  []string  false  "satisfied, ran, superseded or failed"
// @Param        f.review      query  []string  false  "waiting, published, declined, never or empty"
// @Param        f.kind        query  []string  false  "sql, api or graphql"
// @Param        f.session     query  []string  false  "Session number"
// @Param        f.tool        query  []string  false  "Tool, such as trino_query"
// @Param        f.person      query  []string  false  "Administrators: an address, or an API key"
// @Param        sort          query  string    false  "at, connection, result, reuse, kind, review or person; a leading minus for the largest first"
// @Param        page          query  integer   false  "Page, from 1"
// @Param        per_page      query  integer   false  "Calls on a page (default 50, at most 200)"
// @Param        tz            query  string    false  "Time zone of the days, such as Europe/Berlin"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/calls/list [get]
// @Router       /admin/calls/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request, s scope) {
	l := s.calls()
	req, err := listquery.Read(r, l.Fields())
	out := List{RetentionDays: a.RetentionDays}
	if err == nil {
		g, ctx := errgroup.WithContext(r.Context())
		g.Go(func() (err error) { out.Counts, err = l.Count(ctx, a.DB, req); return err })
		g.Go(func() (err error) { out.Items, err = a.items(ctx, l, req); return err })
		err = g.Wait()
	}
	if err != nil {
		a.failed(w, r, "the calls could not be read", err)
		return
	}
	for i, v := range out.Filters["tool"] {
		out.Filters["tool"][i].Label = a.ToolTitle(r.Context(), v.Value)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// items reads the page in two steps: which calls it holds, and then those
// calls, so that what became of a call is worked out for a page of them.
func (a *api) items(ctx context.Context, l listquery.SQL, req listquery.Request) ([]Item, error) {
	q, err := l.Rows(req, "r.id::text")
	if err != nil {
		return nil, fmt.Errorf("asking for calls: %w", err)
	}
	var ids []string
	err = l.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		ids = append(ids, "")
		return rows.Scan(&ids[len(ids)-1])
	})
	if err != nil {
		return nil, fmt.Errorf("reading calls: %w", err)
	}
	records, err := a.Calls.ByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("reading calls: %w", err)
	}
	out := make([]Item, 0, len(records))
	for _, rec := range records {
		out = append(out, Item{Record: rec, Review: rec.Review()})
	}
	return out, nil
}

// failed answers what went wrong: a request the list cannot answer in its own
// words, and anything else as doing, its cause in the log.
func (a *api) failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	if errors.Is(err, callrecord.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, fmt.Sprintf("This call is not here. A call that nothing came of is deleted after %d days.", a.RetentionDays))
		return
	}
	reqlog.Failed(r, "calls: "+doing, err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing)
}
