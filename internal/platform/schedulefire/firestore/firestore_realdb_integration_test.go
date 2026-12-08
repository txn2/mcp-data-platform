//go:build integration

package firestore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// A stretch of refused fires is one failed run, whatever number of fires and
// replicas count it, and a new stretch is a new run (#2936).
func TestRealDB_ARefusedStretchIsOneRun(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts, s := scriptstore.New(db), NewStore(db)
	sc := &script.Script{
		Name: "daily", OwnerEmail: "jane@example.com", Source: "def main():\n    return 1\n",
		Enabled: true, Status: script.StatusActive,
	}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com", Roles: []string{"analyst"}}))
	fire := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	sched := &script.Schedule{ScriptID: sc.ID, CronSpec: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: fire, CreatedBy: "jane@example.com"}
	require.NoError(t, scripts.SetSchedule(ctx, sched))

	run := func(id string, at time.Time) *script.Run {
		return &script.Run{ID: id, ScriptID: sc.ID, ScheduleID: sched.ID, FireTime: at, RequestedBy: "jane@example.com", Environment: "prod"}
	}
	first, err := s.Record(ctx, run("r1", fire), "no release")
	require.NoError(t, err)
	assert.True(t, first)
	for i, at := range []time.Time{fire, fire.Add(time.Minute), fire.Add(time.Minute), fire.Add(2 * time.Minute)} {
		first, err = s.Record(ctx, run("again"+string(rune('a'+i)), at), "still no release")
		require.NoError(t, err)
		assert.False(t, first)
	}
	recorded, err := scripts.GetRun(ctx, "r1")
	require.NoError(t, err)
	assert.Equal(t, script.RunStatusFailed, recorded.Status)
	assert.Contains(t, recorded.Error, "still no release. Refused 3 times, until "+fire.Add(2*time.Minute).Format("2006-01-02 15:04"),
		"a fire two replicas walked is counted once")
	_, err = scripts.GetRun(ctx, "againa")
	require.ErrorIs(t, err, script.ErrRunNotFound)
	assert.Equal(t, runstate.CauseRefused, recorded.Cause)
	assert.Equal(t, sc.Version, recorded.Version)
	streaks, err := scripts.FailureStreaks(ctx, []string{sc.ID})
	require.NoError(t, err)
	assert.Equal(t, 1, streaks[sc.ID].Failed)

	s.End(ctx, sched.ID)
	first, err = s.Record(ctx, run("r2", fire.Add(time.Hour)), "no release")
	require.NoError(t, err)
	assert.True(t, first, "a fire that ran ends the stretch")
	_, err = s.Record(ctx, &script.Run{ID: "x", ScheduleID: "00000000-0000-0000-0000-000000000000"}, "x")
	require.Error(t, err)
}
