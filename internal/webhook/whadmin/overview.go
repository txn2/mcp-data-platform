package whadmin

import (
	"cmp"
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// Health is a source's overall state on the overview of every source (#1979).
type Health string

// The states a source can be in. When more than one applies, the first in
// this order is reported: Disabled, Failing, Silent, Receiving. A disabled
// source receives nothing by choice, so neither its silence nor its windows
// are news; a failing source is losing data it did receive, which outranks
// silence; a source that is neither is receiving.
const (
	// HealthDisabled is a source an administrator turned off.
	HealthDisabled Health = "disabled"
	// HealthFailing is a source with one or more windows whose last
	// compaction failed.
	HealthFailing Health = "failing"
	// HealthSilent is an enabled source that received no event in the last
	// SilentAfter, including one that never received any. A sender that
	// stops produces no error on the receiving side, so this is how it shows.
	HealthSilent Health = "silent"
	// HealthReceiving is an enabled source that received an event within
	// SilentAfter and has no failing window.
	HealthReceiving Health = "receiving"
)

// SilentAfter is how long an enabled source may go without an event before
// it is reported silent.
const SilentAfter = 24 * time.Hour

// HealthOf is a source's health at now, from its summary.
func HealthOf(src whsource.Source, sum whstore.Summary, now time.Time) Health {
	switch {
	case !src.Enabled:
		return HealthDisabled
	case sum.Failing > 0:
		return HealthFailing
	case sum.LastSegmentAt == nil || now.Sub(*sum.LastSegmentAt) > SilentAfter:
		return HealthSilent
	default:
		return HealthReceiving
	}
}

// SourceOverview is one source on the overview: its settings, its health and
// its summary.
type SourceOverview struct {
	Source  whsource.Source
	Health  Health
	Summary whstore.Summary
}

// Overview is the status of every source at Now, the request series from
// Since in buckets of Step, the newest rejections of every source, and every
// receiver's spool.
type Overview struct {
	Now        time.Time
	Since      time.Time
	Until      time.Time
	Step       time.Duration
	Sources    []SourceOverview
	Volume     []whstore.VolumePoint
	Rejections []whstore.Rejection
	Spools     []SpoolOverview
	// Telemetry is the history charted over the span (#2150), and
	// MemoryLimit the memory this replica may use, zero when it has no
	// limit, which the largest window is set against.
	Telemetry   whstore.Telemetry
	MemoryLimit int64
}

// Span is the stretch of time an overview's series covers: the last Back
// before now, or From until Until when Back is zero; in buckets of Step.
type Span struct {
	Back        time.Duration
	From, Until time.Time
	Step        time.Duration
}

// SpoolStale is how long a receiver may go without reporting its spool before
// it is shown as not reporting: many times the stats flush it reports on.
const SpoolStale = 2 * time.Minute

// SpoolOverview is one receiver's spool (#2121): what it last reported, and
// whether it still reports. A receiver that stopped with events waiting is
// shown that way, since they are drained only when it, or a replica given its
// volume, starts again.
type SpoolOverview struct {
	State     whstore.SpoolState
	Reporting bool
}

// Overview reads the status of every source, or of the source named when
// source is not empty, in one pass: the sources, ordered by name, each with
// its health; the request series over span before now in buckets of step;
// and the newest rejections within that span. A source named that does not
// exist is ErrNotFound.
func (s *Service) Overview(ctx context.Context, source string, span Span) (Overview, error) {
	list, err := s.sourcesNamed(ctx, source)
	if err != nil {
		return Overview{}, err
	}
	now := s.deps.Now().UTC()
	ov, err := s.deps.Windows.Overview(ctx, source, now, span.at(now))
	if err != nil {
		return Overview{}, fmt.Errorf("reading webhook overview: %w", err)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	out := Overview{
		Now: now, Since: ov.Since, Until: cmp.Or(ov.Until, now), Step: span.Step,
		Sources:    sourceOverviews(list, ov.Summaries, now),
		Volume:     nonNil(ov.Volume),
		Rejections: nonNil(ov.Rejections),
		Telemetry:  ov.Telemetry,
	}
	if s.deps.MemoryLimit != nil {
		out.MemoryLimit = s.deps.MemoryLimit()
	}
	if out.Spools, err = s.spoolOverviews(ctx, now); err != nil {
		return Overview{}, err
	}
	return out, nil
}

// SourcesHealth reads every source's health, or the source named when source
// is not empty, ordered by name, from the window aggregates alone: no request
// counts, series, rejections, spools or telemetry are read (#3098). Each
// source's health is the one Overview reports. A source named that does not
// exist is ErrNotFound.
func (s *Service) SourcesHealth(ctx context.Context, source string) ([]SourceOverview, error) {
	list, err := s.sourcesNamed(ctx, source)
	if err != nil {
		return nil, err
	}
	now := s.deps.Now().UTC()
	summaries, err := s.deps.Windows.Health(ctx, source, now)
	if err != nil {
		return nil, fmt.Errorf("reading webhook source health: %w", err)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return sourceOverviews(list, summaries, now), nil
}

// sourcesNamed is every source, or the source named when source is not
// empty; a source named that does not exist is ErrNotFound.
func (s *Service) sourcesNamed(ctx context.Context, source string) ([]whsource.Source, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	if source == "" {
		return list, nil
	}
	list = only(list, source)
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return list, nil
}

// at is the span as the store reads it at now. A span back from now has no
// upper bound, so a row written by another replica a moment after now is not
// left out.
func (sp Span) at(now time.Time) whstore.Span {
	if sp.Back > 0 {
		return whstore.Span{Since: now.Add(-sp.Back), Step: sp.Step}
	}
	return whstore.Span{Since: sp.From, Until: sp.Until, Step: sp.Step}
}

// sourceOverviews is each source of list with its summary and health at now;
// a source with no summary has empty counts.
func sourceOverviews(list []whsource.Source, summaries map[string]whstore.Summary, now time.Time) []SourceOverview {
	out := make([]SourceOverview, 0, len(list))
	for _, src := range list {
		sum, ok := summaries[src.Name]
		if !ok {
			sum = whstore.Summary{LastHour: map[string]int64{}, LastDay: map[string]int64{}}
		}
		out = append(out, SourceOverview{Source: src, Health: HealthOf(src, sum, now), Summary: sum})
	}
	return out
}

// spoolOverviews is every receiver's spool, each marked reporting when it
// reported within SpoolStale of now.
func (s *Service) spoolOverviews(ctx context.Context, now time.Time) ([]SpoolOverview, error) {
	spools, err := s.deps.Windows.SpoolStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading webhook spool states: %w", err)
	}
	out := make([]SpoolOverview, 0, len(spools))
	for _, st := range spools {
		out = append(out, SpoolOverview{State: st, Reporting: now.Sub(st.UpdatedAt) <= SpoolStale})
	}
	return out, nil
}

// only returns the source of list named name, if there is one.
func only(list []whsource.Source, name string) []whsource.Source {
	for _, src := range list {
		if src.Name == name {
			return []whsource.Source{src}
		}
	}
	return nil
}

// nonNil returns list, or an empty list in place of nil, so a response
// renders it as [].
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
