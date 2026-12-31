package timeline

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
)

const (
	// buckets is how finely a drawn range is cut: near enough to a pixel that
	// the page decides which changes stand together.
	buckets = 600
	// maxFailures is the most failed runs one drawing marks, the latest first.
	maxFailures = 500
)

// Marks is what the timeline draws of a range: counts, and no names.
type Marks struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Created is when the project was made, and CreatedBy who made it.
	Created   time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by,omitempty"`
	// Lanes is the kinds with a change in the range, in drawing order.
	Lanes []Lane `json:"lanes"`
	// Days is the automations' runs of each day, and Failures when the failed
	// ones started.
	Days         []DayRuns   `json:"days"`
	Failures     []time.Time `json:"failures"`
	RunsKeptDays int         `json:"runs_kept_days"`
}

// Lane is the changes of one kind.
type Lane struct {
	Kind  string `json:"kind" example:"site"`
	Marks []Mark `json:"marks"`
}

// Mark is the changes of one kind that stand at one place in the drawing.
type Mark struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Count int       `json:"count"`
	// RolledBack is how many of them are a rollback.
	RolledBack int `json:"rolled_back"`
}

// DayRuns is one day's runs of every automation the reader opens.
type DayRuns struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Runs   int       `json:"runs"`
	Failed int       `json:"failed"`
}

// Draw is the marks of a range. A range with an open end is drawn from the
// first change the reader may see, or to now.
func (s *Service) Draw(ctx context.Context, actor project.Actor, q Query) (*Marks, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	out := &Marks{Created: v.Created, CreatedBy: v.CreatedBy, Lanes: []Lane{}, Days: []DayRuns{}, Failures: []time.Time{}, RunsKeptDays: s.RunsKeptDays}
	if q.To.IsZero() {
		q.To = time.Now().UTC()
	}
	if q.From.IsZero() {
		if q.From, err = s.first(ctx, v, &q); err != nil {
			return nil, err
		}
	}
	out.From, out.To = q.From, q.To
	if err := s.lanes(ctx, v, &q, out); err != nil {
		return nil, err
	}
	if !q.wantsRuns() {
		return out, nil
	}
	if err := s.days(ctx, v, &q, out); err != nil {
		return nil, err
	}
	return out, s.failures(ctx, v, &q, out)
}

// firstSQL is the statement reading when the first entry q names is, the end of
// q's range where it names none.
func (q *Query) firstSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	arms := []string{}
	if c := q.changes(a); c != "" {
		arms = append(arms, "SELECT min(at) AS at FROM ("+c+") x")
	}
	if q.wantsRuns() {
		arms = append(arms, `SELECT min(r.created_at) FROM i JOIN script_runs r ON r.script_id = i.uid
			WHERE i.kind = 'automation' AND r.created_at < `+a.Add("to", q.To)+`::timestamptz AND `+ranSQL)
	}
	arms = append(arms, "SELECT "+a.Add("before", q.To)+"::timestamptz")
	return with + " SELECT min(at) FROM (" + strings.Join(arms, " UNION ALL ") + ") f(at)", a.Values
}

// first is when the first entry q names is, the project's creation where it
// names none.
func (s *Service) first(ctx context.Context, v *view, q *Query) (time.Time, error) {
	stmt, values := q.firstSQL(v)
	var at time.Time
	if err := s.each(ctx, "the timeline's start", stmt, values, func(scan discussed.Scan) error { return scan(&at) }); err != nil {
		return time.Time{}, err
	}
	if at.Equal(q.To) && v.Created.Before(at) {
		at = v.Created
	}
	return at.UTC(), nil
}

