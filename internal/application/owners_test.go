package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func owned(envs ...string) *Application {
	a := &Application{ID: "app_1", Name: "shop", OwnerEmail: "dana@example.com"}
	for _, e := range envs {
		a.Environments = append(a.Environments, Environment{Name: e, WhoMayRelease: "anyone"})
	}
	return a
}

var (
	owner   = Actor{Email: "dana@example.com"}
	another = Actor{Email: "kim@example.com"}
	admin   = Actor{Email: "ada@example.com", Admin: true}
)

// Every step of every person in every place: an owner has the first of two or
// more, and nothing else.
func TestAnOwnerChangesTheFirstEnvironmentAlone(t *testing.T) {
	for _, envs := range [][]string{{}, {"prod"}, {"dev", "prod"}, {"dev", "test", "prod"}} {
		a := owned(envs...)
		for i := range max(len(envs), 1) {
			require.NoError(t, MayChange(a, admin, i))
			require.ErrorIs(t, MayChange(a, another, i), ErrNotAllowed)
			require.ErrorIs(t, MayChange(a, Actor{}, i), ErrNotAllowed, "nobody signed in")
			if i == 0 && len(envs) > 1 {
				require.NoError(t, MayChange(a, owner, i))
			} else {
				require.ErrorIs(t, MayChange(a, owner, i), ErrNotAllowed, "%v at %d", envs, i)
			}
		}
	}
}

func TestAStepThatAlsoChangesALaterEnvironmentIsRefused(t *testing.T) {
	a := owned("dev", "test", "prod")
	assert.ErrorIs(t, MayChange(a, owner, 0, 2), ErrNotAllowed)
	assert.ErrorIs(t, MayChange(a, owner, 0, 1), ErrNotAllowed)
	assert.ErrorIs(t, MayChange(a, owner, -1), ErrNotAllowed, "a place that is not there")
	assert.NoError(t, MayChange(a, admin, 0, 1, 2))
}

func TestARefusalSaysWhatTheOwnerMayDo(t *testing.T) {
	one := MayChange(owned("prod"), owner, 0).Error()
	assert.Contains(t, one, "administrators")
	assert.Contains(t, one, "Add an environment before it")
	later := MayChange(owned("dev", "test", "prod"), owner, 2).Error()
	assert.Contains(t, later, "environment prod of application \"shop\" is for administrators")
	assert.Contains(t, later, "Its owner releases into dev and rolls it back, and asks an administrator to put a release into test by promoting from dev")
}

func TestAnOwnerAsksToPromoteOutOfTheFirst(t *testing.T) {
	for _, envs := range [][]string{{"dev", "prod"}, {"dev", "test", "prod"}} {
		asks, err := AsksToPromote(owned(envs...), owner, 0)
		require.NoError(t, err)
		assert.True(t, asks)
		asks, err = AsksToPromote(owned(envs...), admin, 0)
		require.NoError(t, err)
		assert.False(t, asks, "an administrator promotes")
		_, err = AsksToPromote(owned(envs...), another, 0)
		assert.ErrorIs(t, err, ErrNotAllowed)
	}
	_, err := AsksToPromote(owned("dev", "test", "prod"), owner, 1)
	assert.ErrorIs(t, err, ErrNotAllowed)
	_, err = AsksToPromote(owned("prod"), owner, 0)
	assert.ErrorIs(t, err, ErrNotAllowed)
}

