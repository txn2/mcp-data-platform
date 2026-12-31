// Package schedlist serves the schedules of all automations (#3400): the list,
// what ran and will run in a day, a week or three months, and what an
// expression means before it is saved (#3410).
//
// Everyone signed in sees when every automation runs (#1994). What a schedule
// gives its automation and who changed it are the owner's and administrators'.
package schedlist

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// How a schedule is doing.
const (
	StateOn         = "on"
	StateRunning    = "running"
	StateOverdue    = "overdue"
	StatePaused     = "paused"
	StateEnded      = "ended"
	StateOff        = "off"
	StateCannotRun  = "cannot_run"
	StateUnreadable = "unreadable"
)

// How often a schedule runs.
const (
	oftenMinutes = "minutes"
	oftenHours   = "hours"
	oftenDays    = "days"
	oftenWeeks   = "weeks"
	oftenMonths  = "months"
	oftenUnknown = "unknown"
)

// late is how long after its time a run that has not started is overdue.
const late = 2 * time.Minute

// Schedule is one schedule of the list.
type Schedule struct {
	ID         string     `json:"id" example:"5b1c4e2a-7d0f-4a63-9d5e-1f2a3b4c5d6e"`
	Automation Automation `json:"automation"`
	CronSpec   string     `json:"cron_spec" example:"0 7 * * 1"`
	Timezone   string     `json:"timezone" example:"America/New_York"`
	EndsOn     string     `json:"ends_on,omitempty" example:"2026-12-31"`
	Enabled    bool       `json:"enabled"`
	// Environment is the application environment its runs use.
	Environment string `json:"environment,omitempty" example:"dev"`
	HowOften    string `json:"how_often" example:"weeks" enums:"minutes,hours,days,weeks,months,unknown"`
	// RunsPerDay is how many runs it starts on a day that it runs on, for one
	// that runs every few minutes or hours.
	RunsPerDay int `json:"runs_per_day,omitempty" example:"144"`
	// State is how it is doing; off is that the automation itself is turned off
	// or outdated. Reason says why it is unreadable, off or cannot run.
	State  string `json:"state" example:"on" enums:"on,running,overdue,paused,ended,off,cannot_run,unreadable"`
	Reason string `json:"reason,omitempty"`
	// NextRunAt is absent when it starts no run.
	NextRunAt    *time.Time `json:"next_run_at,omitempty"`
	RunningSince *time.Time `json:"running_since,omitempty"`
	// RunsOnResume is that a run came due while it was paused, so that it runs
	// once as soon as it is resumed.
	RunsOnResume bool `json:"runs_on_resume,omitempty"`
	// HasRun is that it started a run already: it can be paused, not removed.
	HasRun    bool `json:"has_run"`
	CanChange bool `json:"can_change"`
	// ChangedBy and ChangedAt are for those who can change it.
	ChangedBy string     `json:"changed_by,omitempty" example:"jane@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`

	due  time.Time
	cron *script.Cron
}

