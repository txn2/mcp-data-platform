// Package sessionlist serves the pages of the portal that list sessions and
// open one (#3311, #3312): a person's own under /api/v1/portal/sessions, and
// everyone's for administrators under /api/v1/admin/sessions.
//
// A session is what audit_sessions says of it (migration 000350), which the
// audit store keeps as calls are written, so the list needs no limit in time.
// One session's page reads its own calls, by the index on their session.
//
// Who may see what: a person's routes carry their user id in every statement,
// the numbers beside a filter included, and a session of somebody else answers
// as one that is not there. The administrators' routes stand behind their
// authentication and see every session.
package sessionlist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/sessionview"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/session"
)

// What the title of a session is taken from.
const (
	// FromPurpose is the purpose of its first call that has one.
	FromPurpose = "purpose"
	// FromScript is the name of the script that ran.
	FromScript = "script"
	// FromPortal is the tool somebody tried in the portal.
	FromPortal = "tried"
	// FromTool is the first tool, of a session whose calls have no purpose.
	FromTool = "tool"
)

// yes is the one value of a filter that is on or off.
const yes = "yes"

// withFailed is the name of the filter and the order by failed calls.
const withFailed = "failed"

// Item is one session of the list.
type Item struct {
	ID string `json:"id" example:"dps_9f2c1a4b8e7d6c5a4b3e2d1c0f9e8a7b"`
	// Title is what it was about, and TitleFrom what it was taken from: a
	// purpose, a script's name, or a sentence with the title of a tool.
	Title     string           `json:"title" example:"Sizing Q3 revenue by region"`
	TitleFrom string           `json:"title_from" example:"purpose" enums:"purpose,script,tried,tool"`
	Kind      sessionview.Kind `json:"kind" swaggertype:"string" example:"agent" enums:"agent,portal,script,transport"`
	// Person is who made the calls: their address, or the name of an API key.
	Person       string    `json:"person" example:"marcus.johnson@example.com"`
	Persona      string    `json:"persona,omitempty" example:"data-engineer"`
	StartedAt    time.Time `json:"started_at"`
	LastActiveAt time.Time `json:"last_active_at"`
	Calls        int       `json:"calls" example:"12"`
	Failed       int       `json:"failed" example:"1"`
	Assets       int       `json:"assets" example:"1"`
	Insights     int       `json:"insights" example:"0"`
	// Running is a script that has not finished.
	Running bool `json:"running"`
}

// List is a page of sessions.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// RetentionDays is how long a session is kept after its last call.
	RetentionDays int `json:"retention_days" example:"90"`
	// Filling is true for some minutes after an upgrade, while the sessions
	// from before it are still being added, the newest first.
	Filling bool `json:"filling"`
}

// Deps is what the routes need.
type Deps struct {
	DB *sql.DB
	// Wrap is the portal's authentication, and Caller the id of who asks, ""
	// for nobody.
	Wrap   func(http.Handler) http.Handler
	Caller func(*http.Request) string
	// AdminWrap is the administrators' authentication, nil without their API.
	AdminWrap     func(http.Handler) http.Handler
	RetentionDays int
	// Filled reports whether the sessions from before the upgrade are added.
	Filled func(context.Context) (bool, error)
	// Titles are what a person reads for the tools.
	Titles func(context.Context) toollist.Titles
}

type api struct {
	Deps
	sessions sessionview.Store
}

// Mount serves the routes. Without a database there are no sessions.
func Mount(mux *http.ServeMux, d Deps) {
	if d.DB == nil {
		return
	}
	a := &api{Deps: d, sessions: sessionview.NewPostgresStore(d.DB)}
	mux.Handle("GET /api/v1/portal/sessions/list", d.Wrap(a.own(a.list)))
	mux.Handle("GET /api/v1/portal/sessions/{id}/page", d.Wrap(a.own(a.page)))
	mux.Handle("GET /api/v1/portal/sessions/{id}/steps", d.Wrap(a.own(a.steps)))
	if d.AdminWrap == nil {
		return
	}
	mux.Handle("GET /api/v1/admin/sessions/list", d.AdminWrap(everyones(a.list)))
	mux.Handle("GET /api/v1/admin/sessions/{id}/page", d.AdminWrap(everyones(a.page)))
	mux.Handle("GET /api/v1/admin/sessions/{id}/steps", d.AdminWrap(everyones(a.steps)))
}

// scope is whose sessions a request may see: one person's, or everyone's.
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

func (s scope) reach(column string) sq.Sqlizer {
	if s.all {
		return sq.Expr("TRUE")
	}
	return sq.Eq{column: s.user}
}

