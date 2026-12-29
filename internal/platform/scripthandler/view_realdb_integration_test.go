//go:build integration

package scripthandler

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The view's rows carry the events a webhook handler started no run for, and
// no other kind's row does (#3193).
func TestRealDB_AHandlerListSaysWhatStartedNoRun(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts, events := scriptstore.New(db), scriptevents.NewStore(db)
	sc := &script.Script{Name: "on-sale", Source: "def main():\n    print(1)\n", OwnerEmail: "jane@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com", Roles: []string{"analyst"}}))
	sched, err := script.BuildSchedule(sc, nil, script.ScheduleRequest{CronSpec: "@daily", Timezone: "UTC", Actor: "jane@example.com"}, time.Now())
	require.NoError(t, err)
	require.NoError(t, scripts.SetSchedule(ctx, sched))
	w, _, err := events.AddHandler(ctx, scriptevents.NewHandler{ScriptID: sc.ID, Source: "shop", Actor: "jane@example.com"})
	require.NoError(t, err)
	at := time.Now().UTC().Truncate(time.Millisecond)
	require.NoError(t, events.RecordNotRun(ctx, "shop", scriptevents.Bound{ScriptID: sc.ID}, scriptevents.NotRun{Count: 2, EventID: "ev2", ReceivedAt: at, Reason: "the script is disabled"}))

	v := View{DB: db}
	rows, total, err := v.List(ctx, Filter{ScriptIDs: []string{sc.ID}})
	require.NoError(t, err)
	require.Equal(t, 2, total)
	for _, h := range rows {
		if h.Kind != KindWebhook {
			assert.Nil(t, h.EventsNotRun, h.Kind)
			continue
		}
		require.NotNil(t, h.EventsNotRun)
		assert.Equal(t, 2, h.EventsNotRun.Count)
		assert.Equal(t, "ev2", h.EventsNotRun.EventID)
		assert.True(t, at.Equal(h.EventsNotRun.ReceivedAt))
	}
	one, err := v.Get(ctx, w.ID)
	require.NoError(t, err)
	require.NotNil(t, one.EventsNotRun)
	assert.Equal(t, "the script is disabled", one.EventsNotRun.Reason)

	// A second handler for shop in dev is its own row, naming its
	// environment, and keeps nothing of the first's (#3255).
	dev, created, err := events.AddHandler(ctx, scriptevents.NewHandler{ScriptID: sc.ID, Source: "shop", Environment: "dev", Actor: "jane@example.com"})
	require.NoError(t, err)
	require.True(t, created)
	got, err := v.Get(ctx, dev.ID)
	require.NoError(t, err)
	assert.Equal(t, "dev", got.Environment)
	assert.Nil(t, got.EventsNotRun)
	rows, total, err = v.List(ctx, Filter{ScriptIDs: []string{sc.ID}, Types: []string{KindWebhook}})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	envs := []string{rows[0].Environment, rows[1].Environment}
	assert.ElementsMatch(t, []string{"", "dev"}, envs)
}
