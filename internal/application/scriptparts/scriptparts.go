// Package scriptparts describes an application's script parts as
// manage_application get answers them (#2983): each one's name and newest
// saved version, the version each environment's release pins, and what
// starts it.
package scriptparts

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appdiagram"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The kinds of handler a view lists.
const (
	HandlerSchedule = "schedule"
	HandlerEndpoint = "endpoint"
	HandlerWebhook  = "webhook"
)

// The states a script part is read in.
const (
	StateOK      = "ok"
	StateDeleted = "deleted"
	// StateUnreadable is a script the platform could not read just now, which
	// says nothing of whether it is there (#3584).
	StateUnreadable = "unreadable"
)

// Current is the key a release pin is listed under for an application that
// keeps no environments of its own: the release in force.
const Current = "current"

// Handler is one thing that starts a script part: a schedule (its cron and
// the environment its fires run in), an endpoint (its name and path) or a
// webhook source.
type Handler struct {
	Kind        string `json:"kind" example:"schedule"`
	CronSpec    string `json:"cron_spec,omitempty" example:"0 2 * * *"`
	Timezone    string `json:"timezone,omitempty" example:"UTC"`
	Endpoint    string `json:"endpoint,omitempty" example:"orders"`
	Path        string `json:"path,omitempty" example:"/orders/{id}"`
	Source      string `json:"source,omitempty" example:"stripe"`
	Environment string `json:"environment,omitempty" example:"prod"`
	Enabled     bool   `json:"enabled"`
}

// View is one script part: the name and newest saved version the portal's
// Parts card shows, the version each environment's release pins, and its
// handlers. A part that cannot be read carries its id, its state and the
// reason.
type View struct {
	ID            string         `json:"id" example:"5b0c..."`
	State         string         `json:"state" enums:"ok,deleted,unreadable" example:"ok"`
	Reason        string         `json:"reason,omitempty"`
	Name          string         `json:"name,omitempty" example:"Nightly order sync"`
	LatestVersion *int           `json:"latest_version"`
	Pinned        map[string]int `json:"pinned"`
	Handlers      []Handler      `json:"handlers"`
}

// Schedules reads a script's schedules.
type Schedules interface {
	ListSchedules(ctx context.Context, filter script.ScheduleFilter) ([]script.Schedule, error)
}

// Deps is what a view reads. Release and Script are required, and Script
// refuses a script that is not there; a nil
// Schedules, Bindings or EventSources lists none of that kind.
type Deps struct {
	Release      func(ctx context.Context, applicationID string, number int) (*application.Release, error)
	Script       func(ctx context.Context, id string) (*script.Script, error)
	Schedules    Schedules
	Bindings     func(ctx context.Context, scriptID string) ([]appdiagram.Binding, error)
	EventSources func(ctx context.Context, scriptID string) []string
}

// Name is what a script is called on a page: its display name, else its name.
func Name(sc *script.Script) string {
	if sc.DisplayName != "" {
		return sc.DisplayName
	}
	return sc.Name
}

// Views describes every script part of a.
func Views(ctx context.Context, a *application.Application, d Deps) []View {
	pins := PinsByEnvironment(ctx, a, d.Release)
	out := []View{}
	for _, p := range a.Parts {
		if p.Kind != application.KindScript {
			continue
		}
		v := View{ID: p.ID, State: StateOK, Pinned: map[string]int{}, Handlers: []Handler{}}
		for env, byPart := range pins {
			if n, ok := byPart[p.ID]; ok {
				v.Pinned[env] = n
			}
		}
		sc, err := d.Script(ctx, p.ID)
		if err != nil {
			v.State, v.Reason = StateUnreadable, "the script could not be read; try again"
			if _, gone := errors.AsType[*application.RefusedError](err); gone {
				v.State, v.Reason = StateDeleted, "the script no longer exists"
			}
			out = append(out, v)
			continue
		}
		v.Name = Name(sc)
		v.LatestVersion = new(sc.Version)
		v.Handlers = handlers(ctx, d, sc.ID)
		out = append(out, v)
	}
	return out
}

// PinsByEnvironment is each environment's release pins, by part id, under
// Current for an application with no environments. Each release is read once.
func PinsByEnvironment(ctx context.Context, a *application.Application,
	release func(ctx context.Context, applicationID string, number int) (*application.Release, error),
) map[string]map[string]int {
	releases := map[string]int{}
	for _, e := range a.Environments {
		if e.Release > 0 {
			releases[e.Name] = e.Release
		}
	}
	if len(a.Environments) == 0 && a.CurrentRelease > 0 {
		releases[Current] = a.CurrentRelease
	}
	out := map[string]map[string]int{}
	read := map[int]map[string]int{}
	for env, n := range releases {
		byPart, ok := read[n]
		if !ok {
			byPart = scriptPins(ctx, a.ID, n, release)
			read[n] = byPart
		}
		out[env] = byPart
	}
	return out
}

// scriptPins is the version one release pins for each script part; none when
// the release cannot be read.
func scriptPins(ctx context.Context, applicationID string, n int,
	release func(ctx context.Context, applicationID string, number int) (*application.Release, error),
) map[string]int {
	byPart := map[string]int{}
	rel, err := release(ctx, applicationID, n)
	if err != nil || rel == nil {
		return byPart
	}
	for _, pin := range rel.Pins {
		if pin.Kind == application.KindScript {
			byPart[pin.PartID] = pin.Version
		}
	}
	return byPart
}

// handlers is what starts a script: its schedules, its endpoints and the
// webhook sources it runs for.
func handlers(ctx context.Context, d Deps, scriptID string) []Handler {
	out := []Handler{}
	if d.Schedules != nil {
		if schedules, err := d.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptID: scriptID}); err == nil {
			for _, sc := range schedules {
				out = append(out, Handler{Kind: HandlerSchedule, CronSpec: sc.CronSpec, Timezone: sc.Timezone, Environment: sc.Environment, Enabled: sc.Enabled})
			}
		}
	}
	if d.Bindings != nil {
		if bindings, err := d.Bindings(ctx, scriptID); err == nil {
			for _, b := range bindings {
				out = append(out, Handler{Kind: HandlerEndpoint, Endpoint: b.Name, Path: b.Path, Enabled: b.Enabled})
			}
		}
	}
	if d.EventSources != nil {
		for _, src := range d.EventSources(ctx, scriptID) {
			out = append(out, Handler{Kind: HandlerWebhook, Source: src, Enabled: true})
		}
	}
	return out
}
