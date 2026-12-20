package timeline

import (
	"context"
	"fmt"
	"strings"
	"time"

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
			WHERE i.kind = 'automation' AND r.created_at < `+a.add("to", q.To)+`::timestamptz AND `+ranSQL)
	}
	arms = append(arms, "SELECT "+a.add("before", q.To)+"::timestamptz")
	return with + " SELECT min(at) FROM (" + strings.Join(arms, " UNION ALL ") + ") f(at)", a.values
}

// first is when the first entry q names is, the project's creation where it
// names none.
func (s *Service) first(ctx context.Context, v *view, q *Query) (time.Time, error) {
	stmt, values := q.firstSQL(v)
	var at time.Time
	if err := s.DB.QueryRowContext(ctx, stmt, values...).Scan(&at); err != nil {
		return time.Time{}, fmt.Errorf("read the timeline's start: %w", err)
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
		 GROUP BY kind, floor(extract(epoch FROM at - ` + a.add("from", q.From) + `::timestamptz) / ` + a.add("width", width) + `::float8)
		 ORDER BY kind, 2`, a.values
}

// lanes counts the changes of each kind in each of the range's buckets.
func (s *Service) lanes(ctx context.Context, v *view, q *Query, out *Marks) error {
	stmt, values := q.lanesSQL(v)
	if stmt == "" {
		return nil
	}
	byKind := map[string][]Mark{}
	err := s.each(ctx, "timeline marks", stmt, values, func(scan scanner) error {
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
func (q *Query) ranWithin(a *args) string {
	return ` FROM i JOIN script_runs r ON r.script_id = i.uid
		 WHERE i.kind = 'automation' AND ` + ranSQL + ` AND r.created_at >= ` + a.add("from", q.From) + `::timestamptz AND r.created_at < ` + a.add("to", q.To) + `::timestamptz`
}

func (q *Query) daysSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	zone := a.add("zone", q.Zone.String()) + "::text"
	return with + `
		SELECT (d AT TIME ZONE ` + zone + `), ((d + INTERVAL '1 day') AT TIME ZONE ` + zone + `), n, failed FROM (
			SELECT date_trunc('day', r.created_at AT TIME ZONE ` + zone + `) AS d, count(*)::int AS n,
			       (count(*) FILTER (WHERE r.status = 'failed'))::int AS failed` + q.ranWithin(a) + `
			 GROUP BY 1) x ORDER BY d`, a.values
}

// days counts every opened automation's runs by day.
func (s *Service) days(ctx context.Context, v *view, q *Query, out *Marks) error {
	stmt, values := q.daysSQL(v)
	return s.each(ctx, "timeline runs", stmt, values, func(scan scanner) error {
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
		 ORDER BY 1 DESC LIMIT ` + a.add("failures", maxFailures) + `::int`, a.values
}

func (s *Service) failures(ctx context.Context, v *view, q *Query, out *Marks) error {
	stmt, values := q.failuresSQL(v)
	return s.each(ctx, "failed runs", stmt, values, func(scan scanner) error {
		var at time.Time
		if err := scan(&at); err != nil {
			return err
		}
		out.Failures = append(out.Failures, at.UTC())
		return nil
	})
}