func TestAnOwnerAddsTheFirstEnvironment(t *testing.T) {
	dev := Environment{Name: "dev"}
	assert.NoError(t, MayAddEnvironment(owned("prod"), owner, dev, ""))
	assert.NoError(t, MayAddEnvironment(owned("prod"), owner, Environment{Name: "dev", WhoMayRelease: "anyone"}, ""))
	assert.NoError(t, MayAddEnvironment(owned("dev", "prod"), admin, dev, "dev"))
	for name, err := range map[string]error{
		"another person":         MayAddEnvironment(owned("prod"), another, dev, ""),
		"a second one":           MayAddEnvironment(owned("dev", "prod"), owner, Environment{Name: "test"}, ""),
		"after another":          MayAddEnvironment(owned("prod"), owner, dev, "prod"),
		"none before it":         MayAddEnvironment(owned(), owner, dev, ""),
		"with a rule for people": MayAddEnvironment(owned("prod"), owner, Environment{Name: "dev", WhoMayRelease: "people"}, ""),
		"with released only":     MayAddEnvironment(owned("prod"), owner, Environment{Name: "dev", ReleasedOnly: true}, ""),
	} {
		assert.ErrorIs(t, err, ErrNotAllowed, name)
	}
}

// An automation does nothing of this, whoever's it is.
func TestAnAutomationChangesNoEnvironment(t *testing.T) {
	run := owner
	run.Run = true
	a := owned("dev", "prod")
	require.ErrorIs(t, MayChange(a, run, 0), ErrNotAllowed)
	require.ErrorIs(t, MayAddEnvironment(owned("prod"), run, Environment{Name: "dev"}, ""), ErrNotAllowed)
	asks, err := AsksToPromote(a, run, 0)
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.False(t, asks)
	assert.Contains(t, err.Error(), "from your own session")
}

type holding struct {
	app      *Application
	err      error
	releases map[int]*Release
}

func (h holding) Owning(_ context.Context, kind, id string) (*Application, error) {
	if kind != KindScript || id != "scr_1" {
		return nil, ErrNotFound
	}
	return h.app, h.err
}

func (h holding) Release(_ context.Context, _ string, number int) (*Release, error) {
	if r := h.releases[number]; r != nil {
		return r, nil
	}
	return nil, ErrNotFound
}

func TestAnOwnerBindsWhatOnlyTheFirstEnvironmentRuns(t *testing.T) {
	ctx := context.Background()
	runs := func(envs ...string) holding {
		h := holding{app: owned(envs...), releases: map[int]*Release{
			4: {Number: 4, Pins: []Pin{{Kind: KindSite, PartID: "scr_1"}, {Kind: KindScript, PartID: "scr_2"}}},
			5: {Number: 5, Pins: []Pin{{Kind: KindScript, PartID: "scr_1"}}},
		}}
		return h
	}
	h := runs("dev", "test", "prod")
	require.NoError(t, MayBind(ctx, h, owner, "scr_1"), "no later environment has a release")
	h.app.Environments[0].Release, h.app.Environments[1].Release = 5, 4
	require.NoError(t, MayBind(ctx, h, owner, "scr_1"), "a later release that does not hold it")
	h.app.Environments[2].Release = 5
	err := MayBind(ctx, h, owner, "scr_1")
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.Contains(t, err.Error(), "release 5 in prod holds it")
	require.NoError(t, MayBind(ctx, h, admin, "scr_1"))

	h.app.Environments[2].Release = 6
	err = MayBind(ctx, h, owner, "scr_1")
	require.ErrorIs(t, err, ErrNotFound, "a release that cannot be read does not let it through")

	run := owner
	run.Run = true
	for name, err := range map[string]error{
		"another person":        MayBind(ctx, runs("dev", "prod"), another, "scr_1"),
		"an automation":         MayBind(ctx, runs("dev", "prod"), run, "scr_1"),
		"one environment":       MayBind(ctx, runs("prod"), owner, "scr_1"),
		"none":                  MayBind(ctx, runs(), owner, "scr_1"),
		"one in no application": MayBind(ctx, runs("dev", "prod"), owner, "scr_9"),
	} {
		assert.ErrorIs(t, err, ErrNotAllowed, name)
	}
	down := errors.New("down")
	require.ErrorIs(t, MayBind(ctx, holding{err: down}, owner, "scr_1"), down)
}
