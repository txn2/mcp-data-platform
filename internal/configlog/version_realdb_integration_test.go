//go:build integration

package configlog_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func versionOf(t *testing.T, all []configlog.Latest) string {
	t.Helper()
	if len(all) == 0 {
		return configlog.NeverChanged
	}
	require.Len(t, all, 1)
	return all[0].Version
}

func TestASaveFromAnOlderVersionIsRefused_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	now := func() string {
		all, err := configlog.Versions(ctx, db, configlog.KindSetting, "probe")
		require.NoError(t, err)
		return versionOf(t, all)
	}
	type section struct {
		Port int `json:"port"`
	}
	save := func(version string, port int, by string) error {
		return configlog.SaveSection(basedon.With(ctx, version), db, "probe", section{port}, by)
	}
	first := now()
	assert.Equal(t, configlog.NeverChanged, first)
	require.NoError(t, save(first, 1, "ana"))
	second := now()
	require.NoError(t, save(second, 2, "bo"))

	var stale *basedon.StaleError
	require.ErrorAs(t, save(second, 3, "cy"), &stale)
	assert.Equal(t, "bo", stale.By)
	assert.False(t, stale.At.IsZero())
	require.ErrorAs(t, save(first, 3, "cy"), &stale, "a page opened before anything was saved")
	var stored string
	require.NoError(t, db.QueryRow(`SELECT value->>'port' FROM platform_settings WHERE section = 'probe'`).Scan(&stored))
	assert.Equal(t, "2", stored)

	require.NoError(t, configlog.SaveSection(ctx, db, "probe", section{9}, "script"), "a client that sends no version saves as before")
}

// Of many saves of one version at the same moment, one is stored.
func TestOneOfManySavesAtOnceWins_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := basedon.With(context.Background(), configlog.NeverChanged)
	const people = 8
	errs := make([]error, people)
	var wg sync.WaitGroup
	for i := range people {
		wg.Go(func() {
			// Each person's request has its own context.
			errs[i] = configlog.SaveSection(basedon.With(ctx, configlog.NeverChanged), db, "race", map[string]int{"by": i}, "x")
		})
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		var stale *basedon.StaleError
		if err == nil {
			saved++
		} else {
			require.ErrorAs(t, err, &stale)
		}
	}
	assert.Equal(t, 1, saved)
}

// The newest of more than nine versions is the one a save is compared with.
func TestTheTenthVersionIsNewerThanTheNinth_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	version := configlog.NeverChanged
	for i := range 12 {
		require.NoError(t, configlog.SaveSection(basedon.With(ctx, version), db, "many", map[string]int{"n": i}, "ana"), i)
		all, err := configlog.Versions(ctx, db, configlog.KindSetting, "many")
		require.NoError(t, err)
		older := version
		version = versionOf(t, all)
		var stale *basedon.StaleError
		require.ErrorAs(t, configlog.SaveSection(basedon.With(ctx, older), db, "many", map[string]int{"n": -1}, "bo"), &stale, i)
	}
}

// Many people change different parts of one section at the same moment, the
// first of them before it was ever written, and every change is kept.
func TestChangesOfDifferentPartsAreAllKept_RealDB(t *testing.T) {
	db := testdb.New(t)
	const people = 12
	errs := make([]error, people)
	var wg sync.WaitGroup
	for i := range people {
		wg.Go(func() {
			errs[i] = configlog.ChangeSection(context.Background(), db, "parts", "ana", func(stored map[string]int, found bool) (map[string]int, error) {
				if !found {
					stored = map[string]int{}
				}
				stored[strconv.Itoa(i)] = i
				return stored, nil
			})
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	var kept int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM platform_settings, jsonb_object_keys(value) WHERE section = 'parts'`).Scan(&kept))
	assert.Equal(t, people, kept)

	refused := errors.New("refused")
	err := configlog.ChangeSection(context.Background(), db, "parts", "ana", func(map[string]int, bool) (map[string]int, error) { return nil, refused })
	require.ErrorIs(t, err, refused)
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM platform_settings, jsonb_object_keys(value) WHERE section = 'parts'`).Scan(&kept))
	assert.Equal(t, people, kept, "a refused change stores nothing")

	var stale *basedon.StaleError
	err = configlog.ChangeSection(basedon.With(context.Background(), configlog.NeverChanged), db, "parts", "ana",
		func(stored map[string]int, _ bool) (map[string]int, error) { return stored, nil })
	require.ErrorAs(t, err, &stale)
}
