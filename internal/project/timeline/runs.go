package timeline

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// statusFailed is a run that failed.
const statusFailed = "failed"

// Run is one run of an automation, as whoever opens the automation sees it:
// when, how it ended and where to open it, and nothing it was given or printed.
type Run struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Status string    `json:"status" example:"failed"`
	Path   string    `json:"path" example:"/portal/automations/scr_1/runs/run_1"`
	// Started is what started it: schedule, event, portal, tool or watch. By is
	// who did where a person or their assistant did.
	Started string `json:"started" example:"portal"`
	By      string `json:"by,omitempty" example:"sam@example.com"`
	// Why is why a failed run failed, in a sentence (#3322).
	Why string `json:"why,omitempty" example:"A service did not respond."`
}

// Runs is the runs of a range, newest first. Total is how many there are when
// more than are returned.
type Runs struct {
	Runs  []Run `json:"runs"`
	Total int   `json:"total"`
}

// startedByPeople is what a person or their assistant starts a run with.
var startedByPeople = []string{"portal", "tool"}

// Runs is what a run row opens to: one linked automation's runs of q's range,
// the failed ones before the others when q asks for them first.
func (s *Service) Runs(ctx context.Context, actor project.Actor, q Query, automation string) (*Runs, error) {
	q.Kinds, q.Actions, q.Actor = []string{project.KindAutomation}, []string{change.Ran}, ""
	if err := q.check(); err != nil {
		return nil, err
	}
	if q.From.IsZero() || q.To.IsZero() {
		return nil, refused("from and to are required")
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	it, opens := v.names[ref(project.KindAutomation, automation)]
	if !opens {
		return nil, project.ErrNotFound
	}
	out := &Runs{Runs: []Run{}}
	err = s.each(ctx, "runs", `
		SELECT r.id, r.created_at, r.status, r.trigger_kind, r.requested_by, r.failure_cause, r.error, count(*) OVER ()::int FROM script_runs r
		 WHERE r.script_id = $1 AND r.created_at >= $2 AND r.created_at < $3 AND `+ranSQL+`
		 ORDER BY ($5 AND r.status = 'failed') DESC, r.created_at DESC, r.id DESC LIMIT $4`, []any{automation, q.From, q.To, maxRuns, q.FailedFirst}, func(scan discussed.Scan) error {
		var r Run
		var by, cause, text string
		if err := scan(&r.ID, &r.At, &r.Status, &r.Started, &by, &cause, &text, &out.Total); err != nil {
			return err
		}
		if slices.Contains(startedByPeople, r.Started) {
			r.By = by
		}
		if r.Status == statusFailed {
			r.Why = s.Why(actor.Admin, r.Started, cause, text)
		}
		r.At, r.Path = r.At.UTC(), it.Path+"/runs/"+url.PathEscape(r.ID)
		out.Runs = append(out.Runs, r)
		return nil
	})
	return out, err
}

// Choices is what the entries a reader sees can be narrowed by.
type Choices struct {
	Kinds   []string `json:"kinds"`
	Actions []string `json:"actions"`
	People  []string `json:"people"`
}

func (q *Query) choicesSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	return with + `
		SELECT DISTINCT kind, action, lower(actor) FROM (` + q.changes(a) + `) x
		UNION SELECT 'automation', 'ran', '' FROM i WHERE i.kind = 'automation' AND EXISTS (SELECT 1 FROM script_runs r WHERE r.script_id = i.uid AND ` + ranSQL + `)`,
		a.Values
}

