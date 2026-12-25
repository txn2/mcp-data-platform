package siteprune

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
)

func TestNext(t *testing.T) {
	store := &fakeStore{}
	r := runner(store, nil)
	now, every := r.now(), r.Config().Releases.Interval()
	for _, c := range []struct {
		sweeps []sitestore.Sweep
		want   time.Time
	}{
		{nil, now},
		{[]sitestore.Sweep{{RunBy: "ada@example.com", FinishedAt: now}, {FinishedAt: now.Add(-time.Minute)}}, now.Add(every - time.Minute)},
		{[]sitestore.Sweep{{FinishedAt: now.Add(-2 * every)}}, now},
	} {
		store.sweeps = c.sweeps
		got, err := r.Next(t.Context())
		require.NoError(t, err)
		assert.WithinDuration(t, c.want, got, time.Second)
	}
	store.failOn = "sweeps"
	_, err := r.Next(t.Context())
	require.Error(t, err)
	cfg := r.Config()
	cfg.Releases.Mode = siteconfig.ModeReport
	r.Config = func() siteconfig.Config { return cfg }
	got, err := r.Next(t.Context())
	require.NoError(t, err)
	assert.True(t, got.IsZero(), "nothing is deleted")
}
