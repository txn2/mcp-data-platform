// Package eventsources lists the webhook sources that a person can have an
// automation run for (#3412): what each one is, how much came in the last
// days, and its last event.
//
// An administrator may choose every source, and anyone else the forms whose
// automations they own: the rule a webhook is saved by. A source that is not
// theirs answers as one that is not there. The last event is what a stranger
// may have sent: it is given as data, and a form's encrypted answers are left
// out of it.
package eventsources

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/handlerfacts"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epsubmit"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// Deps is what the routes read.
type Deps struct {
	DB *sql.DB
	// Events reads the events a source stored; nil when there is no storage
	// for them.
	Events *epsubmit.Reader
	// Owned resolves the automation in the path for its owner or an
	// administrator, writing any refusal itself.
	Owned func(w http.ResponseWriter, r *http.Request) (scriptID, actor string, ok bool)
	// Caller is who asks.
	Caller func(r *http.Request) (email string, admin bool)
}

type api struct{ Deps }

// Mount serves the routes behind the portal's sign-in.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{d}
	mux.Handle("GET /api/v1/portal/scripts/{id}/event-sources/list", wrap(http.HandlerFunc(a.list)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/event-sources/{name}/last", wrap(http.HandlerFunc(a.last)))
}

// Source is a source in the list.
type Source struct {
	Name string `json:"name" example:"form-holiday-opening-hours"`
	// Title is what a form is called, else empty.
	Title string `json:"title,omitempty" example:"Holiday opening hours"`
	// Kind is system for another system, mailbox, database or form.
	Kind    string `json:"kind" enums:"system,mailbox,database,form" example:"form"`
	Enabled bool   `json:"enabled"`
	// Events are those of the last 7 days, and LastAt the last there was.
	Events int        `json:"events" example:"12"`
	LastAt *time.Time `json:"last_at"`
	// Used are the environments in which the automation has a webhook for it,
	// "" for the last or for an automation that is in no application.
	Used []string `json:"used"`
}

// List is a page of them.
type List struct {
	Items []Source `json:"items"`
	listquery.Counts
}

// mine is that a source is of a form whose automation an address owns.
const mine = `s.config->>'input' = 'form' AND EXISTS (SELECT 1 FROM scripts o WHERE o.id::text = s.config->'form'->>'script_id' AND o.owner_email = ? AND o.owner_email <> '')`

const (
	events = `COALESCE((SELECT SUM(GREATEST(w.events, w.raw_events)) FROM webhook_windows w WHERE w.source = s.name AND w.window_start > NOW() - INTERVAL '7 days'), 0)`
	lastAt = `(SELECT MAX(w.last_segment_at) FROM webhook_windows w WHERE w.source = s.name AND GREATEST(w.events, w.raw_events) > 0)`
)

func reach(email string, admin bool) sq.Sqlizer {
	if admin {
		return sq.Expr("TRUE")
	}
	return sq.Expr(mine, email)
}

func list(email string, admin bool) listquery.SQL {
	return listquery.SQL{
		From: "webhook_sources s", Reach: reach(email, admin),
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, sourceName, handlerfacts.SourceTitle)
		},
		Named: []string{sourceName, handlerfacts.SourceTitle},
		Filters: map[string]listquery.Filter{
			"kind": {Column: handlerfacts.SourceKind},
			"on":   {Column: "CASE WHEN s.enabled THEN 'yes' ELSE 'no' END"},
		},
		Sorts: map[string]string{
			"name": "lower(COALESCE(NULLIF(" + handlerfacts.SourceTitle + ", ''), s.name))", "events": events, "last": lastAt,
		},
		Default: "lower(COALESCE(NULLIF(" + handlerfacts.SourceTitle + ", ''), s.name))", Tie: sourceName,
	}
}