const (
	kindExpr = "CASE WHEN starts_with(g.session_id, '" + session.HandlePrefix + "') THEN 'agent'" +
		" WHEN starts_with(g.session_id, '" + session.PortalSessionPrefix + "') THEN 'portal'" +
		" WHEN starts_with(g.session_id, '" + session.ScriptSessionPrefix + "') THEN 'script' ELSE 'transport' END"
	personExpr = "COALESCE(NULLIF(g.user_email, ''), g.user_id)"
	savedExpr  = "(COALESCE(a.n, 0) + COALESCE(i.n, 0))"

	// toolShown is that the title names the first tool, and toolWords the
	// words around it. Both follow titleOf.
	toolShown = "(" + tried + " OR (g.purpose = '' AND s.name IS NULL))"
	toolWords = "CASE WHEN " + tried + " THEN 'Tried the tool' WHEN g.purpose = '' AND s.name IS NULL THEN 'Began with, no purpose given' END"
	tried     = "starts_with(g.session_id, '" + session.PortalSessionPrefix + "')"

	// from joins what a session was and what it saved. A join a statement
	// takes nothing from is left out by the database: each finds at most one
	// row, by its key or its grouping.
	from = `audit_sessions g
		LEFT JOIN script_runs r ON r.id = g.session_id
		LEFT JOIN scripts s ON s.id = r.script_id
		LEFT JOIN users u ON u.email = lower(g.user_email)
		LEFT JOIN (SELECT session_id, COUNT(*) AS n FROM portal_assets
		            WHERE deleted_at IS NULL AND session_id <> '' GROUP BY session_id) a ON a.session_id = g.session_id
		LEFT JOIN (SELECT metadata->>'session_id' AS session_id, COUNT(*) AS n FROM memory_records
		            WHERE dimension = 'knowledge' AND metadata->>'session_id' <> '' GROUP BY 1) i ON i.session_id = g.session_id`
)

// having is a filter that is on or off.
func having(condition string) listquery.Filter {
	return listquery.Filter{
		Fixed: []string{yes},
		Match: func(values []string) (sq.Sqlizer, error) {
			if len(values) != 1 || values[0] != yes {
				return nil, &listquery.RefusedError{Msg: "this filter is on with the value yes, and off without it"}
			}
			return sq.Expr(condition), nil
		},
	}
}

func (s scope) sessions(titles toollist.Titles) listquery.SQL {
	words, who := []string{"g.purpose", "s.name", "g.session_id", toolWords}, []listquery.Owner(nil)
	l := listquery.SQL{
		From: from, Interpreted: true, Reach: s.reach("g.user_id"),
		Filters: map[string]listquery.Filter{
			"at":       {Time: "g.last_active_at"},
			"kind":     {Column: kindExpr},
			withFailed: having("g.failure_count > 0"),
			"saved":    having(savedExpr + " > 0"),
			"persona":  {Column: "g.persona"},
		},
		Sorts: map[string]string{
			"at": "g.last_active_at", "kind": kindExpr, "calls": "g.call_count", withFailed: "g.failure_count", "saved": savedExpr,
		},
		Default: "g.last_active_at DESC", Tie: "g.session_id, g.user_id",
	}
	if s.all {
		words = append(words, "u.first_name", "u.last_name")
		who = []listquery.Owner{{Address: "g.user_email", Name: "g.user_id"}}
		l.Filters["person"] = listquery.Filter{Column: personExpr}
		// By the name that is shown, or the address of somebody without one.
		l.Sorts["person"] = "LOWER(COALESCE(NULLIF(TRIM(concat_ws(' ', u.first_name, u.last_name)), ''), " + personExpr + "))"
	}
	l.Search = func(text string) sq.Sqlizer {
		return inTitles(text, titles, "CASE WHEN "+toolShown+" THEN g.first_tool END", who, words...)
	}
	return l
}

// inTitles is that every word is in one of the columns, finds who they are of,
// or is in the title of the tool.
func inTitles(text string, titles toollist.Titles, tool string, who []listquery.Owner, columns ...string) sq.Sqlizer {
	all := strings.Fields(text)
	and := make(sq.And, 0, len(all))
	for _, word := range all {
		and = append(and, sq.Or{
			listquery.Owned(word, who, append([]string{tool}, columns...)...),
			sq.Expr(tool+" = ANY(?::text[])", pq.Array(titles.Holding(word))),
		})
	}
	return and
}