// Automation is the automation a schedule starts.
type Automation struct {
	ID          string        `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string        `json:"name" example:"weekly-sales-by-store"`
	DisplayName string        `json:"display_name" example:"Weekly sales by store"`
	Owner       string        `json:"owner" example:"jane@example.com"`
	Category    string        `json:"category" example:"reports"`
	Tags        []string      `json:"tags" example:"weekly,sales"`
	Projects    []project.Ref `json:"projects"`

	ownerName string
}

func (a *Automation) title() string { return cmp.Or(a.DisplayName, a.Name) }

// List is a page of schedules.
type List struct {
	Items []Schedule `json:"items"`
	listquery.Counts
	// ProjectGone is set when a project of the filter is gone or not the
	// caller's to open.
	ProjectGone bool `json:"project_gone,omitempty"`
}

// Caller is who asks.
type Caller struct {
	Email string
	Admin bool
}

// Deps is what the routes need.
type Deps struct {
	DB *sql.DB
	// Caller is the signed-in person, nil for nobody.
	Caller func(*http.Request) *Caller
	// Problems is why handlers cannot start their automation.
	Problems func(ctx context.Context, scripts []string) ([]startable.Problem, error)
	Now      func() time.Time
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/schedules/list", wrap(http.HandlerFunc(a.list)))
	mux.Handle("GET /api/v1/portal/schedules/timeline", wrap(http.HandlerFunc(a.timeline)))
	mux.Handle("GET /api/v1/portal/schedules/preview", wrap(http.HandlerFunc(a.preview)))
}

// list answers a page of schedules.
//
// @Summary      List schedules
// @Description  A page of the schedules of all automations. q searches the automation's name, category, tags and projects and the owner. Filters, each repeatable: f.show (yours, paused), f.owner (an address), f.project (an id, only:<id>, none), f.state (on, running, overdue, paused, ended, off, cannot_run, unreadable), f.how_often (minutes, hours, days, weeks, months, unknown), f.category and f.tag (empty for none), f.automation (an id), attr. sort: next_run (the order without one), name, owner, category, with - for descending. Everyone signed in sees every schedule; the values it gives its automation are not in the answer.
// @Tags         Scripts
// @Produce      json
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as -next_run"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/schedules/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	a.answer(w, r, func(_ context.Context, all []Schedule, projects *linkfilter.Projects) (any, error) {
		l := columns(projects, a.Caller(r))
		req, err := listquery.Read(r, l.Fields())
		if err != nil {
			return nil, err
		}
		out := &List{ProjectGone: projects.Keep(&req)}
		out.Items, out.Counts = l.Of(all, req)
		return out, nil
	})
}

// answer reads every schedule and answers what of makes of them.
func (a *api) answer(w http.ResponseWriter, r *http.Request, of func(context.Context, []Schedule, *linkfilter.Projects) (any, error)) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	all, projects, err := a.read(r, c)
	var out any
	if err == nil {
		out, err = of(r.Context(), all, projects)
	}
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if err != nil {
		reqlog.Failed(r, "schedules: reading failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The schedules could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// columns is what the list searches, filters and orders by.
func columns(projects *linkfilter.Projects, c *Caller) listquery.Memory[Schedule] {
	orNone := func(values []string) []string {
		if len(values) == 0 {
			return []string{""}
		}
		return values
	}
	byName := func(x, y Schedule) int {
		return cmp.Or(namesort.Compare(x.Automation.title(), y.Automation.title()), strings.Compare(x.ID, y.ID))
	}
	return listquery.Memory[Schedule]{
		Text: func(s Schedule) []string {
			out := append([]string{s.Automation.DisplayName, s.Automation.Name, s.Automation.Category}, s.Automation.Tags...)
			for _, p := range s.Automation.Projects {
				out = append(out, p.Name)
			}
			return out
		},
		Owners: func(s Schedule) []listquery.Owner {
			return []listquery.Owner{{Address: s.Automation.Owner, Name: s.Automation.ownerName}}
		},
		Name: func(s Schedule) []string { return []string{s.Automation.DisplayName, s.Automation.Name} },
		Filters: map[string]func(Schedule) []string{
			"show": func(s Schedule) []string {
				var out []string
				if s.Automation.Owner != "" && strings.EqualFold(s.Automation.Owner, c.Email) {
					out = append(out, "yours")
				}
				if !s.Enabled {
					out = append(out, "paused")
				}
				return out
			},
			"owner":      func(s Schedule) []string { return []string{strings.ToLower(s.Automation.Owner)} },
			"state":      func(s Schedule) []string { return []string{s.State} },
			"how_often":  func(s Schedule) []string { return []string{s.HowOften} },
			"category":   func(s Schedule) []string { return []string{s.Automation.Category} },
			"tag":        func(s Schedule) []string { return orNone(s.Automation.Tags) },
			"automation": func(s Schedule) []string { return []string{s.Automation.ID} },
			linkfilter.ProjectFilter: func(s Schedule) []string {
				return projects.ValuesOf(s.Automation.Projects)
			},
		},
		Labels: map[string]func(string) string{linkfilter.ProjectFilter: projects.Label},
		Sorts: map[string]func(x, y Schedule) int{
			"next_run": byNext, "name": byName,
			"owner":    func(x, y Schedule) int { return strings.Compare(ownerShown(x), ownerShown(y)) },
			"category": func(x, y Schedule) int { return strings.Compare(x.Automation.Category, y.Automation.Category) },
		},
		Default: func(x, y Schedule) int { return cmp.Or(byNext(x, y), byName(x, y)) },
	}
}

// ownerShown is the owner as the list shows them: their name, or else the
// address.
func ownerShown(s Schedule) string {
	return strings.ToLower(cmp.Or(strings.TrimSpace(s.Automation.ownerName), s.Automation.Owner))
}

// byNext puts what needs a look first, then the next runs, then what starts
// none.
func byNext(x, y Schedule) int {
	at := func(s Schedule) int64 {
		switch {
		case s.State == StateUnreadable:
			return 0
		case s.State == StateOverdue:
			return 1
		case s.State == StateRunning:
			return 2
		case s.NextRunAt == nil:
			return math.MaxInt64
		}
		return s.NextRunAt.Unix()
	}
	return cmp.Compare(at(x), at(y))
}

// schedulesStmt asks for a run of each schedule with the condition of
// idx_script_runs_schedule_fire. Without it, every run is read for every
// schedule (#3643). The order keeps the planner on the index: an EXISTS it may
// also answer by reading every run once. It finds a run that continued one as well once the first is
// deleted, because that sets its continues_run_id to null.
const schedulesStmt = `SELECT c.id::text, c.cron_spec, c.timezone, COALESCE(TO_CHAR(c.ends_on, 'YYYY-MM-DD'), ''), c.enabled, c.environment, c.next_run_at,
	       c.updated_by, c.changed_at, s.id::text, s.name, s.display_name, s.owner_email, s.category, s.tags, s.enabled AND s.status = 'active',
	       COALESCE((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(s.owner_email)), ''),
	       (SELECT r.id FROM script_runs r WHERE r.schedule_id = c.id AND r.continues_run_id IS NULL ORDER BY r.fire_time LIMIT 1) IS NOT NULL,
	       (SELECT COALESCE(r.started_at, r.created_at) FROM script_runs r WHERE r.schedule_id = c.id AND r.status IN ('pending', 'running', 'waiting') LIMIT 1)
	  FROM script_schedules c JOIN scripts s ON s.id = c.script_id
	 WHERE $1::text[] IS NULL OR s.id::text = ANY($1::text[])`

// read is every schedule as the caller sees it, of the automations the
// attributes of the request leave.
func (a *api) read(r *http.Request, c *Caller) ([]Schedule, *linkfilter.Projects, error) {
	ctx := r.Context()
	projects, err := linkfilter.ProjectsOf(ctx, linkfilter.KindAutomation, "s.id::text")
	if err != nil {
		return nil, nil, fmt.Errorf("reading the projects: %w", err)
	}
	ids, narrows, err := linkfilter.AttributedIDs(ctx, r, linkfilter.KindAutomation)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the attributes: %w", err)
	}
	var only any
	if narrows {
		only = pq.Array(append([]string{}, ids...))
	}
	now := a.Now()
	var all []Schedule
	reasons := map[string]string{}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { all, err = a.schedules(gctx, only, c, now); return err })
	g.Go(func() error {
		problems, err := a.Problems(gctx, nil)
		for _, p := range problems {
			reasons[p.Handler] = p.Reason
		}
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, nil, fmt.Errorf("reading the schedules: %w", err)
	}
	for i := range all {
		all[i].judge(reasons[all[i].ID], now)
	}
	return all, projects, link(ctx, all)
}

func (a *api) schedules(ctx context.Context, only any, c *Caller, now time.Time) ([]Schedule, error) {
	rows, err := a.DB.QueryContext(ctx, schedulesStmt, only)
	if err != nil {
		return nil, fmt.Errorf("listing: %w", err)
	}
	defer func() { _ = rows.Close() }()
	all := []Schedule{}
	for rows.Next() {
		var s Schedule
		var next, running, changed sql.NullTime
		var by string
		var on bool
		au := &s.Automation
		if err := rows.Scan(&s.ID, &s.CronSpec, &s.Timezone, &s.EndsOn, &s.Enabled, &s.Environment, &next, &by, &changed,
			&au.ID, &au.Name, &au.DisplayName, &au.Owner, &au.Category, pq.Array(&au.Tags), &on, &au.ownerName, &s.HasRun, &running); err != nil {
			return nil, fmt.Errorf("reading one: %w", err)
		}
		if s.CanChange = c.Admin || (au.Owner != "" && strings.EqualFold(au.Owner, c.Email)); s.CanChange {
			s.ChangedBy = by
			if changed.Valid {
				at := changed.Time.UTC()
				s.ChangedAt = &at
			}
		}
		if running.Valid {
			at := running.Time.UTC()
			s.RunningSince = &at
		}
		s.due = next.Time.UTC()
		s.plan(on, now)
		all = append(all, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading them: %w", err)
	}
	return all, nil
}

// plan reads the expression and says what the schedule itself is up to. on is
// that its automation is in use.
func (s *Schedule) plan(on bool, now time.Time) {
	sched := script.Schedule{CronSpec: s.CronSpec, Timezone: s.Timezone, EndsOn: s.EndsOn, NextRunAt: s.due}
	cron, err := sched.Cron()
	if err != nil {
		s.State, s.Reason, s.HowOften = StateUnreadable, err.Error(), oftenUnknown
		return
	}
	s.cron = &cron
	// How often it runs is asked of the expression alone: one that ended has no
	// run left to count.
	if every, err := script.ParseCron(s.CronSpec, s.Timezone); err == nil {
		s.HowOften, s.RunsPerDay = rhythm(every, now)
	}
	switch {
	case !on:
		s.State = StateOff
	case !s.Enabled:
		s.State = StatePaused
		s.RunsOnResume = !s.due.IsZero() && !s.due.After(now) && !sched.Ended(now) && s.RunningSince == nil
	case sched.Ended(now):
		s.State = StateEnded
	default:
		s.State = StateOn
		if !s.due.IsZero() {
			s.NextRunAt = &s.due
		}
	}
}

// judge adds what the rest of the platform knows: a run under way, one that did
// not start, and why it cannot start one.
func (s *Schedule) judge(reason string, now time.Time) {
	switch {
	case s.State == StateOff:
		s.Reason = reason
		if reason == "" {
			s.Reason = "The automation is turned off."
		}
	case s.State != StateOn:
	case s.RunningSince != nil:
		s.State = StateRunning
	case reason != "":
		s.State, s.Reason = StateCannotRun, reason
	case s.NextRunAt != nil && s.NextRunAt.Before(now.Add(-late)):
		s.State = StateOverdue
	}
}

// frequent reports whether it runs every few minutes or hours, and not at set
// times.
func (s *Schedule) frequent() bool { return s.HowOften == oftenMinutes || s.HowOften == oftenHours }

// rhythm is how often c starts a run: over the next seven days, or over four
// weeks when it is less than daily. perDay is the most runs on one of the seven
// days, for one that runs every few minutes or hours.
func rhythm(c script.Cron, now time.Time) (often string, perDay int) {
	const (
		many, several, daily, weekly = 210, 56, 5, 4
		week, fourWeeks              = 7, 28
	)
	local := now.In(c.Location())
	day := func(n int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()+n, 0, 0, 0, 0, local.Location())
	}
	runs := func(days int) int {
		_, n := c.FiresBetween(now.Add(time.Nanosecond), now.AddDate(0, 0, days), 0)
		return n
	}
	n := runs(week)
	if n >= several {
		for i := range week {
			_, on := c.FiresBetween(day(i+1), day(i+2), 0)
			perDay = max(perDay, on)
		}
	}
	switch {
	case n >= many:
		return oftenMinutes, perDay
	case n >= several:
		return oftenHours, perDay
	case n >= daily:
		return oftenDays, 0
	case runs(fourWeeks) >= weekly:
		return oftenWeeks, 0
	}
	return oftenMonths, 0
}

// link adds the projects the caller opens.
func link(ctx context.Context, all []Schedule) error {
	ids := []string{}
	seen := map[string]bool{}
	for i := range all {
		if id := all[i].Automation.ID; !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	rows, err := linkfilter.Rows(ctx, linkfilter.KindAutomation, ids)
	if err != nil {
		return fmt.Errorf("reading the projects of the automations: %w", err)
	}
	for i := range all {
		all[i].Automation.Projects = append([]project.Ref{}, rows[all[i].Automation.ID].Projects...)
	}
	return nil
}