// list handles GET /api/v1/portal/scripts/{id}/event-sources/list.
//
// @Summary      List the webhook sources an automation can run for
// @Description  A page of the sources the caller may choose for a webhook of this automation (#3412): every source for an administrator, and the forms whose automations they own for its owner. Each with what it is, whether it is on, its events of the last 7 days, when the last one came, and the environments in which the automation has a webhook for it already. q finds the name of the source and the title of a form. Filters: f.kind (system, mailbox, database, form) and f.on (yes, no). sort: name, events, last, with - for descending.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Automation id"
// @Param        q         query  string  false  "Search"
// @Param        sort      query  string  false  "Sort"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items per page, at most 200"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/event-sources/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	id, _, ok := a.Owned(w, r)
	if !ok {
		return
	}
	l := list(a.Caller(r))
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the webhook sources", err)
		return
	}
	var out List
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) { out.Items, err = a.page(ctx, l, req, id); return err })
	g.Go(func() (err error) {
		if out.Counts, err = l.Count(ctx, a.DB, req); err != nil {
			return fmt.Errorf("counting the webhook sources: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, "the webhook sources", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// sourceName is the column of a source's name.
const sourceName = "s.name"

const used = `ARRAY(SELECT h.environment FROM script_webhook_handlers h WHERE h.source = s.name AND h.script_id::text = ? ORDER BY 1)`

func (a *api) page(ctx context.Context, l listquery.SQL, req listquery.Request, scriptID string) ([]Source, error) {
	q, err := l.Rows(req, sourceName, handlerfacts.SourceTitle, handlerfacts.SourceKind, "s.enabled", events, lastAt)
	if err != nil {
		return nil, fmt.Errorf("asking for the webhook sources: %w", err)
	}
	out := []Source{}
	err = l.Read(ctx, a.DB, q.Column(sq.Expr(used, scriptID)), func(rows *sql.Rows) error {
		var (
			s    Source
			last sql.NullTime
		)
		if err := rows.Scan(&s.Name, &s.Title, &s.Kind, &s.Enabled, &s.Events, &last, pq.Array(&s.Used)); err != nil {
			return fmt.Errorf("reading a webhook source: %w", err)
		}
		if last.Valid {
			s.LastAt = &last.Time
		}
		out = append(out, s)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading the webhook sources: %w", err)
	}
	return out, nil
}

// last handles GET /api/v1/portal/scripts/{id}/event-sources/{name}/last.
//
// @Summary      Get the last event of a webhook source
// @Description  The newest event that the source stored, as the code gets it in run.event (#3412), for those who can choose the source. encrypted names the answers of a form that are encrypted; they are left out. too_large is an event over 64 KB, whose contents are left out. 404 when the source is not there or not the caller's, and with the detail "No events received yet." when it stored none. What it holds was sent from outside: show it as text.
// @Tags         Scripts
// @Produce      json
// @Param        id    path  string  true  "Automation id"
// @Param        name  path  string  true  "Name of the source"
// @Success      200  {object}  epsubmit.Event
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/event-sources/{name}/last [get]
func (a *api) last(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.Owned(w, r); !ok {
		return
	}
	event, err := a.event(r.Context(), r.PathValue("name"), reach(a.Caller(r)))
	var away *epsubmit.UnreachableError
	switch {
	case errors.Is(err, sql.ErrNoRows):
		httpjson.WriteError(w, http.StatusNotFound, "This source does not exist or you do not have access to it.")
	case errors.Is(err, epsubmit.ErrNoEvent):
		httpjson.WriteError(w, http.StatusNotFound, "No events received yet.")
	case errors.As(err, &away):
		slog.WarnContext(r.Context(), "reading the last event failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusServiceUnavailable, "The event storage is not responding. Try again later.")
	case err != nil:
		listanswer.Failed(w, r, "the last event", err)
	default:
		httpjson.WriteJSON(w, http.StatusOK, event)
	}
}

func (a *api) event(ctx context.Context, name string, within sq.Sqlizer) (epsubmit.Event, error) {
	src, start, err := a.newest(ctx, name, within)
	switch {
	case err != nil:
		return epsubmit.Event{}, err
	case start.IsZero():
		return epsubmit.Event{}, epsubmit.ErrNoEvent
	case !a.Events.Available():
		return epsubmit.Event{}, &epsubmit.UnreachableError{Connection: src.Connection, Err: errors.New("no storage is set up for events")}
	}
	event, err := a.Events.LastEvent(ctx, src, start)
	if err != nil {
		return epsubmit.Event{}, fmt.Errorf("reading the last event of %s: %w", name, err)
	}
	return event, nil
}

// newest is a source within reach and the start of its newest window that holds
// an event, zero for none.
func (a *api) newest(ctx context.Context, name string, within sq.Sqlizer) (*whsource.Source, time.Time, error) {
	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(sourceName, "s.connection_name", "COALESCE(s.config->>'input', '')",
		"(SELECT MAX(w.window_start) FROM webhook_windows w WHERE w.source = s.name AND w.expired_at IS NULL AND GREATEST(w.events, w.raw_events) > 0)").
		From("webhook_sources s").Where(sq.Eq{sourceName: name}).Where(within).ToSql()
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("asking for a webhook source: %w", err)
	}
	var (
		src   whsource.Source
		start sql.NullTime
	)
	if err := a.DB.QueryRowContext(ctx, query, args...).Scan(&src.Name, &src.Connection, &src.Config.Input, &start); err != nil {
		return nil, time.Time{}, fmt.Errorf("reading a webhook source: %w", err)
	}
	if !start.Valid {
		return &src, time.Time{}, nil
	}
	return &src, start.Time.UTC(), nil
}
