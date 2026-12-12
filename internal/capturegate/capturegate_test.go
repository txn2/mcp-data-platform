package capturegate

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllow_TenAMinuteEach(t *testing.T) {
	g := New()
	now := time.Now()
	g.Now = func() time.Time { return now }
	for range PerMinute {
		require.NoError(t, g.Allow("pat"))
		now = now.Add(2 * time.Second)
	}
	var r *RefusalError
	err := g.Allow("pat")
	require.ErrorAs(t, err, &r)
	assert.Equal(t, "You have captured 10 pages in the last minute. Try again in 40 seconds.", err.Error())
	require.NoError(t, g.Allow("jo"))
	now = now.Add(40 * time.Second)
	require.NoError(t, g.Allow("pat"))
	now = now.Add(time.Hour)
	require.NoError(t, g.Allow("jo"))
	assert.Equal(t, 1, g.Held(), "only the last minute's people are held")
	assert.NotNil(t, Shared())
	assert.NoError(t, (&Gate{taken: map[string][]time.Time{}}).Allow("x"), "a gate with no clock reads the time")
}

// TestSetPerMinute_TheDeploymentsLimitIsTheOneCounted: a deployment's
// sites.captures_per_minute replaces the ten, and zero keeps it.
func TestSetPerMinute_TheDeploymentsLimitIsTheOneCounted(t *testing.T) {
	g := New()
	now := time.Now()
	g.Now = func() time.Time { return now }
	g.SetPerMinute(3)
	for range 3 {
		require.NoError(t, g.Allow("pat"))
	}
	err := g.Allow("pat")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "You have captured 3 pages in the last minute.")
	g.SetPerMinute(-1)
	for range PerMinute - 3 {
		require.NoError(t, g.Allow("pat"))
	}
	assert.Contains(t, g.Allow("pat").Error(), "captured 10 pages")
}

func TestTake_OneAtATime(t *testing.T) {
	g := New()
	done, err := g.Take(context.Background())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = g.Take(ctx)
	require.ErrorIs(t, err, context.Canceled, "a capture waits for the one being drawn")
	done()
	done, err = g.Take(context.Background())
	require.NoError(t, err, "the turn is given back")
	done()
	assert.False(t, errors.Is(err, context.Canceled))
}
