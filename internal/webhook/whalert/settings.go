// Package whalert routes the webhook receiver's conditions that end in lost or
// late data to notification channels, at a warning and a critical level
// (#2149): the spool filling or holding events too long, the drain failing, a
// replica holding events that stopped reporting, refusals, unauthorized
// requests, slow acknowledgements, compaction failing or behind, a source gone
// silent, and the spool volume running out of space. A sender does not wait,
// so these are told to someone as they happen rather than found on the page.
package whalert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// SettingsSection is the platform_settings section holding the settings. It
// is a stored key.
const SettingsSection = "webhook_alert"

// The defaults a deployment starts with, before an administrator writes any.
const (
	// defaultSpoolFillWarning and defaultSpoolFillCritical are the spool's
	// fill, in percent of max_bytes.
	defaultSpoolFillWarning  = 50
	defaultSpoolFillCritical = 80
	// defaultSpoolAgeWarning and defaultSpoolAgeCritical are the oldest
	// event's age, in percent of max_age.
	defaultSpoolAgeWarning  = 25
	defaultSpoolAgeCritical = 60
	// defaultDrainFailuresWarning and defaultDrainFailuresCritical are drains
	// failed in a row.
	defaultDrainFailuresWarning  = 3
	defaultDrainFailuresCritical = 10
	// defaultDrainFailingMinutes is how long a failure streak lasts before it
	// is critical.
	defaultDrainFailingMinutes = 5
	// defaultNotReportingSeconds is how long a replica holding events may go
	// without reporting.
	defaultNotReportingSeconds = 120
	// defaultVolumeFreeWarning and defaultVolumeFreeCritical are the spool
	// volume's free space, in percent.
	defaultVolumeFreeWarning  = 25
	defaultVolumeFreeCritical = 10
	// defaultRefusalMinutes is the span refusals are judged over.
	defaultRefusalMinutes = 5
	// defaultUnauthorizedWarning is the unauthorized share, in percent.
	defaultUnauthorizedWarning = 10
	// defaultAckP99Warning and defaultAckP99Critical are the acknowledgement
	// p99, in milliseconds.
	defaultAckP99Warning  = 1000
	defaultAckP99Critical = 5000
	// defaultCompactionOverdueWarning and defaultCompactionOverdueCritical are
	// the minutes the oldest owed window has waited past its end and grace.
	defaultCompactionOverdueWarning  = 1
	defaultCompactionOverdueCritical = 30
	// maxRefusalMinutes is the longest span refusals may be judged over.
	maxRefusalMinutes = 60
	// The most a level may be saved as (#3515): attempts in a row, milliseconds,
	// and minutes a week, a day and 90 days long.
	maxDrainFailures     = 10_000
	maxAckMS             = 600_000
	maxCompactionMinutes = 7 * 24 * 60
	maxFailingMinutes    = 24 * 60
	maxNotReporting      = 24 * 60 * 60
	maxSilentMinutes     = 90 * 24 * 60
)

// Settings is the configuration: who is told, and each condition's
// thresholds. A zero threshold is off.
type Settings struct {
	// Recipients is who the webhook alerts are sent to (#2909): people,
	// each member of a persona, and channels.
	Recipients notification.Routing `json:"recipients"`
	// SpoolFillPercent is a replica's spool bytes as a percent of its
	// max_bytes.
	SpoolFillPercent levelalert.Thresholds `json:"spool_fill_percent"`
	// SpoolAgePercent is the oldest event waiting as a percent of max_age.
	SpoolAgePercent levelalert.Thresholds `json:"spool_age_percent"`
	// DrainFailures is how many drains in a row have failed; a streak
	// longer than DrainFailingMinutes is critical however many it counts.
	DrainFailures       levelalert.Thresholds `json:"drain_failures"`
	DrainFailingMinutes float64               `json:"drain_failing_minutes"`
	// NotReportingSeconds is how long a replica whose spool holds events
	// may go without reporting before it is critical.
	NotReportingSeconds float64 `json:"not_reporting_seconds"`
	// SpoolVolumeFreePercent is the free space left on the volume a spool
	// is on.
	SpoolVolumeFreePercent levelalert.Thresholds `json:"spool_volume_free_percent"`
	// Sources holds the per-source conditions: the defaults every source is
	// judged by, and any source's own.
	Defaults SourceRules            `json:"defaults"`
	Sources  map[string]SourceRules `json:"sources"`
}

