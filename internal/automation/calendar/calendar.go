// Package calendar answers what has a day (#3657): the open work and epics that
// are due between two days, and the planned runs of the caller's automations.
//
// It holds nothing of its own. What is due is read by the list of work items'
// rule of who opens a project (internal/project/worklist), and a run is planned
// as on the timeline of Schedules (internal/automation/schedlist).
package calendar

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/schedlist"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Route serves the calendar.
const Route = "GET /api/v1/portal/calendar"

// What an item is: work assigned to the caller, the other open work of their
// teams, an epic, or a planned run.
const (
	KindWork = "work"
	KindTeam = "team"
	KindEpic = "epic"
	KindRun  = "run"
)

const (
	// mostDays is the longest time asked for at once: a month with the days of
	// the weeks it begins and ends in is at most six weeks.
	mostDays = 42
	// firstYear and lastYear bound the days that are asked for.
	firstYear, lastYear = 2000, 2100
)

// Item is one thing on a day.
type Item struct {
	Kind string `json:"kind" example:"work" enums:"work,team,epic,run"`
	// ID is the page of a work item or an epic, or the automation that runs.
	ID        string `json:"id" example:"kp_01HK7R8Z"`
	Name      string `json:"name" example:"Order the shelves"`
	Reference string `json:"reference,omitempty" example:"HAR-14"`
	// Project is where a work item or an epic belongs.
	Project *project.Ref `json:"project,omitempty"`
	// Person is who a work item is assigned to, or who owns an epic.
	Person string `json:"person,omitempty" example:"jane@example.com"`
	// Day is the due date, which is the same in every time zone, or the day of
	// a run in the zone that was asked for.
	Day string `json:"day" example:"2026-12-27"`
	// At is when a run starts.
	At *time.Time `json:"at,omitempty"`
}

// Calendar is what has a day in a time.
type Calendar struct {
	From string `json:"from" example:"2026-11-30"`
	To   string `json:"to" example:"2027-01-10"`
	// Kinds are the kinds the caller can ask for: run needs the Automations
	// section.
	Kinds []string `json:"kinds" example:"work,team,epic,run"`
	// Items are in the order of their days, those of one day by kind.
	Items []Item `json:"items"`
	// ProjectGone is that the project asked for is gone or not the caller's to
	// open. Nothing is listed then.
	ProjectGone bool `json:"project_gone,omitempty"`
}

// Deps is what the route needs.
type Deps struct {
	// Actor is the signed-in caller, false when there is none.
	Actor func(*http.Request) (project.Actor, bool)
	Work  *worklist.Service
	// Runs reads planned runs, and Automations is whether the caller has the
	// Automations section.
	Runs        schedlist.Deps
	Automations func(context.Context) bool
}

type api struct{ Deps }

// Mount serves the route behind wrap.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	mux.Handle(Route, wrap(http.HandlerFunc((&api{d}).calendar)))
}

