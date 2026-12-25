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

// When the requests of a connection fail far more often than usual: in the
// last hour at least minFailed did, more than minShare of all, and timesUsual
// as large a share as in the day before.
const (
	minFailed  = 10
	minShare   = 0.05
	timesUsual = 3
)

// Failing is a connection that fails far more often than usual.
type Failing struct {
	Connection string `json:"connection" example:"store-system"`
	// Requests and Failed are those of the last hour.
	Requests int64 `json:"requests" example:"480"`
	Failed   int64 `json:"failed" example:"96"`
	// Usual is the share that failed in the day before, from 0 to 1.
	Usual float64 `json:"usual" example:"0.01"`
	// Since is the quarter of an hour in which it began, missing when it is
	// older than a day.
	Since *time.Time `json:"since,omitempty"`
}

func (a Answers) failed() int64 { return a.Requests - a.Answered }

func (a Answers) share() float64 {
	if a.Requests == 0 {
		return 0
	}
	return float64(a.failed()) / float64(a.Requests)
}

func tooMany(now, usual Answers) bool {
	return now.failed() >= minFailed && now.share() > minShare && now.share() >= timesUsual*usual.share()
}

// Failing finds the connections that fail far more often than usual.
func (r *Reader) Failing(ctx context.Context, now time.Time) ([]Failing, error) {
	count := func(over time.Duration) string { return promexpr.Counted(sent, over, labelConnection, labelAnswer) }
	var last, day []promread.Sample
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { last, err = r.Server.At(gctx, count(time.Hour), now); return err })
	g.Go(func() (err error) {
		day, err = r.Server.At(gctx, count(24*time.Hour), now.Add(-time.Hour))
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading which APIs fail: %w", err)
	}
	of := func(l promread.Labels) string { return l[labelConnection] }
	type named struct {
		name string
		Answers
	}
	name := func(n string, a Answers) named { return named{n, a} }
	size := func(n named) int64 { return n.failed() }
	usual := map[string]Answers{}
	for _, one := range grouped(day, of, name, size) {
		usual[one.name] = one.Answers
	}
	out := []Failing{}
	for _, one := range grouped(last, of, name, size) {
		if before := usual[one.name]; tooMany(one.Answers, before) {
			out = append(out, Failing{Connection: one.name, Requests: one.Requests, Failed: one.failed(), Usual: before.share()})
		}
	}
	slices.SortStableFunc(out, func(a, b Failing) int { return cmp.Compare(b.Failed, a.Failed) })
	return out, r.since(ctx, now, out)
}

// since finds when each connection began to fail.
func (r *Reader) since(ctx context.Context, now time.Time, all []Failing) error {
	if len(all) == 0 {
		return nil
	}
	p := period.Quarters(now)
	lines, err := r.Server.Steps(ctx, p, func(step time.Duration) string {
		return promexpr.Counted(sent, step, labelConnection, labelAnswer)
	})
	if err != nil {
		return err
	}
	steps := map[string][]Answers{}
	for _, line := range lines {
		name := line.Labels[labelConnection]
		if steps[name] == nil {
			steps[name] = make([]Answers, len(p.Starts))
		}
		for i, at := range line.Points {
			steps[name][i].add(line.Labels[labelAnswer], whole(at.Value))
		}
	}
	for i := range all {
		all[i].Since = began(p.Starts, steps[all[i].Connection], all[i].Usual)
	}
	return nil
}

// began is the first of the last steps that all failed too often. A step
// without requests says nothing.
func began(starts []time.Time, steps []Answers, usual float64) *time.Time {
	var out *time.Time
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].Requests == 0 {
			continue
		}
		if share := steps[i].share(); share <= minShare || share < timesUsual*usual {
			return out
		}
		out = &starts[i]
	}
	return nil
}
