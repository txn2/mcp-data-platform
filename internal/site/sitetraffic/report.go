package sitetraffic

import (
	"context"
	"slices"
	"time"
)

// TrafficPoint is one step of the Traffic view's series.
type TrafficPoint struct {
	At time.Time `json:"at"`
	Totals
}

// TrafficView is a site's traffic over a range (#2647): requests by status
// class and latency percentiles over time, the range's totals, and the same by
// environment. Its figures are the platform's own, recorded by every replica
// into shared rows, so it needs no Prometheus backend.
type TrafficView struct {
	Range string `json:"range" example:"24h"`
	// StepSeconds is the width of each point of Series.
	StepSeconds int64 `json:"step_seconds" example:"900"`
	// Recording is false where sites.traffic.enabled is off; nothing is
	// recorded then.
	Recording    bool              `json:"recording"`
	Environment  string            `json:"environment,omitempty"`
	Total        Totals            `json:"total"`
	Series       []TrafficPoint    `json:"series"`
	Environments map[string]Totals `json:"environments"`
}

// ViewQuery is one traffic view to read.
type ViewQuery struct {
	Kind, Subject string
	// Environment is the one asked for, "" for every one the reader sees.
	Environment string
	Range       Range
	Recording   bool
	// Sees reports whether the reader sees an environment.
	Sees func(env string) bool
	// Series are the environments the series sums, "" for every one.
	Series []string
}

// View reads a view over the environments the reader sees; a nil store
// records nothing.
func (s *Store) View(ctx context.Context, q ViewQuery) (*TrafficView, error) {
	out := &TrafficView{
		Range: q.Range.Name, StepSeconds: int64(q.Range.Step / time.Second), Recording: q.Recording,
		Environment: q.Environment, Series: []TrafficPoint{}, Environments: map[string]Totals{},
	}
	if s == nil {
		return out, nil
	}
	since := q.Range.Since(time.Now())
	by, _, err := s.ByEnvironment(ctx, q.Kind, q.Subject, q.Range.Grain, since)
	if err != nil {
		return nil, err
	}
	var total Counts
	for e, c := range by {
		if !q.Sees(e) {
			continue
		}
		out.Environments[e] = TotalsOf(c)
		if q.Environment == "" || q.Environment == e {
			total.Add(c)
		}
	}
	out.Total = TotalsOf(total)
	out.Series, err = s.summed(ctx, SeriesQuery{Kind: q.Kind, Subject: q.Subject, Range: q.Range, Since: since}, q.Series)
	return out, err
}

// summed is the summed series of envs, in time order.
func (s *Store) summed(ctx context.Context, q SeriesQuery, envs []string) ([]TrafficPoint, error) {
	points := map[time.Time]*Counts{}
	var order []time.Time
	for _, e := range envs {
		q.Environment = e
		series, err := s.Series(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, p := range series {
			if points[p.At] == nil {
				points[p.At] = &Counts{}
				order = append(order, p.At)
			}
			points[p.At].Add(p.Counts)
		}
	}
	slices.SortFunc(order, time.Time.Compare)
	out := make([]TrafficPoint, 0, len(order))
	for _, at := range order {
		out = append(out, TrafficPoint{At: at, Totals: TotalsOf(*points[at])})
	}
	return out, nil
}
