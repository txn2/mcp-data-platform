package scriptparts

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appdiagram"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type releases map[int]*application.Release

func (r releases) read(_ context.Context, _ string, n int) (*application.Release, error) {
	if rel, ok := r[n]; ok {
		return rel, nil
	}
	return nil, errors.New("no such release")
}

// TestPinsByEnvironment reads each environment's release once, and lists
// nothing for an environment with no release.
func TestPinsByEnvironment(t *testing.T) {
	reads := 0
	rel := releases{1: {Pins: []application.Pin{{Kind: application.KindScript, PartID: "s1", Version: 3}, {Kind: application.KindAsset, PartID: "a1", Version: 1}}}}
	count := func(ctx context.Context, id string, n int) (*application.Release, error) {
		reads++
		return rel.read(ctx, id, n)
	}
	a := &application.Application{Environments: []application.Environment{{Name: "dev", Release: 1}, {Name: "prod", Release: 1}, {Name: "qa"}}}
	pins := PinsByEnvironment(context.Background(), a, count)
	assert.Equal(t, map[string]int{"s1": 3}, pins["dev"])
	assert.Equal(t, map[string]int{"s1": 3}, pins["prod"])
	assert.NotContains(t, pins, "qa")
	assert.Equal(t, 1, reads, "one read per release")

	none := &application.Application{CurrentRelease: 1}
	assert.Equal(t, map[string]int{"s1": 3}, PinsByEnvironment(context.Background(), none, rel.read)[Current])
}

// TestViews_WithNoHandlerReaders lists a script with no handlers, and a
// script that cannot be read with its reason.
func TestViews_WithNoHandlerReaders(t *testing.T) {
	a := &application.Application{Parts: []application.Part{{Kind: application.KindScript, ID: "s1"}, {Kind: application.KindScript, ID: "gone"}, {Kind: application.KindScript, ID: "unread"}, {Kind: application.KindAsset, ID: "a1"}}}
	d := Deps{Release: releases{}.read, Script: func(_ context.Context, id string) (*script.Script, error) {
		if id == "s1" {
			return &script.Script{ID: "s1", Name: "sync", DisplayName: "Order sync", Version: 4}, nil
		}
		if id == "gone" {
			return nil, &application.RefusedError{Msg: "no script with id"}
		}
		return nil, errors.New("dial tcp 10.0.0.7:5432")
	}}
	views := Views(context.Background(), a, d)
	assert.Len(t, views, 3)
	assert.Equal(t, "Order sync", views[0].Name)
	assert.Equal(t, 4, *views[0].LatestVersion)
	assert.Equal(t, []Handler{}, views[0].Handlers)
	assert.Equal(t, map[string]int{}, views[0].Pinned)
	assert.Equal(t, StateDeleted, views[1].State)
	assert.Equal(t, StateUnreadable, views[2].State, "a database that did not answer deleted nothing")
	assert.NotContains(t, views[2].Reason, "10.0.0.7")
	assert.Equal(t, "sync", Name(&script.Script{Name: "sync"}))
}

type schedules []script.Schedule

func (s schedules) ListSchedules(context.Context, script.ScheduleFilter) ([]script.Schedule, error) {
	return s, nil
}

// TestViews_ListsEachKindOfHandler names a script's schedules, endpoints and
// webhook sources, and lists none of a kind whose read fails.
func TestViews_ListsEachKindOfHandler(t *testing.T) {
	a := &application.Application{Parts: []application.Part{{Kind: application.KindScript, ID: "s1"}}}
	d := Deps{
		Release: releases{}.read,
		Script: func(context.Context, string) (*script.Script, error) {
			return &script.Script{ID: "s1", Name: "sync", Version: 1}, nil
		},
		Schedules: schedules{{CronSpec: "0 2 * * *", Timezone: "UTC", Environment: "prod", Enabled: true}},
		Bindings: func(context.Context, string) ([]appdiagram.Binding, error) {
			return []appdiagram.Binding{{Name: "orders", Path: "/{id}", Enabled: true}}, nil
		},
		EventSources: func(context.Context, string) []string { return []string{"stripe"} },
	}
	assert.Equal(t, []Handler{
		{Kind: HandlerSchedule, CronSpec: "0 2 * * *", Timezone: "UTC", Environment: "prod", Enabled: true},
		{Kind: HandlerEndpoint, Endpoint: "orders", Path: "/{id}", Enabled: true},
		{Kind: HandlerWebhook, Source: "stripe", Enabled: true},
	}, Views(context.Background(), a, d)[0].Handlers)

	d.Bindings = func(context.Context, string) ([]appdiagram.Binding, error) { return nil, errors.New("down") }
	d.Schedules, d.EventSources = nil, nil
	assert.Equal(t, []Handler{}, Views(context.Background(), a, d)[0].Handlers)
}