// SourceRules are the conditions judged per source.
type SourceRules struct {
	// RefusalMinutes is the span refusals (spool_full, write_failed,
	// buffer_full) are judged over: any in it is a warning, one in every
	// minute of it is critical. Zero is off.
	RefusalMinutes *int `json:"refusal_minutes,omitempty"`
	// UnauthorizedPercent is the share of the source's requests over the
	// last 15 minutes that were refused as unauthorized.
	UnauthorizedPercent *levelalert.Thresholds `json:"unauthorized_percent,omitempty"`
	// AckP99MS is the 99th percentile acknowledgement over the last five
	// minutes, in milliseconds.
	AckP99MS *levelalert.Thresholds `json:"ack_p99_ms,omitempty"`
	// CompactionOverdueMinutes is how long past its end and the compactor's
	// grace the oldest window owed a compaction has waited.
	CompactionOverdueMinutes *levelalert.Thresholds `json:"compaction_overdue_minutes,omitempty"`
	// SilentAfterMinutes, when set, warns once the source has written no
	// segment for that long. Off unless a source opts in.
	SilentAfterMinutes *int `json:"silent_after_minutes,omitempty"`
}

// Defaults is the configuration before an administrator writes any.
func Defaults() Settings {
	refusal, silent := defaultRefusalMinutes, 0
	return Settings{
		Recipients:             notification.Routing{}.Normalized(),
		SpoolFillPercent:       levelalert.Thresholds{Warning: defaultSpoolFillWarning, Critical: defaultSpoolFillCritical},
		SpoolAgePercent:        levelalert.Thresholds{Warning: defaultSpoolAgeWarning, Critical: defaultSpoolAgeCritical},
		DrainFailures:          levelalert.Thresholds{Warning: defaultDrainFailuresWarning, Critical: defaultDrainFailuresCritical},
		DrainFailingMinutes:    defaultDrainFailingMinutes,
		NotReportingSeconds:    defaultNotReportingSeconds,
		SpoolVolumeFreePercent: levelalert.Thresholds{Warning: defaultVolumeFreeWarning, Critical: defaultVolumeFreeCritical, Below: true},
		Defaults: SourceRules{
			RefusalMinutes:           &refusal,
			UnauthorizedPercent:      &levelalert.Thresholds{Warning: defaultUnauthorizedWarning},
			AckP99MS:                 &levelalert.Thresholds{Warning: defaultAckP99Warning, Critical: defaultAckP99Critical},
			CompactionOverdueMinutes: &levelalert.Thresholds{Warning: defaultCompactionOverdueWarning, Critical: defaultCompactionOverdueCritical},
			SilentAfterMinutes:       &silent,
		},
		Sources: map[string]SourceRules{},
	}
}

// normalized fills what a stored value leaves out from the defaults and marks
// the free-space thresholds lower-is-worse.
func (s Settings) normalized() Settings {
	d := Defaults()
	s.Recipients = s.Recipients.Normalized()
	if s.Sources == nil {
		s.Sources = map[string]SourceRules{}
	}
	s.Defaults = s.Defaults.over(d.Defaults)
	s.SpoolVolumeFreePercent.Below = true
	return s
}

// over is r with each rule it leaves unset taken from base.
func (r SourceRules) over(base SourceRules) SourceRules {
	if r.RefusalMinutes == nil {
		r.RefusalMinutes = base.RefusalMinutes
	}
	if r.UnauthorizedPercent == nil {
		r.UnauthorizedPercent = base.UnauthorizedPercent
	}
	if r.AckP99MS == nil {
		r.AckP99MS = base.AckP99MS
	}
	if r.CompactionOverdueMinutes == nil {
		r.CompactionOverdueMinutes = base.CompactionOverdueMinutes
	}
	if r.SilentAfterMinutes == nil {
		r.SilentAfterMinutes = base.SilentAfterMinutes
	}
	return r
}

// RulesFor is the rules source is judged by: its own over the defaults.
func (s Settings) RulesFor(source string) SourceRules {
	n := s.normalized()
	return n.Sources[source].over(n.Defaults)
}

