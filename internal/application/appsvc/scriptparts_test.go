package appsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appdiagram"
	"github.com/txn2/mcp-data-platform/internal/application/scriptparts"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
)

// TestStatusOf_DescribesEachScriptPart holds #2983: manage_application get
// answers each script part's name, newest version, the version the release
// pins and its handlers, so an agent needs no call per script.
func TestStatusOf_DescribesEachScriptPart(t *testing.T) {
	svc, store, scripts, _, _ := released(t)
	ctx := context.Background()
	_, err := svc.AddPart(ctx, admin, "shop", application.KindScript, scriptB)
	require.NoError(t, err)
	svc.Schedules = fakeSchedules{scriptA: {{CronSpec: "0 2 * * *", Timezone: "UTC", Environment: "prod", Enabled: true}}}
	svc.Webhooks = fakeWebhooks{byScript: map[string][]scriptevents.Handler{scriptB: {{Source: "stripe", Enabled: true}}}}
	svc.Diagrams.Bindings = func(_ context.Context, id string) ([]appdiagram.Binding, error) {
		if id == scriptB {
			return []appdiagram.Binding{{Name: "orders", Path: "/{id}", Enabled: false}}, nil
		}
		return nil, errors.New("no bindings")
	}
	_, err = svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)
	scripts.scripts[scriptA].Version = 2

	st, err := svc.StatusOf(ctx, "shop")
	require.NoError(t, err)
	require.Len(t, st.ScriptParts, 2)
	byID := map[string]scriptparts.View{}
	for _, p := range st.ScriptParts {
		byID[p.ID] = p
	}
	a := byID[scriptA]
	assert.Equal(t, "shop-api", a.Name)
	assert.Equal(t, 2, *a.LatestVersion)
	assert.Equal(t, map[string]int{scriptparts.Current: 1}, a.Pinned, "the release in force pins the version saved then")
	assert.Equal(t, []scriptparts.Handler{{Kind: scriptparts.HandlerSchedule, CronSpec: "0 2 * * *", Timezone: "UTC", Environment: "prod", Enabled: true}}, a.Handlers)
	b := byID[scriptB]
	assert.Equal(t, []scriptparts.Handler{
		{Kind: scriptparts.HandlerEndpoint, Endpoint: "orders", Path: "/{id}"},
		{Kind: scriptparts.HandlerWebhook, Source: "stripe", Enabled: true},
	}, b.Handlers)

	// A script that can no longer be read is listed with its id and why.
	delete(scripts.scripts, scriptB)
	st, err = svc.StatusOf(ctx, "shop")
	require.NoError(t, err)
	for _, p := range st.ScriptParts {
		if p.ID == scriptB {
			assert.Equal(t, PartDeleted, p.State)
			assert.NotEmpty(t, p.Reason)
			assert.Nil(t, p.LatestVersion)
		}
	}
	_ = store
}