// lanesSQL is the statement counting q's changes by kind and bucket, "" for a
// query that asks for none.
func (q *Query) lanesSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	changes := q.changes(a)
	if changes == "" {
		return "", nil
	}
	width := max(q.To.Sub(q.From).Seconds()/buckets, 1)
	return with + `
		SELECT kind, min(at), max(at), count(*)::int, (count(*) FILTER (WHERE action = 'rolled_back'))::int
		  FROM (` + changes + `) x
		 GROUP BY kind, floor(extract(epoch FROM at - ` + a.Add("from", q.From) + `::timestamptz) / ` + a.Add("width", width) + `::float8)
		 ORDER BY kind, 2`, a.Values
}

// lanes counts the changes of each kind in each of the range's buckets.
func (s *Service) lanes(ctx context.Context, v *view, q *Query, out *Marks) error {
	stmt, values := q.lanesSQL(v)
	if stmt == "" {
		return nil
	}
	byKind := map[string][]Mark{}
	err := s.each(ctx, "timeline marks", stmt, values, func(scan discussed.Scan) error {
		var kind string
		var m Mark
		if err := scan(&kind, &m.From, &m.To, &m.Count, &m.RolledBack); err != nil {
			return err
		}
		m.From, m.To = m.From.UTC(), m.To.UTC()
		byKind[kind] = append(byKind[kind], m)
		return nil
	})
	for _, k := range Kinds {
		if len(byKind[k]) > 0 {
			out.Lanes = append(out.Lanes, Lane{Kind: k, Marks: byKind[k]})
		}
	}
	return err
}

// ranWithin is the runs of the items in i in q's range.
func (q *Query) ranWithin(a *change.Args) string {
	return ` FROM i JOIN script_runs r ON r.script_id = i.uid
		 WHERE i.kind = 'automation' AND ` + ranSQL + ` AND r.created_at >= ` + a.Add("from", q.From) + `::timestamptz AND r.created_at < ` + a.Add("to", q.To) + `::timestamptz`
}

func (q *Query) daysSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	zone := a.Add("zone", q.Zone.String()) + "::text"
	return with + `
		SELECT (d AT TIME ZONE ` + zone + `), ((d + INTERVAL '1 day') AT TIME ZONE ` + zone + `), n, failed FROM (
			SELECT date_trunc('day', r.created_at AT TIME ZONE ` + zone + `) AS d, count(*)::int AS n,
			       (count(*) FILTER (WHERE r.status = 'failed'))::int AS failed` + q.ranWithin(a) + `
			 GROUP BY 1) x ORDER BY d`, a.Values
}

// days counts every opened automation's runs by day.
func (s *Service) days(ctx context.Context, v *view, q *Query, out *Marks) error {
	stmt, values := q.daysSQL(v)
	return s.each(ctx, "timeline runs", stmt, values, func(scan discussed.Scan) error {
		var d DayRuns
		if err := scan(&d.From, &d.To, &d.Runs, &d.Failed); err != nil {
			return err
		}
		d.From, d.To = d.From.UTC(), d.To.UTC()
		out.Days = append(out.Days, d)
		return nil
	})
}

func (q *Query) failuresSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	return with + `
		SELECT r.created_at` + q.ranWithin(a) + ` AND r.status = 'failed'
		 ORDER BY 1 DESC LIMIT ` + a.Add("failures", maxFailures) + `::int`, a.Values
}

func (s *Service) failures(ctx context.Context, v *view, q *Query, out *Marks) error {
	stmt, values := q.failuresSQL(v)
	return s.each(ctx, "failed runs", stmt, values, func(scan discussed.Scan) error {
		var at time.Time
		if err := scan(&at); err != nil {
			return err
		}
		out.Failures = append(out.Failures, at.UTC())
		return nil
	})
}

// Limits of a table's columns.
const (
	usualColumns = 30
	maxColumns   = 200
	// finest is the longest time drawn in pieces shorter than a day: a week, one
	// day of which may have 25 hours.
	finest       = 7*24*time.Hour + time.Hour
	monthsOfYear = 12

	minutesOfHour = 60
)

// step is a length of time a table's columns have: minutes, days or months.
type step struct {
	name                  string
	minutes, days, months int
}