// Choices reads the kinds, the actions and the people of every entry q's
// project shows actor, so a filter offers nothing they cannot see.
func (s *Service) Choices(ctx context.Context, actor project.Actor, q Query) (*Choices, error) {
	q = Query{Project: q.Project, IncludeSubProjects: q.IncludeSubProjects}
	if err := q.check(); err != nil {
		return nil, err
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	stmt, values := q.choicesSQL(v)
	kinds, actions, people := map[string]bool{}, map[string]bool{}, map[string]bool{}
	err = s.each(ctx, "timeline filters", stmt, values, func(scan discussed.Scan) error {
		var kind, action, who string
		if err := scan(&kind, &action, &who); err != nil {
			return err
		}
		kinds[kind], actions[action], people[who] = true, true, who != ""
		return nil
	})
	return &Choices{Kinds: held(Kinds, kinds), Actions: held(Actions, actions), People: sorted(people)}, err
}

// held is the members of order in set, in order.
func held(order []string, set map[string]bool) []string {
	out := []string{}
	for _, o := range order {
		if set[o] {
			out = append(out, o)
		}
	}
	return out
}

func sorted(set map[string]bool) []string {
	out := slices.DeleteFunc(slices.Sorted(maps.Keys(set)), func(k string) bool { return !set[k] })
	if out == nil {
		out = []string{}
	}
	return out
}

// daysSQL is d: a row for each automation and day with runs in the scope's
// time, at the time the line stands: when the last failed run started, where a
// reader looks for what broke, or the end of the day.
func (s *scope) daysSQL(a *change.Args, with string) string {
	zone := a.Add("zone", s.Zone.String()) + "::text"
	return with + `, d AS (
		SELECT i.uid::text AS uid, i.item, i.project, to_char(x.day, 'YYYY-MM-DD') AS day, x.n, x.failed, x.first_at, x.failed_from, x.failed_to,
		       'rd' || i.uid || '/' || to_char(x.day, 'YYYY-MM-DD') AS key,
		       COALESCE(x.failed_to, ((x.day + INTERVAL '1 day') AT TIME ZONE ` + zone + `) - INTERVAL '1 microsecond') AS at
		  FROM i JOIN LATERAL (
			SELECT date_trunc('day', r.created_at AT TIME ZONE ` + zone + `) AS day, count(*)::int AS n, (count(*) FILTER (WHERE r.status = 'failed'))::int AS failed,
			       min(r.created_at) AS first_at, min(r.created_at) FILTER (WHERE r.status = 'failed') AS failed_from,
			       max(r.created_at) FILTER (WHERE r.status = 'failed') AS failed_to
			  FROM script_runs r
			 WHERE r.script_id = i.uid AND ` + ranSQL + ` AND r.created_at >= ` + a.Add("from", s.From) + `::timestamptz AND r.created_at < ` + a.Add("to", s.To) + `::timestamptz
			 GROUP BY 1) x ON TRUE
		 WHERE i.kind = 'automation' AND i.item ` + change.Among(a.Add("scripts", pq.Array(s.scripts))+"::text[]") + `)`
}

// ranDays is how many days and runs the scope has, and how many of both without
// a failed run.
type ranDays struct{ days, runs, failed, quietDays, quiet int }

func (s *scope) sumRunsSQL() (stmt string, values []any) {
	a, with := statement(s.view)
	return s.daysSQL(a, with) + ` SELECT count(*)::int, COALESCE(sum(n), 0)::int, COALESCE(sum(failed), 0)::int,
		(count(*) FILTER (WHERE failed = 0))::int, COALESCE(sum(n) FILTER (WHERE failed = 0), 0)::int FROM d`, a.Values
}

func (s *Service) sumRuns(ctx context.Context, sc *scope) (out ranDays, err error) {
	if !sc.ran() {
		return out, nil
	}
	stmt, values := sc.sumRunsSQL()
	return out, s.each(ctx, "runs", stmt, values, func(scan discussed.Scan) error {
		return scan(&out.days, &out.runs, &out.failed, &out.quietDays, &out.quiet)
	})
}

func (s *scope) runLinesSQL(after place) (stmt string, values []any) {
	a, with := statement(s.view)
	cond := following(a, after)
	if s.Wrong || !s.AllRuns {
		cond += " AND failed > 0"
	}
	return s.daysSQL(a, with) + ` SELECT key, at, item, project, day, n, failed, first_at, failed_from, failed_to FROM d
		 WHERE ` + cond + ` ORDER BY at DESC, key COLLATE "C" DESC LIMIT ` + a.Add("limit", s.Limit+1) + `::int`, a.Values
}

func (s *Service) runLines(ctx context.Context, sc *scope, after place) ([]Line, error) {
	out := []Line{}
	if !sc.ran() {
		return out, nil
	}
	stmt, values := sc.runLinesSQL(after)
	return out, s.each(ctx, "runs", stmt, values, func(scan discussed.Scan) error {
		l, r := Line{Kind: project.KindAutomation, What: change.WhatRan}, Ran{}
		if err := scan(&l.ID, &l.At, &r.Automation, &l.Project, &r.Day, &r.Runs, &r.Failed, &r.First, &r.FailedFrom, &r.FailedTo); err != nil {
			return err
		}
		it := sc.names[ref(project.KindAutomation, r.Automation)]
		r.Name, r.Path, r.First = it.Name, it.Path, r.First.UTC()
		l.At, l.ProjectName, l.Runs, l.Wrong = l.At.UTC(), sc.projects[l.Project], &r, r.Failed > 0
		out = append(out, l)
		return nil
	})
}

// Count is one value a filter offers and how much of it is in the time.
type Count struct {
	Value string `json:"value" example:"work:close"`
	Label string `json:"label,omitempty" example:"closed"`
	Count int    `json:"count" example:"4"`
}

// Offered is what the filters offer: what this reader sees in the project, at
// any time, with how much of it is in the time asked for.
type Offered struct {
	Period
	Kinds []Count `json:"kinds"`
	What  []Count `json:"what"`
	// People is addresses, with "-" for the automations.
	People []Count `json:"people"`
	// Wrong is the failed runs and what was rolled back in the time.
	Wrong int `json:"wrong" example:"4"`
	// First is when the first change is, and Before when the newest one before
	// the time is. All is how many changes and runs there are at any time.
	First  *time.Time `json:"first_at,omitempty"`
	Before *time.Time `json:"before_at,omitempty"`
	All    int        `json:"all" example:"312"`
	// PlannedTo is the last day after today that something is planned for (#3594).
	PlannedTo string `json:"planned_to,omitempty" example:"2027-03-01"`
}

// offeredSQL is one row for each kind, what and person, and one for each
// automation's runs, over all the time before the scope's end. A line that is
// two things is counted once, and offered as both.
func (s *scope) offeredSQL() (stmt string, values []any) {
	a, with := statement(s.view)
	from := a.Add("since", s.From) + "::timestamptz"
	inTime := "(count(*) FILTER (WHERE at >= " + from + "))::int"
	return with + `
		SELECT line, what, also, lower(actor), count(*)::int, ` + inTime + `, (count(*) FILTER (WHERE at >= ` + from + ` AND action = 'rolled_back'))::int, min(at), max(at) FILTER (WHERE at < ` + from + `)
		  FROM ` + s.lineSQL(a) + ` GROUP BY 1, 2, 3, 4
		UNION ALL
		SELECT 'automation', 'ran', '', '', count(*)::int, ` + inTime + `, (count(*) FILTER (WHERE at >= ` + from + ` AND failed))::int, min(at), max(at) FILTER (WHERE at < ` + from + `)
		  FROM (SELECT r.created_at AS at, r.status = 'failed' AS failed FROM i JOIN script_runs r ON r.script_id = i.uid
			 WHERE i.kind = 'automation' AND r.created_at < ` + a.Add("to", s.To) + `::timestamptz AND ` + ranSQL + `) x HAVING count(*) > 0`, a.Values
}

// Offer reads what the filters of the page offer.
func (s *Service) Offer(ctx context.Context, actor project.Actor, a Ask) (*Offered, error) {
	a.Kinds, a.What, a.People, a.Text, a.Wrong = nil, nil, nil, "", false
	sc, err := s.scope(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	sc.base.From = time.Time{}
	out := &Offered{Period: s.period(sc), Kinds: []Count{}, What: []Count{}, People: []Count{}}
	n := tally{kinds: map[string]int{}, whats: map[string]int{}, people: map[string]int{}}
	err = both(ctx, func(ctx context.Context) error { return s.count(ctx, sc, out, n) }, func(ctx context.Context) (err error) {
		if s.NextDay != nil {
			out.PlannedTo, err = s.NextDay(ctx, actor, a.Project, a.IncludeSubProjects, time.Now().In(sc.Zone).Format(time.DateOnly))
		}
		return err
	})
	for _, k := range LineKinds {
		if some, ok := n.kinds[k]; ok {
			out.Kinds = append(out.Kinds, Count{Value: k, Count: some})
		}
		for _, w := range change.WhatWords {
			if some, ok := n.whats[k+":"+w[0]]; ok {
				out.What = append(out.What, Count{Value: k + ":" + w[0], Label: cmp.Or(change.WhatOfKind[k+":"+w[0]], w[1]), Count: some})
			}
		}
	}
	for _, p := range slices.Sorted(maps.Keys(n.people)) {
		out.People = append(out.People, Count{Value: p, Count: n.people[p]})
	}
	return out, err
}

// tally is how many lines each choice of a filter has.
type tally struct{ kinds, whats, people map[string]int }

// count adds up the scope's changes and runs, by kind, by what and by person.
func (s *Service) count(ctx context.Context, sc *scope, out *Offered, to tally) error {
	stmt, values := sc.offeredSQL()
	return s.each(ctx, "timeline filters", stmt, values, func(scan discussed.Scan) error {
		var kind, what, also, who string
		var all, n, wrong int
		var first, before *time.Time
		if err := scan(&kind, &what, &also, &who, &all, &n, &wrong, &first, &before); err != nil {
			return err
		}
		if who == "" {
			who = Automations
		}
		to.kinds[kind] += n
		to.whats[kind+":"+what] += n
		if also != "" {
			to.whats[kind+":"+also] += n
		}
		to.people[who] += n
		out.All, out.Wrong = out.All+all, out.Wrong+wrong
		out.First, out.Before = nearest(out.First, first, -1), nearest(out.Before, before, 1)
		return nil
	})
}

// nearest is the earlier (-1) or the later (1) of two times, either of which
// may be missing.
func nearest(a, b *time.Time, way int) *time.Time {
	if a == nil || (b != nil && b.Compare(*a) == way) {
		return b
	}
	return a
}

// both is two reads at the same time.
func both(ctx context.Context, one, other func(ctx context.Context) error) error {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return one(gctx) })
	g.Go(func() error { return other(gctx) })
	if err := g.Wait(); err != nil {
		return fmt.Errorf("read the timeline: %w", err)
	}
	return nil
}