// Input is the write shape. An absent field keeps the stored value; Sources,
// when present, replaces every source's rules.
type Input struct {
	Recipients             *notification.RoutingInput `json:"recipients,omitempty"`
	SpoolFillPercent       *levelalert.Thresholds     `json:"spool_fill_percent,omitempty"`
	SpoolAgePercent        *levelalert.Thresholds     `json:"spool_age_percent,omitempty"`
	DrainFailures          *levelalert.Thresholds     `json:"drain_failures,omitempty"`
	DrainFailingMinutes    *float64                   `json:"drain_failing_minutes,omitempty"`
	NotReportingSeconds    *float64                   `json:"not_reporting_seconds,omitempty"`
	SpoolVolumeFreePercent *levelalert.Thresholds     `json:"spool_volume_free_percent,omitempty"`
	Defaults               *SourceRules               `json:"defaults,omitempty"`
	Sources                *map[string]SourceRules    `json:"sources,omitempty"`
}

// Apply returns stored with in written over it, or why in is invalid.
func (in Input) Apply(stored Settings) (Settings, error) {
	out := stored.normalized()
	recipients, err := in.Recipients.Apply(out.Recipients)
	if err != nil {
		return out, err
	}
	out.Recipients = recipients
	if err := applyThresholds(in, &out); err != nil {
		return out, err
	}
	if err := applyDurations(in, &out); err != nil {
		return out, err
	}
	if in.Defaults != nil {
		if err := in.Defaults.validate("defaults", out.Defaults); err != nil {
			return out, err
		}
		out.Defaults = *in.Defaults
	}
	if in.Sources != nil {
		sources, err := validSources(*in.Sources, out.Sources)
		if err != nil {
			return out, err
		}
		out.Sources = sources
	}
	return out.normalized(), nil
}

// applyThresholds writes in's replica thresholds over out, refusing any that
// cannot be judged.
func applyThresholds(in Input, out *Settings) error {
	checks := []struct {
		name string
		in   *levelalert.Thresholds
		dst  *levelalert.Thresholds
		max  float64
		down bool
	}{
		{"spool_fill_percent", in.SpoolFillPercent, &out.SpoolFillPercent, percent, false},
		{"spool_age_percent", in.SpoolAgePercent, &out.SpoolAgePercent, percent, false},
		{"drain_failures", in.DrainFailures, &out.DrainFailures, maxDrainFailures, false},
		{"spool_volume_free_percent", in.SpoolVolumeFreePercent, &out.SpoolVolumeFreePercent, percent, true},
	}
	for _, c := range checks {
		// A level saved before there was a highest one may stay.
		if c.in == nil || *c.in == *c.dst {
			continue
		}
		if err := validThresholds(c.name, *c.in, c.max, c.down); err != nil {
			return err
		}
		*c.dst = *c.in
	}
	return nil
}

// validSources is the per-source rules with their names trimmed, or why one
// cannot be judged.
func validSources(in, saved map[string]SourceRules) (map[string]SourceRules, error) {
	sources := make(map[string]SourceRules, len(in))
	for name, r := range in {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, errors.New("a source's rules name no source")
		}
		if err := r.validate("sources."+name, saved[name]); err != nil {
			return nil, err
		}
		sources[name] = r
	}
	return sources, nil
}

// applyDurations writes in's durations over out, refusing a negative one.
func applyDurations(in Input, out *Settings) error {
	if in.DrainFailingMinutes != nil {
		if v := *in.DrainFailingMinutes; v != out.DrainFailingMinutes && outside(v, maxFailingMinutes) {
			return fmt.Errorf("drain_failing_minutes cannot be negative or more than %d, a day (0 is off)", maxFailingMinutes)
		}
		out.DrainFailingMinutes = *in.DrainFailingMinutes
	}
	if in.NotReportingSeconds != nil {
		if v := *in.NotReportingSeconds; v != out.NotReportingSeconds && outside(v, maxNotReporting) {
			return fmt.Errorf("not_reporting_seconds cannot be negative or more than %d, a day (0 is off)", maxNotReporting)
		}
		out.NotReportingSeconds = *in.NotReportingSeconds
	}
	return nil
}

