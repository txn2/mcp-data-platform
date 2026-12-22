package appbundle

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// devProd resolves dev and prod for every script, as an application holding
// both environments does.
type devProd struct{}

func (devProd) ForScript(_ context.Context, _, env string) (*appenv.Script, error) {
	if env != "dev" && env != "prod" {
		return nil, appenv.ErrNoEnvironment
	}
	return &appenv.Script{OK: true, Environment: env, Last: env == "prod"}, nil
}

// A bundle carries each schedule's environment, and an import creates or
// matches one handler per environment (#3030).
func TestImport_OneScheduleEachEnvironment(t *testing.T) {
	w := source(t)
	w.schedules = map[string]*script.Schedule{
		"sched_dev":  {ID: "sched_dev", ScriptID: apiID, CronSpec: "*/5 * * * *", Timezone: "UTC", Environment: "dev", Enabled: true},
		"sched_prod": {ID: "sched_prod", ScriptID: apiID, CronSpec: "*/5 * * * *", Timezone: "UTC", Environment: "prod", Enabled: true},
	}
	_, err := bundler(w).Export(context.Background(), admin, "shop", 0)
	require.NoError(t, err)
	var bundle Bundle
	require.NoError(t, json.Unmarshal(w.landed, &bundle))
	envs := make([]string, 0, len(bundle.Scripts[0].Handlers.Schedules))
	for _, s := range bundle.Scripts[0].Handlers.Schedules {
		envs = append(envs, s.Environment)
	}
	slices.Sort(envs)
	assert.Equal(t, []string{"dev", "prod"}, envs, "the bundle names each schedule's environment")

	into := newWorld()
	into.apps["app_shop"] = &application.Application{
		ID: "app_shop", Name: "shop", OwnerEmail: admin.Email, Connection: "orders-prod", Schema: "shop", Parts: []application.Part{},
		Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	}
	b := bundler(into)
	b.Handlers.Environments = devProd{}
	b.Reader = reader{string(w.landed)}
	_, err = b.Import(adminCtx(), admin, "mcp:resource:r1", fullMap)
	require.NoError(t, err)
	_, schedules, _ := into.held("shop-api")
	require.Len(t, schedules, 2, "the same cadence in dev and prod is two handlers")
	got := []string{schedules[0].Environment, schedules[1].Environment}
	slices.Sort(got)
	assert.Equal(t, []string{"dev", "prod"}, got)

	_, err = b.Import(adminCtx(), admin, "mcp:resource:r1", fullMap)
	require.NoError(t, err)
	_, schedules, _ = into.held("shop-api")
	assert.Len(t, schedules, 2, "a second import matches each environment's schedule, adding none")
}

// A bundle's schedule takes the place of the one the script holds that fires
// with it, however either is written (#3223).
func TestImport_ARespelledScheduleIsTheOneHeld(t *testing.T) {
	w := source(t)
	w.schedules = map[string]*script.Schedule{"sched_1": {ID: "sched_1", ScriptID: apiID, CronSpec: "0 0 * * *", Timezone: "UTC", Enabled: true}}
	_, err := bundler(w).Export(context.Background(), admin, "shop", 0)
	require.NoError(t, err)

	into := newWorld()
	b := bundler(into)
	b.Reader = reader{string(w.landed)}
	_, err = b.Import(adminCtx(), admin, "mcp:resource:r1", fullMap)
	require.NoError(t, err)
	_, first, _ := into.held("shop-api")
	require.Len(t, first, 1)

	b.Reader = reader{strings.ReplaceAll(string(w.landed), "0 0 * * *", "@daily")}
	_, err = b.Import(adminCtx(), admin, "mcp:resource:r1", fullMap)
	require.NoError(t, err)
	_, schedules, _ := into.held("shop-api")
	require.Len(t, schedules, 1, "the respelled schedule adds none")
	assert.Equal(t, first[0].ID, schedules[0].ID)
	assert.Equal(t, "@daily", schedules[0].CronSpec, "and reads as the bundle has it")
}

// An application here without the schedule's environment takes the schedule
// pinned to none, as an import did before bundles carried it.
func TestImporterEnvironment(t *testing.T) {
	im := &importer{}
	assert.Empty(t, im.environment("dev"), "no application yet")
	im.app = &application.Application{Environments: []application.Environment{{Name: "prod"}}}
	assert.Empty(t, im.environment(""))
	assert.Empty(t, im.environment("dev"), "an environment the application lacks")
	assert.Equal(t, "prod", im.environment("prod"))
	assert.Equal(t, "prod", im.webhookEnvironment(""), "a webhook handler for the last names it")
	assert.Equal(t, "prod", im.webhookEnvironment("dev"))
	im.app = &application.Application{}
	assert.Empty(t, im.webhookEnvironment(""), "an application with no environments")
}

// A bundle carries each webhook handler's environment, and an import gives
// the script one handler per source and environment again (#3255).
func TestImport_OneWebhookEachEnvironment(t *testing.T) {
	w := source(t)
	w.webhooks["wh_dev"] = &scriptevents.Handler{ID: "wh_dev", ScriptID: apiID, Source: "orders-hook", Environment: "dev", Enabled: true}
	w.webhooks["wh_orders"] = &scriptevents.Handler{ID: "wh_orders", ScriptID: apiID, Source: "orders-hook", Enabled: false}
	_, err := bundler(w).Export(context.Background(), admin, "shop", 0)
	require.NoError(t, err)
	var bundle Bundle
	require.NoError(t, json.Unmarshal(w.landed, &bundle))
	assert.ElementsMatch(t, []Webhook{{Source: "orders-hook", Environment: "dev", Enabled: true}, {Source: "orders-hook"}},
		bundle.Scripts[0].Handlers.Webhooks, "the bundle names each handler's environment")

	into := newWorld()
	into.apps["app_shop"] = &application.Application{
		ID: "app_shop", Name: "shop", OwnerEmail: admin.Email, Connection: "orders-prod", Schema: "shop", Parts: []application.Part{},
		Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	}
	b := bundler(into)
	b.Handlers.Environments = devProd{}
	b.Reader = reader{string(w.landed)}
	for range 2 {
		_, err = b.Import(adminCtx(), admin, "mcp:resource:r1", fullMap)
		require.NoError(t, err)
		_, _, webhooks := into.held("shop-api")
		require.Len(t, webhooks, 2, "dev and the last are two handlers, and a second import adds none")
		got := map[string]bool{}
		for _, h := range webhooks {
			got[h.Environment] = h.Enabled
		}
		assert.Equal(t, map[string]bool{"dev": true, "": false}, got)
	}
}