var steps = []step{
	{"15m", 15, 0, 0},
	{"1h", 60, 0, 0},
	{"3h", 180, 0, 0},
	{"6h", 360, 0, 0},
	{"1d", 0, 1, 0},
	{"3d", 0, 3, 0},
	{"7d", 0, 7, 0},
	{"14d", 0, 14, 0},
	{"1mo", 0, 0, 1},
	{"3mo", 0, 0, 3},
	{"4mo", 0, 0, 4},
	{"6mo", 0, 0, 6},
	{"1y", 0, 0, monthsOfYear},
}

// at is the start of the n-th column of a table from from: days begin at
// midnight, months on the 1st and years in January, where the reader is, and
// pieces of several hours at the same hours of every day, the one the clocks
// change on too.
func (s step) at(from time.Time, n int) time.Time {
	switch {
	case n == 0:
		return from
	case s.minutes > minutesOfHour:
		return time.Date(from.Year(), from.Month(), from.Day(), from.Hour(), from.Minute()+n*s.minutes, 0, 0, from.Location())
	case s.minutes > 0:
		return from.Add(time.Duration(n*s.minutes) * time.Minute)
	case s.days > 0:
		return time.Date(from.Year(), from.Month(), from.Day()+n*s.days, 0, 0, 0, 0, from.Location())
	case s.months == monthsOfYear:
		return time.Date(from.Year()+n, time.January, 1, 0, 0, 0, 0, from.Location())
	}
	return time.Date(from.Year(), from.Month()+time.Month(n*s.months), 1, 0, 0, 0, 0, from.Location())
}

// cuts is where the columns of from to to start, and its end: the shortest step
// that needs no more than room of them.
func cuts(from, to time.Time, room int) (name string, out []time.Time) {
	for _, s := range steps {
		if s.minutes > 0 && to.Sub(from) > finest {
			continue
		}
		name, out = s.name, out[:0]
		for n := 0; len(out) <= room && s.at(from, n).Before(to); n++ {
			out = append(out, s.at(from, n))
		}
		if len(out) <= room {
			break
		}
	}
	return name, append(out, to)
}

// Table is what happened by kind and piece of time (#3322).
type Table struct {
	Period
	// Step is how long a column is, and Cuts where each starts, with the end of
	// the last.
	Step string      `json:"step" example:"1d"`
	Cuts []time.Time `json:"cuts"`
	// Rows is the kinds with something in the time, in drawing order.
	Rows []TableRow `json:"rows"`
	Sum  Sum        `json:"sum"`
	// Searched is there when a search read only the newest changes of the time,
	// and says how many.
	Searched int `json:"searched,omitempty" example:"50000"`
}

// TableRow is one kind's cells, those with something in them.
type TableRow struct {
	Kind  string `json:"kind" example:"automation"`
	Cells []Cell `json:"cells"`
}

// Cell is what happened to one kind in one column, counted from 0.
type Cell struct {
	Column int `json:"column" example:"29"`
	Sum
}

func (s *Sum) add(o Sum) {
	s.Changes, s.Runs, s.Failed, s.RolledBack = s.Changes+o.Changes, s.Runs+o.Runs, s.Failed+o.Failed, s.RolledBack+o.RolledBack
}

// column is which of cuts at is in, from 0. What is written meanwhile with a time
// before the first cut is in the first one.
func column(a *change.Args, cuts []time.Time) string {
	starts := make([]string, 0, len(cuts))
	for _, c := range cuts[:len(cuts)-1] {
		starts = append(starts, c.UTC().Format(time.RFC3339Nano))
	}
	return "GREATEST(width_bucket(at, " + a.Add("cuts", pq.Array(starts)) + "::timestamptz[]) - 1, 0)"
}

func (s *scope) cellsSQL(cuts []time.Time) (stmt string, values []any) {
	a, with := statement(s.view)
	return with + ` SELECT line, ` + column(a, cuts) + `, count(*)::int, 0, 0, (count(*) FILTER (WHERE action = 'rolled_back'))::int
		FROM ` + s.lineSQL(a) + ` WHERE ` + s.wanted(a) + ` GROUP BY 1, 2 ORDER BY 2`, a.Values
}

