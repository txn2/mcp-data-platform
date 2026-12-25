package appsvc

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appcandidates"
	"github.com/txn2/mcp-data-platform/internal/application/appoutbox"
	"github.com/txn2/mcp-data-platform/internal/application/scriptparts"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The states a part is read in (#2527).
const (
	// PartOK is a part the caller reads.
	PartOK = "ok"
	// PartDeleted is a part whose script, asset or webhook source is gone.
	PartDeleted = "deleted"
	// PartNotVisible is an asset the caller cannot open: its name is not
	// told.
	PartNotVisible = "not_visible"
)

// Schedules reads a script's schedule; script.ErrScheduleNotFound for none.
type Schedules interface {
	ListSchedules(ctx context.Context, filter script.ScheduleFilter) ([]script.Schedule, error)
}

// SourceActivity counts the requests a webhook source accepted since a time.
type SourceActivity interface {
	AcceptedSince(ctx context.Context, name string, since time.Time) (int64, error)
}

// AssetViewer reports whether the caller of a request opens an asset.
type AssetViewer func(ctx context.Context, asset *portaldomain.Asset) bool

// PartSchedule is a script part's schedule, which the page puts in words.
type PartSchedule struct {
	CronSpec string `json:"cron_spec" example:"0 2 * * *"`
	Timezone string `json:"timezone" example:"UTC"`
	Enabled  bool   `json:"enabled" example:"true"`
}

// PartView is one part as an application's page shows it (#2527): its name
// and the facts its description line is built from, never only its id. A
// part the caller cannot open, or one that is gone, carries its state and no
// name.
type PartView struct {
	Kind  string `json:"kind" example:"script"`
	ID    string `json:"id" example:"5b0c..."`
	State string `json:"state" example:"ok"`
	Name  string `json:"name,omitempty" example:"Nightly order sync"`
	// Description is the script's or asset's own description.
	Description string `json:"description,omitempty"`
	// LatestVersion is the script's or asset's newest version; nil for a
	// webhook source and for a part not read.
	LatestVersion *int   `json:"latest_version"`
	OwnerEmail    string `json:"owner_email,omitempty"`
	// Schedules are a script's schedule handlers and EventSources the
	// webhook sources it runs for (#2434); empty for none.
	Schedules    []PartSchedule `json:"schedules,omitempty"`
	EventSources []string       `json:"event_sources,omitempty"`
	// ContentType is an asset's media type.
	ContentType string     `json:"content_type,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	// RequestsLastDay is how many requests a webhook source accepted in the
	// last 24 hours; told to administrators, who manage sources.
	RequestsLastDay *int64 `json:"requests_last_day,omitempty"`
	// Waiting is what a webhook source saved disabled waits for: the outbox
	// table its environment's release creates (#3152); nil for any other.
	Waiting *appoutbox.Wait `json:"waiting,omitempty"`
	AddedBy string          `json:"added_by"`
	AddedAt time.Time       `json:"added_at"`
}

// Describe reads each of an application's parts for the actor: a script
// (whose definition everyone signed in reads), an asset only when view says
// the caller opens it, and a webhook source by its name.
func (s *Service) Describe(ctx context.Context, actor application.Actor, parts []application.Part, view AssetViewer) []PartView {
	out := make([]PartView, len(parts))
	reads := errgroup.Group{}
	reads.SetLimit(partsAtOnce)
	for i, p := range parts {
		out[i] = PartView{Kind: p.Kind, ID: p.ID, State: PartOK, AddedBy: p.AddedBy, AddedAt: p.AddedAt}
		reads.Go(func() error {
			s.fill(ctx, actor, &out[i], view)
			return nil
		})
	}
	_ = reads.Wait() // a part that cannot be read says so in its own row
	return out
}

// partsAtOnce is how many parts are read together (#3373).
const partsAtOnce = 4

// fill reads what a page shows of one part, by its kind.
func (s *Service) fill(ctx context.Context, actor application.Actor, v *PartView, view AssetViewer) {
	switch v.Kind {
	case application.KindScript:
		s.describeScript(ctx, v)
	case application.KindAsset:
		s.describeAsset(ctx, actor, v, view)
	case application.KindSource:
		s.describeSource(ctx, actor, v)
	case application.KindSchema, application.KindSite:
		v.Name = v.ID
	}
}

func (s *Service) describeScript(ctx context.Context, v *PartView) {
	sc, err := s.script(ctx, v.ID)
	if err != nil {
		// A script that could not be read just now has no version here, and
		// is not said to be deleted (#3584).
		if _, gone := errors.AsType[*RefusedError](err); gone {
			v.State = PartDeleted
		}
		return
	}
	v.Name, v.Description, v.OwnerEmail = scriptparts.Name(sc), sc.Description, sc.OwnerEmail
	v.EventSources = s.eventSources(ctx, sc.ID)
	v.LatestVersion = new(sc.Version)
	updated := sc.UpdatedAt
	v.UpdatedAt = &updated
	if s.Schedules == nil {
		return
	}
	if schedules, err := s.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptID: sc.ID}); err == nil {
		for _, sched := range schedules {
			v.Schedules = append(v.Schedules, PartSchedule{CronSpec: sched.CronSpec, Timezone: sched.Timezone, Enabled: sched.Enabled})
		}
	}
}

// eventSources is the webhook sources a script runs for: those of its
// webhook handlers that are on, since a handler turned off runs nothing.
// None when the service reads no webhook handlers.
func (s *Service) eventSources(ctx context.Context, scriptID string) []string {
	if s.Webhooks == nil {
		return nil
	}
	held, err := s.Webhooks.Handlers(ctx, scriptevents.HandlerFilter{ScriptIDs: []string{scriptID}})
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(held))
	for _, h := range held {
		if h.Enabled {
			out = append(out, h.Source)
		}
	}
	return out
}

func (s *Service) describeAsset(ctx context.Context, actor application.Actor, v *PartView, view AssetViewer) {
	as, err := s.asset(ctx, v.ID)
	if err != nil {
		v.State = PartDeleted
		return
	}
	if !actor.Admin && (view == nil || !view(ctx, as)) {
		v.State = PartNotVisible
		return
	}
	v.Name, v.Description, v.OwnerEmail, v.ContentType = as.Name, as.Description, as.OwnerEmail, as.ContentType
	v.LatestVersion = new(as.CurrentVersion)
	updated := as.UpdatedAt
	v.UpdatedAt = &updated
}

func (s *Service) describeSource(ctx context.Context, actor application.Actor, v *PartView) {
	if s.Sources != nil {
		if ok, err := s.Sources.Exists(ctx, v.ID); err == nil && !ok {
			v.State = PartDeleted
			return
		}
	}
	v.Name = v.ID
	if !actor.Admin || s.Activity == nil {
		return
	}
	if n, err := s.Activity.AcceptedSince(ctx, v.ID, time.Now().Add(-24*time.Hour)); err == nil {
		v.RequestsLastDay = &n
	}
}

// MarkWaiting fills each webhook source part of a that waits for its outbox
// table with what it waits for (#3152).
func (s *Service) MarkWaiting(ctx context.Context, a *application.Application, parts []PartView) []PartView {
	waits := appoutbox.Waits(ctx, s.Outboxes, a, func(e *application.Environment) string { return application.EnvironmentSchema(a, e) })
	for i := range parts {
		if parts[i].Kind == application.KindSource {
			parts[i].Waiting = waits[parts[i].ID]
		}
	}
	return parts
}

// FindCandidates lists the parts the actor may add to an application whose
// name matches query, by the rules AddPart applies (appcandidates).
func (s *Service) FindCandidates(ctx context.Context, actor application.Actor, ref, query, kind string) (*appcandidates.Candidates, error) {
	a, err := s.editable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	var sites appcandidates.SiteLister
	if s.Sites != nil {
		sites = s.Sites
	}
	return appcandidates.Finder{Lister: s.Lister, Sites: sites, Apps: s.Store.List}.Find(ctx, actor, a.ID, query, kind)
}
