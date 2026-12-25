package promread

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/period"
)

// Match is one condition on a label.
type Match struct{ Label, Value string }

// Named is a metric with conditions, as the server writes it.
func Named(metric string, matches ...Match) string {
	if len(matches) == 0 {
		return metric
	}
	parts := make([]string, 0, len(matches))
	for _, m := range matches {
		parts = append(parts, m.Label+"="+strconv.Quote(m.Value))
	}
	return metric + "{" + strings.Join(parts, ",") + "}"
}

// Steps asks for a value for every step of a period, in the order of its
// steps. The question is made for the length of a step. Where the server has
// nothing for a step, the value is NaN.
func (s *Server) Steps(ctx context.Context, p period.Period, question func(step time.Duration) string) ([]Series, error) {
	found := map[string]*Series{}
	var order []string
	for _, run := range runs(p) {
		lines, err := s.Over(ctx, question(run.step), run.first.Add(run.step), run.first.Add(time.Duration(run.count)*run.step), run.step)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			key := fmt.Sprint(line.Labels)
			into := found[key]
			if into == nil {
				into = empty(line.Labels, p.Starts)
				found[key], order = into, append(order, key)
			}
			run.fill(into, line.Points)
		}
	}
	slices.Sort(order)
	out := make([]Series, 0, len(order))
	for _, key := range order {
		out = append(out, *found[key])
	}
	return out, nil
}

func empty(labels Labels, starts []time.Time) *Series {
	out := &Series{Labels: labels, Points: make([]Point, len(starts))}
	for i, at := range starts {
		out.Points[i] = Point{At: at, Value: math.NaN()}
	}
	return out
}

// run is some steps of one length. A day on which the clocks change is a run
// of its own.
type run struct {
	at, count int
	first     time.Time
	step      time.Duration
}

func runs(p period.Period) []run {
	var out []run
	for i, start := range p.Starts {
		step := length(p, i)
		if n := len(out); n > 0 && out[n-1].step == step {
			out[n-1].count++
			continue
		}
		out = append(out, run{at: i, count: 1, first: start, step: step})
	}
	return out
}

// The lengths of the steps shorter than an hour.
const (
	step15m = 15 * time.Minute
	step5m  = 5 * time.Minute
)

func length(p period.Period, i int) time.Duration {
	if i+1 < len(p.Starts) {
		return p.Starts[i+1].Sub(p.Starts[i])
	}
	switch p.Step {
	case "day":
		return p.Starts[i].AddDate(0, 0, 1).Sub(p.Starts[i])
	case "hour":
		return time.Hour
	case "15m":
		return step15m
	default:
		return step5m
	}
}

func (r run) fill(into *Series, points []Point) {
	for _, p := range points {
		i := int(p.At.Sub(r.first)/r.step) - 1
		if i >= 0 && i < r.count {
			into.Points[r.at+i].Value = p.Value
		}
	}
}