// changeCells is the cells of the changes, counted from what a search found
// where there was one.
func (s *Service) changeCells(ctx context.Context, sc *scope, cuts []time.Time) (map[string][]Cell, error) {
	if sc.found == nil {
		stmt, values := sc.cellsSQL(cuts)
		return s.cells(ctx, stmt, values)
	}
	out, later := map[string][]Cell{}, cuts[min(1, len(cuts)-1):len(cuts)-1]
	for i := range slices.Backward(sc.found) {
		r := &sc.found[i]
		n := sort.Search(len(later), func(c int) bool { return later[c].After(r.at) })
		cells := out[r.line]
		if len(cells) == 0 || cells[len(cells)-1].Column != n {
			cells = append(cells, Cell{Column: n})
		}
		c := &cells[len(cells)-1]
		c.Changes++
		if r.action == change.RolledBack {
			c.RolledBack++
		}
		out[r.line] = cells
	}
	return out, nil
}

func (s *scope) runCellsSQL(cuts []time.Time) (stmt string, values []any) {
	a, with := statement(s.view)
	only := ""
	if s.Wrong {
		only = " AND r.status = 'failed'"
	}
	return with + ` SELECT 'automation', ` + column(a, cuts) + `, 0, count(*)::int, (count(*) FILTER (WHERE failed))::int, 0
		FROM (SELECT r.created_at AS at, r.status = 'failed' AS failed` + s.base.ranWithin(a) + only + ` AND i.item ` + change.Among(a.Add("scripts", pq.Array(s.scripts))+"::text[]") + `) x
		GROUP BY 1, 2 ORDER BY 2`, a.Values
}

// cells reads the cells a statement answers.
func (s *Service) cells(ctx context.Context, stmt string, values []any) (map[string][]Cell, error) {
	out := map[string][]Cell{}
	return out, s.each(ctx, "timeline table", stmt, values, func(scan discussed.Scan) error {
		var kind string
		var c Cell
		if err := scan(&kind, &c.Column, &c.Changes, &c.Runs, &c.Failed, &c.RolledBack); err != nil {
			return err
		}
		out[kind] = append(out[kind], c)
		return nil
	})
}

// Table counts what happened by kind and piece of time, so that years are shown
// without reading every change.
func (s *Service) Table(ctx context.Context, actor project.Actor, a Ask) (*Table, error) {
	sc, err := s.scope(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	out := &Table{Period: s.period(sc), Rows: []TableRow{}, Searched: sc.searched}
	out.Step, out.Cuts = cuts(sc.From.In(sc.Zone), sc.To.In(sc.Zone), min(cmp.Or(max(sc.Columns, 0), usualColumns), maxColumns))
	var changes, runs map[string][]Cell
	err = both(ctx, func(ctx context.Context) (err error) {
		changes, err = s.changeCells(ctx, sc, out.Cuts)
		return err
	}, func(ctx context.Context) (err error) {
		if !sc.ran() {
			return nil
		}
		stmt, values := sc.runCellsSQL(out.Cuts)
		runs, err = s.cells(ctx, stmt, values)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, k := range LineKinds {
		if cells := merge(changes[k], runs[k]); len(cells) > 0 {
			out.Rows = append(out.Rows, TableRow{Kind: k, Cells: cells})
			for _, c := range cells {
				out.Sum.add(c.Sum)
			}
		}
	}
	return out, nil
}

// merge is the changes and the runs of one kind, one cell for each column.
func merge(changes, runs []Cell) []Cell {
	out := slices.Clone(changes)
	for _, r := range runs {
		if n := slices.IndexFunc(out, func(c Cell) bool { return c.Column == r.Column }); n >= 0 {
			out[n].add(r.Sum)
		} else {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Cell) int { return a.Column - b.Column })
	return out
}