// list answers a page of sessions.
//
// @Summary      List sessions
// @Description  Sessions, the last active first: the caller's own, or everyone's on the administrators' route. q searches the title that is shown (the title or the name of a tool in it included) and the number, and for administrators its person. Filters: f.at (1h, 24h, 7d, 30d or days such as 2026-12-01..2026-12-05 of its last call), f.kind (agent, portal, script, transport), f.failed=yes, f.saved=yes (an asset or an insight), f.persona, and f.person for administrators. Sorts: at, kind, calls, failed, saved, and person, by the name shown, for administrators. There is no sort by title.
// @Tags         Sessions
// @Produce      json
// @Param        q         query  string    false  "Words, or a session number"
// @Param        f.at      query  []string  false  "Last active"
// @Param        f.kind    query  []string  false  "agent, portal, script or transport"
// @Param        f.failed  query  string    false  "yes: with failed calls"
// @Param        f.saved   query  string    false  "yes: saved an asset or an insight"
// @Param        f.persona query  []string  false  "Persona"
// @Param        f.person  query  []string  false  "Administrators: an address, or an API key"
// @Param        sort      query  string    false  "at, kind, calls, failed, saved or person; a leading minus for the largest first"
// @Param        page      query  integer   false  "Page, from 1"
// @Param        per_page  query  integer   false  "Sessions on a page (default 50, at most 200)"
// @Param        tz        query  string    false  "Time zone of the days, such as Europe/Berlin"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sessions/list [get]
// @Router       /admin/sessions/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request, s scope) {
	l := s.sessions(a.Titles(r.Context()))
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		failed(w, r, "the sessions could not be read", err)
		return
	}
	out := List{RetentionDays: a.RetentionDays}
	if out.Counts, err = l.Count(r.Context(), a.DB, req); err == nil {
		out.Items, err = a.items(r.Context(), l, req)
	}
	if err == nil {
		var filled bool
		filled, err = a.Filled(r.Context())
		out.Filling = !filled
	}
	if err != nil {
		failed(w, r, "the sessions could not be read", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) items(ctx context.Context, l listquery.SQL, req listquery.Request) ([]Item, error) {
	q, err := l.Rows(req, "g.session_id", personExpr, "g.persona", "g.started_at", "g.last_active_at", "g.call_count", "g.failure_count",
		"g.purpose", "g.first_tool", "COALESCE(s.name, '')", "COALESCE(r.status = 'running', FALSE)", "COALESCE(a.n, 0)", "COALESCE(i.n, 0)")
	if err != nil {
		return nil, fmt.Errorf("asking for sessions: %w", err)
	}
	out, titles := []Item{}, a.Titles(ctx)
	err = l.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		var it Item
		var purpose, tool, script string
		if err := rows.Scan(&it.ID, &it.Person, &it.Persona, &it.StartedAt, &it.LastActiveAt, &it.Calls, &it.Failed,
			&purpose, &tool, &script, &it.Running, &it.Assets, &it.Insights); err != nil {
			return fmt.Errorf("reading a session: %w", err)
		}
		it.Kind = sessionview.KindOf(it.ID)
		it.Title, it.TitleFrom = titleOf(it.Kind, purpose, script, titles.Of(tool))
		out = append(out, it)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading sessions: %w", err)
	}
	return out, nil
}

// Title is what a session was about, "" for one that is not kept any more.
// The caller has made sure that the reader may see it.
func Title(ctx context.Context, db *sql.DB, titles toollist.Titles, id string) (string, error) {
	var purpose, tool, script string
	err := db.QueryRowContext(ctx, `SELECT g.purpose, g.first_tool, COALESCE(s.name, '')
		FROM audit_sessions g LEFT JOIN script_runs r ON r.id = g.session_id LEFT JOIN scripts s ON s.id = r.script_id
		WHERE g.session_id = $1 LIMIT 1`, id).Scan(&purpose, &tool, &script)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading what a session was about: %w", err)
	}
	title, _ := titleOf(sessionview.KindOf(id), purpose, script, titles.Of(tool))
	return title, nil
}

// titleOf is what a session is called: a script by its name, a tool tried in
// the portal by the title of the tool, anything else by the first reason that
// was given, and without one by the title of its first tool. toolShown and
// toolWords say the same to the search.
func titleOf(kind sessionview.Kind, purpose, script, tool string) (title, titleFrom string) {
	switch {
	case kind == sessionview.KindScript && script != "":
		return script, FromScript
	case kind == sessionview.KindPortal:
		return "Tried the tool “" + tool + "”", FromPortal
	case purpose != "":
		return purpose, FromPurpose
	}
	return "Began with “" + tool + "”, no purpose given", FromTool
}

// failed answers what went wrong: a request the list cannot answer in its own
// words, and anything else as doing, its cause in the log.
func failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	if errors.Is(err, sessionview.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "This session is not here, or it is older than what is kept.")
		return
	}
	reqlog.Failed(r, "sessions: "+doing, err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing)
}
