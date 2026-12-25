package platformstate

import (
	"context"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// Dependency is a system the platform depends on.
type Dependency struct {
	Name string
	Up   bool
	// Since is when this copy of the platform found it to answer, or not to.
	Since time.Time
}

// changed keeps when a dependency began to answer, or stopped. s.mu is held.
func (s *Sampler) changed(now []observability.DependencySample) {
	before := make(map[string]bool, len(s.last.Dependencies))
	for _, d := range s.last.Dependencies {
		before[d.Dependency] = d.Up
	}
	since := make(map[string]time.Time, len(now))
	for _, d := range now {
		at, known := s.since[d.Dependency]
		if !known || before[d.Dependency] != d.Up {
			at = s.now()
		}
		since[d.Dependency] = at
	}
	s.since = since
}

// Dependencies are the systems that are set up, each as it was found within
// the last interval. The first reading waits for the first answers.
func (s *Sampler) Dependencies(ctx context.Context) []Dependency {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	stale, never, done := s.now().Sub(s.at) >= s.deps.Interval, s.at.IsZero(), s.done
	s.mu.Unlock()
	if stale {
		s.kick()
		s.mu.Lock()
		done = s.done
		s.mu.Unlock()
	}
	if never && done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return nil
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Dependency, 0, len(s.last.Dependencies))
	for _, d := range s.last.Dependencies {
		out = append(out, Dependency{Name: d.Dependency, Up: d.Up, Since: s.since[d.Dependency]})
	}
	return out
}
