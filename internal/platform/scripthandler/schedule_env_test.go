package scripthandler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The same schedule in two environments is two handlers; a repeat in one
// environment is refused naming it (#3030).
func TestScheduleEachEnvironment(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	app := w.add("s1", "daily", "jane@example.com", mainSource)
	svc := w.service()
	svc.Environments = envs{}
	every5 := SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "*/5 * * * *"}

	dev := every5
	dev.Environment = "dev"
	inDev, err := svc.Set(ctx, dev)
	require.NoError(t, err)
	prod := every5
	prod.Environment = "prod"
	inProd, err := svc.Set(ctx, prod)
	require.NoError(t, err, "the same cadence in another environment is another schedule")
	assert.NotEqual(t, inDev[fieldHandler], inProd[fieldHandler])
	assert.Equal(t, "prod", inProd[fieldEnvironment])

	_, err = svc.Set(ctx, dev)
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), "with these args in environment dev")

	_, err = svc.Set(ctx, every5)
	require.NoError(t, err, "a schedule pinned to none is apart from both")
	_, err = svc.Set(ctx, every5)
	require.ErrorContains(t, err, "with these args in no environment")

	t.Run("moving one onto its twin is refused", func(t *testing.T) {
		_, err := svc.SetEnvironment(ctx, idOf(t, inDev), "prod", admin)
		require.ErrorIs(t, err, ErrInvalid)
		assert.Contains(t, err.Error(), "in environment prod")
		assert.Equal(t, "dev", w.schedules.byID[idOf(t, inDev)].Environment, "the refused move changes nothing")
	})
	t.Run("moving one to an environment it is alone in", func(t *testing.T) {
		hourly := SetRequest{Caller: admin, Script: app, Kind: KindSchedule, Cron: "@hourly", Environment: "dev"}
		out, err := svc.Set(ctx, hourly)
		require.NoError(t, err)
		moved, err := svc.SetEnvironment(ctx, idOf(t, out), "prod", admin)
		require.NoError(t, err)
		assert.Equal(t, "prod", moved[fieldEnvironment])
	})
	t.Run("the store down", func(t *testing.T) {
		w.schedules.readErr = errDown
		defer func() { w.schedules.readErr = nil }()
		err := svc.moveSchedule(ctx, app, idOf(t, inDev), "prod", "a@example.com")
		require.Error(t, err)
	})
}

func TestEnvironmentName(t *testing.T) {
	assert.Equal(t, "no environment", environmentName(""))
	assert.Equal(t, "environment dev", environmentName("dev"))
}
