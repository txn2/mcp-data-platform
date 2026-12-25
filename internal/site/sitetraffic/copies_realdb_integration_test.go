//go:build integration

package sitetraffic

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestReplicasWithinAndRan_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := &Store{DB: db}
	now := time.Date(2026, 12, 24, 15, 20, 0, 0, time.UTC)
	hour := now.Truncate(time.Hour)
	ran, err := s.Ran(t.Context(), now)
	require.NoError(t, err)
	assert.Empty(t, ran)

	require.NoError(t, s.Beat(t.Context(), hour.Add(-time.Hour), "old:8080"))
	ran, err = s.Ran(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, []string{"old:8080"}, ran, "nothing marked this hour yet")
	require.NoError(t, s.Beat(t.Context(), hour, "new:8080"))
	ran, err = s.Ran(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, []string{"new:8080"}, ran)

	_, err = db.ExecContext(t.Context(), `INSERT INTO site_traffic_replicas (grain, bucket, instance, c2xx, c5xx, l3) VALUES
		('hour', $1, 'a:8080', 5, 1, 6), ('hour', $2, 'a:8080', 7, 0, 7)`, hour.Add(-48*time.Hour), hour.Add(-24*time.Hour))
	require.NoError(t, err)
	by, _, err := s.ReplicasWithin(t.Context(), GrainHour, hour.Add(-72*time.Hour), hour.Add(-24*time.Hour))
	require.NoError(t, err)
	a := by["a:8080"]
	assert.Equal(t, int64(6), a.Total(), "the end is not included")
	by, _, err = s.Replicas(t.Context(), GrainHour, hour.Add(-72*time.Hour))
	require.NoError(t, err)
	a = by["a:8080"]
	assert.Equal(t, int64(13), a.Total())
}
