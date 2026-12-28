//go:build integration

package schedlist

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/startable"
)

// TestTheRunsToComeOfMyAutomations_RealDB (#3657): the caller's own, once a day
// or less, from now on.
func TestTheRunsToComeOfMyAutomations_RealDB(t *testing.T) {
	w := newWorld(t)
	next := noon.Add(time.Hour)
	w.schedule("daily", "Jane@Example.com", "0 7 * * *", "UTC", next)
	w.schedule("monday", jane, "0 23 * * 1", "America/Los_Angeles", next)
	w.schedule("often", jane, "*/10 * * * *", "UTC", next)
	w.schedule("twice", jane, "0 6,18 * * 1", "UTC", next)
	// Two schedules that share a Monday are two runs on that day; two that never do are not.
	w.schedule("shared", jane, "0 6 * * *", "UTC", next)
	w.schedule("shared", jane, "0 18 * * 1", "UTC", next)
	w.schedule("apart", jane, "0 6 * * 1", "UTC", next)
	w.schedule("apart", jane, "0 18 * * 2", "UTC", next)
	w.schedule("theirs", sam, "0 7 * * *", "UTC", next)
	paused := w.schedule("paused", jane, "0 7 * * *", "UTC", next)
	w.exec(`UPDATE script_schedules SET enabled = FALSE WHERE id = $1`, paused)
	w.schedule("off", jane, "0 7 * * *", "UTC", next)
	w.exec(`UPDATE scripts SET enabled = FALSE WHERE id = $1`, w.auto["off"])

	now := func() time.Time { return noon }
	deps := Deps{DB: w.db, Now: now, Problems: startable.Reader{DB: w.db, Now: now}.Read}
	week := Coming{Owner: jane, From: noon.Add(-12 * time.Hour), To: noon.AddDate(0, 0, 7)}
	got, err := deps.Planned(context.Background(), week)
	require.NoError(t, err)
	times := map[string]int{}
	for i, r := range got {
		times[r.Name]++
		assert.False(t, r.At.Before(noon), "a run that was is not planned")
		assert.True(t, i == 0 || !r.At.Before(got[i-1].At), "in their order")
		assert.Equal(t, w.auto[r.Name], r.Automation)
	}
	assert.Equal(t, map[string]int{"daily": 7, "monday": 1, "apart": 2}, times)

	week.Project = "prj_none"
	got, err = deps.Planned(context.Background(), week)
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = deps.Planned(context.Background(), Coming{From: week.From, To: week.To})
	require.NoError(t, err)
	assert.Empty(t, got, "nobody owns nothing")
}
