//go:build integration

package catalogimport

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// slowSource reads until its run is ended.
type slowSource struct{ failingSource }

func (slowSource) DatasetHeads(ctx context.Context) ([]DatasetHead, error) {
	<-ctx.Done()
	return nil, context.Cause(ctx)
}

func (slowSource) Check(context.Context) error { return errBoom }

// Any replica stops a run, which says how far it was while it ran and who
// stopped it afterwards. A run that ended is not stopped.
func TestRunner_StopRun_RealDB(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	open := func(string, string) (Source, error) { return slowSource{}, nil }
	importer := New(catalogstore.New(db), NewStore(db), Options{})
	runs, other := NewRunner(db, importer, nil, open), NewRunner(db, importer, nil, open)
	t.Cleanup(runs.Stop)
	runs.Configure(&SourceConfig{URL: "http://datahub:8080", Token: "token"})

	run, err := runs.StartConfigured(ctx, "ana")
	require.NoError(t, err)
	read := func() Run {
		got, err := other.List(ctx, run.ID)
		require.NoError(t, err)
		require.Len(t, got, 1)
		return got[0]
	}
	require.Eventually(t, func() bool { p := read().Progress; return p != nil && p.Step == 2 }, 20*time.Second, 50*time.Millisecond)
	at := read()
	assert.Equal(t, StatusRunning, at.Status)
	assert.Equal(t, importSteps, at.Progress.Steps)

	require.ErrorIs(t, other.StopRun(ctx, "00000000-0000-0000-0000-000000000001", "bo"), ErrNoRun)
	require.NoError(t, other.StopRun(ctx, run.ID, "bo"))
	require.Eventually(t, func() bool { return !read().Running }, 20*time.Second, 50*time.Millisecond)
	ended := read()
	assert.Equal(t, StatusStopped, ended.Status)
	assert.Equal(t, "bo", ended.StoppedBy)
	require.ErrorIs(t, other.StopRun(ctx, run.ID, "bo"), ErrNoRun)
	done, err := runs.Imported(ctx)
	require.NoError(t, err)
	assert.False(t, done, "a stopped import is not a finished one")
}

// A run ends with its replica, and says that it can be started again.
func TestRunner_EndsWithItsReplica_RealDB(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	rn := NewRunner(db, New(catalogstore.New(db), NewStore(db), Options{}), nil,
		func(string, string) (Source, error) { return slowSource{}, nil })
	run, err := rn.Start(ctx, "http://datahub:8080", "token", "ana")
	require.NoError(t, err)
	rn.Stop()
	got, err := rn.List(ctx, run.ID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, StatusInterrupted, got[0].Status)
	assert.Contains(t, got[0].Error, "start the import again")
	assert.Empty(t, got[0].StoppedBy)
}

func TestRunner_Check_RealDB(t *testing.T) {
	asked := ""
	rn := NewRunner(nil, nil, nil, func(url, token string) (Source, error) {
		asked = url + " " + token
		if url == "" || url == "nowhere" {
			return nil, errBoom
		}
		return slowSource{}, nil
	})
	require.ErrorIs(t, rn.Check(t.Context(), "", "typed"), ErrNoSource)
	done, err := rn.Imported(t.Context())
	require.NoError(t, err)
	assert.False(t, done)
	rn.Configure(&SourceConfig{URL: "http://datahub:8080", Token: "kept"})
	require.ErrorIs(t, rn.Check(t.Context(), "", "typed"), errBoom)
	assert.Equal(t, "http://datahub:8080 kept", asked, "a token typed without an address is not used")
	assert.ErrorContains(t, rn.Check(t.Context(), "nowhere", "typed"), "opening DataHub at nowhere")
	assert.Equal(t, "nowhere typed", asked, "the kept token goes to its own address alone")
}

// A run keeps every thing it skipped, in the order it met them, though its
// report lists only the first ones.
func TestStore_KeepsEverySkip_RealDB(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	s := NewStore(db)
	run, err := s.begin(ctx, "http://datahub:8080", "ana")
	require.NoError(t, err)
	report := newReport()
	const n = skipsPerInsert + 3
	for i := range n {
		report.skip(fmt.Sprintf("urn:li:dataset:%d", i), ReasonTableau, "")
	}
	require.NoError(t, s.finish(ctx, run.ID, report, "", ""))
	got, err := s.Runs(ctx, 1, false)
	require.NoError(t, err)
	assert.Len(t, got[0].Report.Skipped, maxListed)
	assert.Equal(t, map[string]int{"tableau": n}, got[0].Report.SkippedByCode)
	var kept, inOrder int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT count(*), count(*) FILTER (WHERE urn = 'urn:li:dataset:' || place - 1) FROM
		(SELECT urn, row_number() OVER (ORDER BY position) AS place FROM catalog_import_skips WHERE import_id = $1::uuid) s`, run.ID).Scan(&kept, &inOrder))
	assert.Equal(t, n, kept)
	assert.Equal(t, n, inOrder)
}
