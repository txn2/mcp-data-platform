//go:build integration

package sitetile_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// served is a site whose dev serves a release.
func served(t *testing.T) (*sql.DB, string, int) {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	s := sitestore.New(db)
	st := &site.Site{
		ID: sitestore.NewSiteID(), Name: "tiles", Description: "d", OwnerEmail: "jane@example.com", CreatedBy: "jane@example.com",
		MainEnvironment: site.EnvDev, Environments: []site.Environment{{Name: site.EnvDev}},
	}
	require.NoError(t, s.Create(ctx, st))
	rel := &site.Release{ID: sitestore.NewReleaseID(), SiteID: st.ID, ManifestSHA256: "x", Redirects: []site.Redirect{}, CreatedBy: "jane@example.com"}
	require.NoError(t, s.RecordRelease(ctx, rel, nil))
	_, err := db.ExecContext(ctx, `UPDATE site_environments SET release_number = $2 WHERE site_id = $1 AND name = 'dev'`, st.ID, rel.Number)
	require.NoError(t, err)
	return db, st.ID, rel.Number
}

// TestRealDB_AFailureUnderAnOlderRendererIsDrawnAgain pins #2681: an
// environment that spent its attempts under one renderer generation is not
// claimed again under that generation, is claimed again with its attempts
// started over under a newer one, and spends them again before it is left.
func TestRealDB_AFailureUnderAnOlderRendererIsDrawnAgain(t *testing.T) {
	db, siteID, _ := served(t)
	ctx := context.Background()
	tiles := sitetile.NewStore(db)
	const maxAttempts = 2
	// claim takes the environment if it is due, and leaves its lease
	// expired, as a render that never finished does.
	claim := func(renderer int) (sitetile.Work, bool) {
		t.Helper()
		work, err := tiles.Claim(ctx, renderer, time.Minute, 10, maxAttempts)
		require.NoError(t, err)
		for _, w := range work {
			if w.SiteID == siteID {
				_, err := db.ExecContext(ctx, `UPDATE site_tiles SET lease_until = now() - interval '1 second' WHERE site_id = $1`, siteID)
				require.NoError(t, err)
				return w, true
			}
		}
		return sitetile.Work{}, false
	}
	// spend uses up a generation's attempts on renders that never finish,
	// then records the failure the worker records at the last one.
	spend := func(renderer int) {
		t.Helper()
		var last sitetile.Work
		for i := 1; i <= maxAttempts; i++ {
			w, ok := claim(renderer)
			require.True(t, ok, "attempt %d under renderer %d", i, renderer)
			assert.Equal(t, i, w.Attempts, "its attempts under renderer %d", renderer)
			last = w
		}
		_, ok := claim(renderer)
		assert.False(t, ok, "spent under renderer %d, the release is left", renderer)
		require.NoError(t, tiles.RecordFailure(ctx, last, "the document did not finish drawing before the deadline", renderer))
		_, ok = claim(renderer)
		assert.False(t, ok, "a recorded failure stands under renderer %d", renderer)
	}
	spend(1)
	spend(2) // a newer renderer draws it again, its attempts started over
}

