// Package autolist serves the list of automations (#3399): search, filters,
// sorting, pages and the number beside each filter value, with how each one is
// doing and what starts it.
//
// Everyone signed in sees every automation, its schedules without their values
// and how its runs went (#1866, #1994). The list keeps from them who started a
// run and what it was given, names only the projects the caller opens, and says
// of an item whether the caller may change it.
package autolist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Item is one automation of the list.
type Item struct {
	ID          string   `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string   `json:"name" example:"weekly-sales-by-store"`
	DisplayName string   `json:"display_name" example:"Weekly sales by store"`
	Description string   `json:"description" example:"Adds up the sales of each store."`
	Owner       string   `json:"owner" example:"jane@example.com"`
	Category    string   `json:"category" example:"reports"`
	Tags        []string `json:"tags" example:"weekly,sales"`
	Form        bool     `json:"form"`
	Library     bool     `json:"library"`
	// SupersededBy is the name of the automation that took its place.
	SupersededBy string    `json:"superseded_by,omitempty"`
	Version      int       `json:"version" example:"9"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	// State is how it is doing, and CannotRun why it cannot run now, which is
	// set only in that state.
	State     string `json:"state" example:"working" enums:"working,failed,cannot_run,running,waiting,not_responding,paused,off,outdated,library"`
	CannotRun string `json:"cannot_run,omitempty" example:"The schedule has no value for “store”, which the automation needs now."`
	// Attention is that it cannot run, or that its last run failed and nobody
	// has looked at it.
	Attention bool `json:"attention"`
	// CanChange is that the caller is its owner or an administrator.
	CanChange bool `json:"can_change"`

	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`
	Starts     []Start                   `json:"starts"`
	Schedules  []Schedule                `json:"schedules"`
	NextRunAt  *time.Time                `json:"next_run_at,omitempty"`
	LastRun    *Run                      `json:"last_run,omitempty"`
	// FailedRunID is the failed run to mark as looked at: the newest finished
	// one, while nobody has looked at it.
	FailedRunID string `json:"failed_run_id,omitempty" example:"dpx_7c1e90"`
	// Behind is the libraries it loads at an older version than their newest.
	Behind []Behind `json:"behind"`
}

// Start is one kind of thing that starts an automation, and how many of them
// it has and are on.
type Start struct {
	Type  string `json:"type" example:"schedule" enums:"schedule,form,endpoint,webhook,data,project,policy,transform,watch,integration"`
	Count int    `json:"count" example:"2"`
	On    int    `json:"on" example:"1"`
}

// Schedule is when an automation runs by itself.
type Schedule struct {
	ID          string     `json:"id"`
	CronSpec    string     `json:"cron_spec" example:"0 7 * * 1"`
	Timezone    string     `json:"timezone" example:"America/New_York"`
	Enabled     bool       `json:"enabled"`
	EndsOn      string     `json:"ends_on,omitempty" example:"2026-12-31"`
	NextRunAt   *time.Time `json:"next_run_at,omitempty"`
	Environment string     `json:"environment,omitempty" example:"dev"`
}

// Run is the newest run of an automation.
type Run struct {
	ID         string           `json:"id" example:"dpx_7c1e90"`
	Status     string           `json:"status" example:"failed"`
	Trigger    string           `json:"trigger" example:"schedule"`
	Version    int              `json:"version" example:"9"`
	CreatedAt  time.Time        `json:"created_at"`
	StartedAt  *time.Time       `json:"started_at,omitempty"`
	FinishedAt *time.Time       `json:"finished_at,omitempty"`
	Failure    *runfact.Failure `json:"failure,omitempty"`
	// Note is why a run without a failure did not work, such as a skipped one.
	Note     string     `json:"note,omitempty"`
	LookedAt *time.Time `json:"looked_at,omitempty"`
	LookedBy string     `json:"looked_by,omitempty" example:"jane@example.com"`
}

// Behind is a library an automation loads at an older version.
type Behind struct {
	Library string `json:"library" example:"dates"`
	Version int    `json:"version" example:"11"`
	Newest  int    `json:"newest" example:"12"`
}

// List is a page of automations.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// ProjectGone is set when a project of the filter is gone or not the
	// caller's to open; the list is answered without it.
	ProjectGone bool `json:"project_gone,omitempty"`
}

// Caller is who asks.
type Caller struct {
	Email string
	Admin bool
}

// Deps is what the route needs.
type Deps struct {
	DB *sql.DB
	// Caller is the signed-in person, nil for nobody.
	Caller func(*http.Request) *Caller
	// Problems is why automations cannot run (startable.Reader.Read).
	Problems func(ctx context.Context, scripts []string) ([]startable.Problem, error)
}

type api struct{ Deps }

// Mount serves the list.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/scripts/list", wrap(http.HandlerFunc(a.list)))
}

// list answers a page of automations.
//
// @Summary      List automations
// @Description  A page of the automations, for the list in the portal. q searches the name, category, tags, projects and owner. Filters, each repeatable: f.show (yours, attention: it cannot run, or its last run failed and nobody has looked at it), f.started_by (schedule, form, endpoint, webhook, data, project, policy, transform, watch, integration, none, library), f.owner (an address), f.state (working, failed, cannot_run, running, waiting, not_responding, paused, off, outdated, library), f.project (an id, only:<id>, none), f.category and f.tag (empty for none), f.behind_on (a library's name: automations that load an older version of it), f.automation (an id), attr. sort: name, owner, category, updated, created, next_run, last_run, with - for descending; next_run puts those with no planned run last. first=attention puts those that need attention before the others, in the same order (#3666). Each filter value comes with its number of automations. Everyone signed in sees every automation.
// @Tags         Scripts
// @Produce      json
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as -last_run"
// @Param        first     query  string  false  "attention: those that need attention before the others"  Enums(attention)
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	out, err := a.page(r, c)
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if err != nil {
		reqlog.Failed(r, "automations: listing failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The automations could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) page(r *http.Request, c *Caller) (*List, error) {
	ctx := r.Context()
	s, reasons, err := a.scopeOf(ctx, r, c)
	if err != nil {
		return nil, err
	}
	list := s.list()
	req, err := listquery.Read(r, list.Fields())
	if err != nil {
		return nil, err
	}
	out := &List{ProjectGone: s.projects.Keep(&req)}
	var rows []row
	var inProjects []listquery.Value
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { rows, err = s.rows(gctx, a.DB, req); return err })
	g.Go(func() (err error) { out.Counts, err = list.Count(gctx, a.DB, req); return err })
	g.Go(func() (err error) { inProjects, err = s.projects.Count(gctx, a.DB, list, req); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading a page of automations: %w", err)
	}
	out.Filters[linkfilter.ProjectFilter] = inProjects
	out.Items, err = a.items(ctx, rows, reasons, c)
	return out, err
}

// items completes the rows of a page with what other tables say of them.
func (a *api) items(ctx context.Context, rows []row, reasons map[string]string, c *Caller) ([]Item, error) {
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].item.ID
	}
	var (
		starts    map[string][]Start
		schedules map[string][]Schedule
		linked    map[string]linkfilter.Row
		newest    map[string]int
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { starts, err = a.starts(gctx, ids); return err })
	g.Go(func() (err error) { schedules, err = a.schedules(gctx, ids); return err })
	g.Go(func() (err error) { linked, err = linkfilter.Rows(gctx, linkfilter.KindAutomation, ids); return err })
	g.Go(func() (err error) { newest, err = a.newest(gctx, rows); return err })
	if err := g.Wait(); err != nil {
		return nil, wrap("what belongs to the automations", err)
	}
	out := make([]Item, len(rows))
	for i := range rows {
		it := rows[i].item
		it.CanChange = c.Admin || (it.Owner != "" && strings.EqualFold(it.Owner, c.Email))
		if it.State == StateCannotRun {
			it.CannotRun = reasons[it.ID]
		}
		it.Starts, it.Schedules = orNone(starts[it.ID]), orNone(schedules[it.ID])
		it.Projects, it.Attributes = orNone(linked[it.ID].Projects), orNone(linked[it.ID].Attributes)
		it.Behind = behind(rows[i].loads, newest)
		out[i] = it
	}
	return out, nil
}

func orNone[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// run is the newest run as the reader may see it.
func (a *row) run(admin bool) *Run {
	l := &a.lastRun
	if !l.id.Valid {
		return nil
	}
	r := &Run{
		ID: l.id.String, Status: l.status.String, Trigger: l.trigger.String, Version: int(l.version.Int64),
		CreatedAt: l.created.Time.UTC(), StartedAt: stamp(l.started), FinishedAt: stamp(l.finished),
		LookedAt: stamp(l.looked), LookedBy: l.lookedBy.String,
	}
	switch {
	case r.Status == script.RunStatusFailed:
		f := runfact.For(admin, r.Trigger, l.cause.String, l.errText.String)
		r.Failure = &f
	case l.errText.String != "" && runfact.ReadsError(admin, r.Trigger):
		r.Note = runfact.Message(l.errText.String)
	}
	return r
}

// behind is the libraries of loads, each "<name>@<version>", with a newer
// version. A vendor's library is not among the newest read here.
func behind(loads []string, newest map[string]int) []Behind {
	out := []Behind{}
	for _, load := range loads {
		name, at, _ := strings.Cut(load, "@")
		n, err := strconv.Atoi(at)
		if err == nil && n < newest[name] {
			out = append(out, Behind{Library: name, Version: n, Newest: newest[name]})
		}
	}
	return out
}

func (a *api) starts(ctx context.Context, ids []string) (map[string][]Start, error) {
	out := map[string][]Start{}
	err := a.each(ctx, `SELECT script_id::text, type, COUNT(*), COUNT(*) FILTER (WHERE enabled)
		FROM script_handlers WHERE script_id = ANY($1::uuid[]) GROUP BY 1, 2 ORDER BY 1, 3 DESC, 2`, ids, func(scan scanner) error {
		var id string
		var s Start
		if err := scan(&id, &s.Type, &s.Count, &s.On); err != nil {
			return err
		}
		out[id] = append(out[id], s)
		return nil
	})
	return out, err
}

func (a *api) schedules(ctx context.Context, ids []string) (map[string][]Schedule, error) {
	out := map[string][]Schedule{}
	err := a.each(ctx, `SELECT c.script_id::text, c.id::text, c.cron_spec, c.timezone, c.enabled,
		       COALESCE(TO_CHAR(c.ends_on, 'YYYY-MM-DD'), ''), CASE WHEN c.enabled THEN c.next_run_at END, c.environment
		  FROM script_schedules c WHERE c.script_id = ANY($1::uuid[])
		 ORDER BY c.enabled DESC, c.next_run_at NULLS LAST, c.id`, ids, func(scan scanner) error {
		var id string
		var s Schedule
		var next sql.NullTime
		if err := scan(&id, &s.ID, &s.CronSpec, &s.Timezone, &s.Enabled, &s.EndsOn, &next, &s.Environment); err != nil {
			return err
		}
		s.NextRunAt = stamp(next)
		out[id] = append(out[id], s)
		return nil
	})
	return out, err
}

// newest is the newest version of each library the rows load.
func (a *api) newest(ctx context.Context, rows []row) (map[string]int, error) {
	names := []string{}
	for i := range rows {
		for _, load := range rows[i].loads {
			name, _, _ := strings.Cut(load, "@")
			names = append(names, name)
		}
	}
	out := map[string]int{}
	if len(names) == 0 {
		return out, nil
	}
	err := a.each(ctx, `SELECT name, version FROM scripts WHERE library AND name = ANY($1)`, names, func(scan scanner) error {
		var name string
		var version int
		err := scan(&name, &version)
		out[name] = version
		return err
	})
	return out, err
}

type scanner func(into ...any) error

// each runs stmt over values and hands every row to fn.
func (a *api) each(ctx context.Context, stmt string, values []string, fn func(scanner) error) error {
	rows, err := a.DB.QueryContext(ctx, stmt, pq.Array(values))
	if err != nil {
		return fmt.Errorf("querying: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows.Scan); err != nil {
			return fmt.Errorf("scanning: %w", err)
		}
	}
	return wrap("rows", rows.Err())
}

// wrap says what was being read when err happened, nil when nothing did.
func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("reading %s: %w", what, err)
}