// validate refuses a source rule set that cannot be judged. A value that is
// saved already may stay.
func (r SourceRules) validate(where string, saved SourceRules) error {
	if v := r.RefusalMinutes; v != nil && outside(float64(*v), maxRefusalMinutes) {
		return fmt.Errorf("invalid %s.refusal_minutes: must be 0 to %d (0 is off)", where, maxRefusalMinutes)
	}
	if v := r.SilentAfterMinutes; v != nil && !same(v, saved.SilentAfterMinutes) && outside(float64(*v), maxSilentMinutes) {
		return fmt.Errorf("invalid %s.silent_after_minutes: cannot be negative or more than %d, 90 days (0 is off)", where, maxSilentMinutes)
	}
	for _, c := range []struct {
		name    string
		in, was *levelalert.Thresholds
		max     float64
	}{
		{"unauthorized_percent", r.UnauthorizedPercent, saved.UnauthorizedPercent, percent},
		{"ack_p99_ms", r.AckP99MS, saved.AckP99MS, maxAckMS},
		{"compaction_overdue_minutes", r.CompactionOverdueMinutes, saved.CompactionOverdueMinutes, maxCompactionMinutes},
	} {
		if c.in == nil || same(c.in, c.was) {
			continue
		}
		if err := validThresholds(where+"."+c.name, *c.in, c.max, false); err != nil {
			return err
		}
	}
	return nil
}

// outside reports whether v is negative or more than most.
func outside(v, most float64) bool { return v < 0 || v > most }

func same[T comparable](a, b *T) bool { return a != nil && b != nil && *a == *b }

// validThresholds refuses a negative threshold, one over limit, and a warning that is not short of its critical.
func validThresholds(name string, t levelalert.Thresholds, limit float64, down bool) error {
	if err := inRange(name, t, limit); err != nil {
		return err
	}
	if t.Warning == 0 || t.Critical == 0 {
		return nil
	}
	if !down && t.Warning >= t.Critical {
		return fmt.Errorf("the %s warning must be below its critical", name)
	}
	if down && t.Warning <= t.Critical {
		return fmt.Errorf("the %s warning must be above its critical", name)
	}
	return nil
}

// inRange refuses a negative threshold and one over limit.
func inRange(name string, t levelalert.Thresholds, limit float64) error {
	for _, v := range []float64{t.Warning, t.Critical} {
		if v < 0 || v > limit {
			return fmt.Errorf("invalid %s thresholds: each is 0 to %.0f (0 is off)", name, limit)
		}
	}
	return nil
}

// SettingsStore reads and writes the section.
type SettingsStore interface {
	Get(ctx context.Context) (settingsjson.Stored[Settings], error)
	Set(ctx context.Context, v Settings, author string) error
	// Change stores what change makes of the stored settings, found false
	// before any are written, with no other change in between.
	Change(ctx context.Context, author string, change func(stored Settings, found bool) (Settings, error)) error
}

// ChangeSource changes the levels of one source and leaves everything else as
// it is stored at that moment. It returns the levels the source had.
func ChangeSource(ctx context.Context, store SettingsStore, source, author string, change func(*SourceRules)) (SourceRules, error) {
	var before SourceRules
	err := store.Change(ctx, author, func(stored Settings, found bool) (Settings, error) {
		next := Defaults()
		if found {
			next = stored.normalized()
		}
		next.Sources = maps.Clone(next.Sources)
		if next.Sources == nil {
			next.Sources = map[string]SourceRules{}
		}
		rules := next.Sources[source]
		before = rules
		change(&rules)
		if rules == (SourceRules{}) {
			delete(next.Sources, source)
		} else {
			next.Sources[source] = rules
		}
		return next, nil
	})
	if err != nil {
		return SourceRules{}, fmt.Errorf("changing the levels of a source: %w", err)
	}
	return before, nil
}

// NewSettingsStore returns the section over db.
func NewSettingsStore(db *sql.DB) SettingsStore {
	return settingsjson.New[Settings](db, SettingsSection)
}

// View is the read shape.
type View struct {
	Settings
	UpdatedBy string `json:"updated_by,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// Read returns the stored settings, or the defaults before any are written.
func Read(ctx context.Context, store SettingsStore) (View, error) {
	got, err := store.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return View{Settings: Defaults()}, nil
	}
	if err != nil {
		return View{}, fmt.Errorf("reading webhook alert settings: %w", err)
	}
	v := View{Settings: got.Value.normalized(), UpdatedBy: got.UpdatedBy}
	if !got.UpdatedAt.IsZero() {
		v.UpdatedAt = got.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	return v, nil
}