// schedule reads when a tile is tried next, from now, and what is stored.
func schedule(t *testing.T, db *sql.DB, siteID string) (in time.Duration, set bool, key, failure string, tries int) {
	t.Helper()
	var secs sql.NullFloat64
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT extract(epoch FROM retry_at - now()), tile_key, failure, tries FROM site_tiles WHERE site_id = $1`, siteID).Scan(&secs, &key, &failure, &tries))
	return time.Duration(secs.Float64 * float64(time.Second)), secs.Valid, key, failure, tries
}

// TestRealDB_AFailureIsTriedAgainLessAndLessOften (#3706): a release that could
// not be drawn is claimed again when its time has come and not before, each wait
// four times the one before and never more than a day, for as long as it fails.
func TestRealDB_AFailureIsTriedAgainLessAndLessOften(t *testing.T) {
	db, siteID, _ := served(t)
	ctx := context.Background()
	tiles := sitetile.NewStore(db)
	claim := func() []sitetile.Work {
		t.Helper()
		work, err := tiles.Claim(ctx, 5, time.Minute, 10, 2)
		require.NoError(t, err)
		return work
	}
	for i, want := range []time.Duration{15 * time.Minute, time.Hour, 4 * time.Hour, 16 * time.Hour, 24 * time.Hour, 24 * time.Hour} {
		work := claim()
		require.Len(t, work, 1, "try %d", i+1)
		assert.Equal(t, 1, work[0].Attempts, "each time it is due starts its attempts over")
		require.NoError(t, tiles.RecordFailure(ctx, work[0], "no picture", 5))
		in, set, _, failure, tries := schedule(t, db, siteID)
		require.True(t, set)
		assert.InDelta(t, want.Seconds(), in.Seconds(), 30)
		assert.Equal(t, "no picture", failure)
		assert.Equal(t, i+1, tries)
		assert.Empty(t, claim(), "not before its time")
		_, err := db.ExecContext(ctx, `UPDATE site_tiles SET retry_at = now() - interval '1 second' WHERE site_id = $1`, siteID)
		require.NoError(t, err)
	}
}

// TestRealDB_APictureStaysWhileItIsDrawnAgain (#3706): a picture that lacks
// something is drawn again a few times and then left; one drawn whole is left at
// once; and a failure for the same release does not take the picture away.
func TestRealDB_APictureStaysWhileItIsDrawnAgain(t *testing.T) {
	db, siteID, number := served(t)
	ctx := context.Background()
	tiles := sitetile.NewStore(db)
	due := func() sitetile.Work {
		t.Helper()
		_, err := db.ExecContext(ctx, `UPDATE site_tiles SET retry_at = now() - interval '1 second' WHERE site_id = $1 AND retry_at IS NOT NULL`, siteID)
		require.NoError(t, err)
		work, err := tiles.Claim(ctx, 5, time.Minute, 10, 2)
		require.NoError(t, err)
		require.Len(t, work, 1)
		return work[0]
	}
	for range 4 {
		require.NoError(t, tiles.Record(ctx, due(), "k", 5, false))
		_, set, _, _, _ := schedule(t, db, siteID)
		require.True(t, set)
	}
	require.NoError(t, tiles.RecordFailure(ctx, due(), "no page", 5))
	_, set, key, failure, _ := schedule(t, db, siteID)
	assert.True(t, set)
	assert.Equal(t, "k", key, "the picture of the same release stays")
	assert.Equal(t, "no page", failure)
	got, err := tiles.Tiles(ctx, siteID)
	require.NoError(t, err)
	assert.Equal(t, map[string]sitetile.Tile{"dev": {Release: number, Key: "k"}}, got)

	require.NoError(t, tiles.Record(ctx, due(), "k", 5, false))
	_, set, _, _, _ = schedule(t, db, siteID)
	assert.False(t, set, "after so many tries it is left as it is")
	work, err := tiles.Claim(ctx, 5, time.Minute, 10, 2)
	require.NoError(t, err)
	assert.Empty(t, work)

	require.NoError(t, tiles.Ask(ctx, siteID, "dev"))
	st, err := sitestore.New(db).Get(ctx, siteID)
	require.NoError(t, err)
	assert.True(t, st.Environments[0].TileAsked)
	require.NoError(t, tiles.Record(ctx, due(), "k", 5, true))
	st, err = sitestore.New(db).Get(ctx, siteID)
	require.NoError(t, err)
	assert.False(t, st.Environments[0].TileAsked)
	require.NotNil(t, st.Environments[0].TileDrawnAt)
	assert.WithinDuration(t, time.Now(), *st.Environments[0].TileDrawnAt, time.Minute)
	_, set, _, _, tries := schedule(t, db, siteID)
	assert.False(t, set)
	assert.Zero(t, tries)
}

// TestRealDB_AskingForATileNeverDrawn: an environment with no row yet can be
// asked for, and is claimed.
func TestRealDB_AskingForATileNeverDrawn(t *testing.T) {
	db, siteID, number := served(t)
	ctx := context.Background()
	tiles := sitetile.NewStore(db)
	require.NoError(t, tiles.Ask(ctx, siteID, "dev"))
	work, err := tiles.Claim(ctx, 5, time.Minute, 10, 2)
	require.NoError(t, err)
	assert.Equal(t, []sitetile.Work{{SiteID: siteID, Environment: "dev", Release: number, Attempts: 1}}, work)
}
