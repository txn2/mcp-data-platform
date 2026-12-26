package apinumbers

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
	"github.com/txn2/mcp-data-platform/internal/platform/promread/promexpr"
)

// step and now let the parts of a reading write to one answer at once.
func (q *question) step(set func(i int, s *Step)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.out.Steps == nil {
		q.out.Steps = make([]Step, len(q.p.Starts))
		for i, at := range q.p.Starts {
			q.out.Steps[i].At = at
		}
	}
	for i := range q.out.Steps {
		set(i, &q.out.Steps[i])
	}
}

func (q *question) now(set func(*Figures)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	set(&q.out.Now)
}

// before reads the numbers of the time before, if the platform was measured at
// its beginning.
func (q *question) before(ctx context.Context) error {
	first := q.p.BeforeFrom.Add(beginning)
	seen, err := q.Server.At(ctx, promexpr.Seen(alive, beginning), first)
	if err != nil {
		return err
	}
	if len(seen) == 0 {
		return nil
	}
	var f Figures
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return q.answersBefore(ctx, &f.Answers) })
	if q.of.Connection == "" {
		g.Go(func() (err error) { f.CameIn, err = q.received(ctx, true); return err })
	} else {
		for _, t := range timed {
			g.Go(func() error { return q.timeBefore(ctx, t.share, t.of(&f.Times)) })
		}
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading the numbers of the time before: %w", err)
	}
	q.out.Before = &f
	return nil
}

func (q *question) answersBefore(ctx context.Context, into *Answers) error {
	got, err := q.whole(ctx, true, func(over time.Duration) string { return promexpr.Counted(q.selector(sent), over, labelAnswer) })
	for _, one := range got {
		into.add(one.Labels[labelAnswer], whole(one.Value))
	}
	return err
}

func (q *question) timeBefore(ctx context.Context, share float64, into **float64) error {
	got, err := q.whole(ctx, true, func(over time.Duration) string { return promexpr.Quantile(share, q.selector(took), over) })
	for _, one := range got {
		*into = ms(one.Value)
	}
	return err
}

// beginning is how long after the start of a time something must have been
// measured for the time to count as measured.
const beginning = time.Hour

func (q *question) endpoints(got []promread.Sample) []Endpoint {
	paths := map[string]string{}
	for _, op := range q.ops {
		paths[op.Method+" "+op.ID] = op.Path
	}
	return grouped(got, func(l promread.Labels) string {
		switch l[labelOperation] {
		case unknown:
			return Other
		case "":
			return NotMeasured
		}
		return l[labelMethod] + " " + l[labelOperation]
	}, func(key string, a Answers) Endpoint {
		if key == Other || key == NotMeasured {
			return Endpoint{Key: key, Answers: a}
		}
		e, _ := q.endpoint(key)
		if path := paths[key]; path != "" {
			e.Path, e.Key = path, e.Method+" "+path
		}
		e.Answers = a
		return e
	}, func(e Endpoint) int64 { return e.Requests })
}

func callers(got []promread.Sample) []Caller {
	return grouped(got, func(l promread.Labels) string { return l[labelIdentity] }, func(id string, a Answers) Caller {
		c := Caller{Kind: "key", Name: id, Answers: a}
		switch id {
		case "oidc":
			c.Kind, c.Name = "people", ""
		case "script":
			c.Kind, c.Name = "script", ""
		case unknown, "":
			c.Kind, c.Name = unknown, ""
		}
		return c
	}, func(c Caller) int64 { return c.Requests })
}

// connections puts what was counted beside the connections that are set up.
func (q *question) connections(ctx context.Context) error {
	var setUp []Connection
	if q.Connections != nil {
		setUp = q.Connections(ctx)
	}
	if q.of.Connection != "" {
		one := Connection{Name: q.of.Connection, Gone: true, Answers: q.out.Now.Answers}
		if i := slices.IndexFunc(setUp, func(c Connection) bool { return c.Name == one.Name }); i >= 0 {
			one = setUp[i]
			one.Answers = q.out.Now.Answers
		}
		q.out.Connection = &one
		return q.gone(ctx, []*Connection{&one})
	}
	counted := grouped(q.rows, func(l promread.Labels) string { return l[labelConnection] }, func(name string, a Answers) Connection {
		return Connection{Name: name, Gone: true, Answers: a}
	}, func(c Connection) int64 { return c.Requests })
	for _, c := range setUp {
		if i := slices.IndexFunc(counted, func(o Connection) bool { return o.Name == c.Name }); i >= 0 {
			c.Answers = counted[i].Answers
			counted[i] = c
			continue
		}
		counted = append(counted, c)
	}
	slices.SortStableFunc(counted, func(a, b Connection) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Name, b.Name))
	})
	q.out.Connections = counted
	var of []*Connection
	for i := range counted {
		of = append(of, &counted[i])
	}
	return q.gone(ctx, of)
}

func (q *question) gone(ctx context.Context, all []*Connection) error {
	var names []string
	for _, c := range all {
		if c.Gone {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 || q.Deleted == nil {
		return nil
	}
	when, err := q.Deleted(ctx, names)
	if err != nil {
		return fmt.Errorf("reading when a connection was deleted: %w", err)
	}
	for _, c := range all {
		if at, ok := when[c.Name]; ok && c.Gone {
			c.GoneAt = &at
		}
	}
	return nil
}

// CameIn counts the requests of programs by the hour of the last seven days.
func (r *Reader) CameIn(ctx context.Context, week period.Period) ([]int64, error) {
	lines, err := r.Server.Steps(ctx, week, func(step time.Duration) string { return promexpr.Counted(received, step) })
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(week.Starts))
	for _, line := range lines {
		for i, at := range line.Points {
			out[i] += whole(at.Value)
		}
	}
	return out, nil
}
