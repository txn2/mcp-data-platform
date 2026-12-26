package whalert

import (
	"context"
	"maps"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// State is where the webhook conditions stand now, beside their levels
// (#3515).
type State struct {
	// Now is the worst reading of each condition by the name its levels have
	// in the settings; a condition of a source is "defaults.<name>".
	Now levelalert.Readings `json:"now"`
	// Sources is every source and what counts for it alone.
	Sources []SourceState `json:"sources"`
	// Gone are the sources with their own levels that do not exist any more.
	Gone []string `json:"gone"`
}

// SourceState is one source.
type SourceState struct {
	Name    string `json:"name" example:"new-orders"`
	Enabled bool   `json:"enabled"`
	// Received is whether an event ever arrived. Nobody is told that a source
	// is quiet which never received one.
	Received bool `json:"received"`
	// OwnLevels is whether the settings name levels for it, and Watched
	// whether people are told when it goes quiet.
	OwnLevels bool `json:"own_levels"`
	Watched   bool `json:"watched"`
	// Now is each condition of the source by the name its levels have.
	Now levelalert.Readings `json:"now"`
}

// State reads what the conditions compare now, under the settings in force.
func (s *Service) State(ctx context.Context) (State, error) {
	view, err := Read(ctx, s.d.Settings)
	if err != nil {
		return State{}, err
	}
	r, err := s.readings(ctx, view.Settings)
	if err != nil {
		return State{}, err
	}
	return stateOf(view.Settings, r), nil
}

func stateOf(settings Settings, r Readings) State {
	out := State{Now: levelalert.Readings{}, Sources: []SourceState{}, Gone: []string{}}
	for _, sp := range r.Spools {
		if r.Now.Sub(sp.UpdatedAt) <= spoolStale {
			spoolReadings(out.Now, sp, r)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.Sources)) {
		_, own := settings.Sources[name]
		rules := settings.RulesFor(name)
		src := SourceState{
			Name: name, Enabled: r.Sources[name], OwnLevels: own,
			Watched: rules.SilentAfterMinutes != nil && *rules.SilentAfterMinutes > 0, Now: levelalert.Readings{},
		}
		if rd := r.PerSource[name]; rd != nil {
			src.Received = rd.LastSegmentAt != nil
			sourceReadings(src.Now, name, rd, r)
		}
		if src.Enabled {
			for condition, reading := range src.Now {
				out.Now.Add("defaults."+condition, reading, false)
			}
		}
		out.Sources = append(out.Sources, src)
	}
	for _, name := range slices.Sorted(maps.Keys(settings.Sources)) {
		if _, ok := r.Sources[name]; !ok {
			out.Gone = append(out.Gone, name)
		}
	}
	return out
}

// spoolReadings adds what spoolFindings compares of one server.
func spoolReadings(to levelalert.Readings, sp whstore.SpoolState, r Readings) {
	add := func(name string, value float64, below bool) {
		to.Add(name, levelalert.Reading{Value: value, Of: sp.Replica}, below)
	}
	if sp.MaxBytes > 0 {
		add("spool_fill_percent", percent*float64(sp.Bytes)/float64(sp.MaxBytes), false)
	}
	if sp.MaxAge > 0 {
		var waited float64
		if sp.Oldest != nil {
			waited = percent * r.Now.Sub(*sp.Oldest).Seconds() / sp.MaxAge.Seconds()
		}
		add("spool_age_percent", waited, false)
	}
	add("drain_failures", float64(sp.ConsecutiveFailures), false)
	if sp.FsTotal != nil && sp.FsFree != nil && *sp.FsTotal > 0 {
		add("spool_volume_free_percent", percent*float64(*sp.FsFree)/float64(*sp.FsTotal), true)
	}
}

// sourceReadings adds what sourceFindings compares of one source.
func sourceReadings(to levelalert.Readings, name string, rd *whstore.SourceReadings, r Readings) {
	add := func(condition string, value float64) {
		to.Add(condition, levelalert.Reading{Value: value, Of: name}, false)
	}
	if pct, total := unauthorizedShare(rd, r.Now.Add(-UnauthorizedSpan)); total >= minUnauthorizedRequests {
		add("unauthorized_percent", pct)
	}
	if rd.Ack.Count > 0 {
		add("ack_p99_ms", float64(rd.Ack.P99MS))
	}
	var late float64
	if rd.OldestOwedEnd != nil {
		late = max(0, r.Now.Sub(rd.OldestOwedEnd.Add(r.Grace)).Minutes())
	}
	add("compaction_overdue_minutes", late)
}
