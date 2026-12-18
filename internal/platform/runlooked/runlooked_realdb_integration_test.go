//go:build integration

package runlooked

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptincident"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestRealDB_ALookedAtFailureIsSettledAndTheNextOneIsNew is #3170 against
// PostgreSQL: marking a script's newest failed run ends its streak and its
// open incident, so the next failure counts from one and opens another; and
// marking an older run while a newer one fails settles nothing.
func TestRealDB_ALookedAtFailureIsSettledAndTheNextOneIsNew(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := scriptstore.New(db)
	incidents := scriptincident.NewPostgresStore(db)

	sc := &script.Script{Name: "refresh-inventory", Source: "print(1)", OwnerEmail: "jane@example.com", Enabled: true, Status: script.StatusActive}
	require.NoError(t, s.Create(ctx, sc, script.Author{Email: "jane@example.com", Roles: []string{}}))
	v, err := s.GetVersion(ctx, sc.ID, 1)
	require.NoError(t, err)
	require.NotNil(t, v)

	// fail records one failed run and whether it opened an incident.
	fail := func(id string) bool {
		require.NoError(t, s.Enqueue(ctx, &script.Run{ID: id, ScriptID: sc.ID, VersionID: v.ID, Version: 1, Trigger: script.TriggerSchedule}))
		run, claimErr := s.Claim(ctx, "worker-a", time.Minute, 2)
		require.NoError(t, claimErr)
		require.Equal(t, id, run.ID)
		require.NoError(t, s.Finish(ctx, run.Lease(), script.RunResult{Status: script.RunStatusFailed, Error: "statement timeout"}))
		opened, openErr := incidents.Open(ctx, scriptincident.Opening{ScriptID: sc.ID, RunID: id, Error: "statement timeout", FailedAt: time.Now()})
		require.NoError(t, openErr)
		return opened
	}
	failing := func() int {
		streaks, streakErr := s.FailureStreaks(ctx, []string{sc.ID})
		require.NoError(t, streakErr)
		return streaks[sc.ID].Failed
	}
	mark := func(id string) {
		_, _, markErr := New(db, s, s).Mark(ctx, Request{
			RunID: id, Note: "<b>Raised</b> the timeout.", By: "lee@example.com", May: func(*script.Script) bool { return true },
		})
		require.NoError(t, markErr)
	}

	require.True(t, fail("dpx_1"))
	require.False(t, fail("dpx_2"), "a second failure is counted on the open incident")
	require.Equal(t, 2, failing())

	mark("dpx_1")
	assert.Equal(t, 1, failing(), "the newer failure still stands")
	require.False(t, fail("dpx_3"), "and so does the incident")

	mark("dpx_3")
	assert.Zero(t, failing())
	got, err := s.GetRun(ctx, "dpx_3")
	require.NoError(t, err)
	require.NotNil(t, got.Looked)
	assert.Equal(t, "lee@example.com", got.Looked.By)
	assert.Equal(t, "<b>Raised</b> the timeout.", got.Looked.Note)
	assert.WithinDuration(t, time.Now(), got.Looked.At, time.Minute)
	assert.Equal(t, script.RunStatusFailed, got.Status, "what happened to the run is unchanged")

	assert.True(t, fail("dpx_4"), "the next failure opens an incident, and its owner is told")
	assert.Equal(t, 1, failing())
}