// calendar answers what has a day between two days.
//
// @Summary      What has a day
// @Description  The open work items and epics that are due between two days, both included and at most six weeks apart, and the planned runs of the caller's automations (#3657). Kinds: work is assigned to the caller, team is the other open work items, epic the open epics, and run the runs still to come of automations that run once a day or less. Work is that of the active projects the caller is on, or of the one named by project when they can open it; project_gone says that they cannot. A due date is the same day everywhere; a run is on the day it has in tz. late=true adds the caller's own work that was due before from. Without the Automations section there are no runs and kinds leaves run out.
// @Tags         Projects
// @Produce      json
// @Param        from     query  string    true   "The first day, such as 2026-11-30"
// @Param        to       query  string    true   "The last day, such as 2027-01-10"
// @Param        kind     query  []string  false  "work, team, epic, run; work and epic without it"  collectionFormat(multi)
// @Param        project  query  string    false  "A project's id"
// @Param        late     query  bool      false  "true for your own late work from before the first day too"
// @Param        tz       query  string    false  "The time zone the days of runs are in; UTC without it"
// @Success      200  {object}  Calendar
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/calendar [get]
func (a *api) calendar(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.Actor(r)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	q, err := read(r.URL.Query())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := a.between(r.Context(), actor, q)
	if err != nil {
		reqlog.Failed(r, "calendar: reading failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The calendar could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// query is what a request asks for: from and to are the starts of the first and
// the last day in the caller's zone.
type query struct {
	from, to time.Time
	kinds    []string
	project  string
	late     bool
}

func (q *query) has(kind string) bool { return slices.Contains(q.kinds, kind) }

func read(v url.Values) (*query, error) {
	zone, err := time.LoadLocation(cmp.Or(v.Get("tz"), "UTC"))
	if err != nil {
		return nil, errors.New("tz is a time zone such as America/New_York")
	}
	out := &query{project: v.Get("project"), late: v.Get("late") == "true", kinds: v["kind"]}
	if out.from, err = dayOf(v, "from", zone); err != nil {
		return nil, err
	}
	if out.to, err = dayOf(v, "to", zone); err != nil {
		return nil, err
	}
	if out.to.Before(out.from) || !out.to.Before(out.from.AddDate(0, 0, mostDays)) {
		return nil, fmt.Errorf("to is a day from the first one on, at most %d days in all", mostDays)
	}
	if len(out.kinds) == 0 {
		out.kinds = []string{KindWork, KindEpic}
	}
	for _, k := range out.kinds {
		if !slices.Contains([]string{KindWork, KindTeam, KindEpic, KindRun}, k) {
			return nil, errors.New("kind is work, team, epic or run")
		}
	}
	return out, nil
}

func dayOf(v url.Values, name string, zone *time.Location) (time.Time, error) {
	at, err := time.ParseInLocation(time.DateOnly, v.Get(name), zone)
	if err != nil || at.Year() < firstYear || at.Year() > lastYear {
		return at, fmt.Errorf("give %s as a day such as 2026-12-27", name)
	}
	return at, nil
}

// between reads what q asks for.
func (a *api) between(ctx context.Context, actor project.Actor, q *query) (*Calendar, error) {
	from, to := q.from.Format(time.DateOnly), q.to.Format(time.DateOnly)
	out := &Calendar{From: from, To: to, Kinds: []string{KindWork, KindTeam, KindEpic}, Items: []Item{}}
	automations := a.Automations(ctx)
	if automations {
		out.Kinds = append(out.Kinds, KindRun)
	}
	var due *worklist.Due
	var runs []schedlist.Run
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		due, err = a.Work.DueBetween(gctx, actor, worklist.Days{
			From: from, To: to, Mine: q.has(KindWork), Team: q.has(KindTeam), Epics: q.has(KindEpic), Late: q.late, Project: q.project,
		})
		return err
	})
	if automations && q.has(KindRun) {
		g.Go(func() (err error) {
			runs, err = a.Runs.Planned(gctx, schedlist.Coming{Owner: actor.Email, From: q.from, To: q.to.AddDate(0, 0, 1), Project: q.project})
			return err
		})
	}
	err := g.Wait()
	if errors.Is(err, project.ErrNotFound) {
		out.ProjectGone = true
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading what has a day: %w", err)
	}
	out.add(due, runs, q.from.Location())
	return out, nil
}

// add puts everything into one list by day. What is on one day keeps the order
// it is added in: the caller's work first.
func (c *Calendar) add(due *worklist.Due, runs []schedlist.Run, zone *time.Location) {
	for _, part := range []struct {
		kind string
		list []worklist.Dated
	}{{KindWork, due.Mine}, {KindTeam, due.Team}, {KindEpic, due.Epics}} {
		for i := range part.list {
			d := &part.list[i]
			c.Items = append(c.Items, Item{Kind: part.kind, ID: d.ID, Name: d.Title, Reference: d.Reference, Project: &d.Project, Person: d.Person, Day: d.Day})
		}
	}
	for i := range runs {
		run := &runs[i]
		c.Items = append(c.Items, Item{Kind: KindRun, ID: run.Automation, Name: run.Name, Day: run.At.In(zone).Format(time.DateOnly), At: &run.At})
	}
	slices.SortStableFunc(c.Items, func(a, b Item) int { return cmp.Compare(a.Day, b.Day) })
}
