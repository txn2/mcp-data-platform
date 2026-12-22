package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func firstPinApp() *Application {
	return &Application{
		ID:           "app1",
		Environments: []Environment{{Name: "prod"}},
		Parts: []Part{
			{Kind: KindScript, ID: "s1"},
			{Kind: KindAsset, ID: "a1"},
			{Kind: KindScript, ID: "never-saved"},
			{Kind: KindSite, ID: "site:web:prod"},
		},
	}
}

func TestPinWhatRunsPinsEachRunningPartOnce(t *testing.T) {
	versions := map[string]int{"s1": 4, "a1": 2}
	d := FirstPinDeps{
		Running: func(_ context.Context, p Part) (int, error) { return versions[p.ID], nil },
		Applied: func(context.Context, *Application, *Environment) (int, error) { return 7, nil },
	}
	got, needed, err := PinWhatRuns(context.Background(), d, firstPinApp(), "dev")
	require.NoError(t, err)
	require.True(t, needed)
	assert.Equal(t, "prod", got.Environment)
	assert.Equal(t, 0, got.After, "the release is decided against an environment that never ran one")
	assert.Equal(t, ActionPin, got.Release.Action)
	assert.Equal(t, PinnedBy, got.Release.CreatedBy)
	assert.Equal(t, 7, got.Release.MigrationVersion)
	assert.Equal(t, "Made by the platform when environment dev was added, to keep prod running what it ran.", got.Release.Note)
	assert.Equal(t, []Pin{{Kind: KindScript, PartID: "s1", Version: 4}, {Kind: KindAsset, PartID: "a1", Version: 2}}, got.Release.Pins)
}

func TestPinWhatRunsLeavesWhatNeedsNoPin(t *testing.T) {
	d := FirstPinDeps{
		Running: func(context.Context, Part) (int, error) { return 0, nil },
		Applied: func(context.Context, *Application, *Environment) (int, error) { return 0, nil },
	}
	released := firstPinApp()
	released.Environments[0].Release = 3
	two := firstPinApp()
	two.Environments = append(two.Environments, Environment{Name: "dev"})
	for name, a := range map[string]*Application{"released": released, "two environments": two, "nothing running": firstPinApp()} {
		_, needed, err := PinWhatRuns(context.Background(), d, a, "qa")
		require.NoError(t, err, name)
		assert.False(t, needed, "%s: no release is made when nothing needs pinning", name)
	}
}

func TestPinWhatRunsFailuresAddNothing(t *testing.T) {
	boom := errors.New("boom")
	ok := func(context.Context, Part) (int, error) { return 1, nil }
	applied := func(context.Context, *Application, *Environment) (int, error) { return 0, nil }
	cases := map[string]FirstPinDeps{
		"reading a part":     {Running: func(context.Context, Part) (int, error) { return 0, boom }, Applied: applied},
		"reading the schema": {Running: ok, Applied: func(context.Context, *Application, *Environment) (int, error) { return 0, boom }},
	}
	for name, d := range cases {
		_, needed, err := PinWhatRuns(context.Background(), d, firstPinApp(), "dev")
		require.ErrorIs(t, err, boom, name)
		assert.False(t, needed, name)
		assert.Contains(t, err.Error(), "nothing was added", name)
	}
}
