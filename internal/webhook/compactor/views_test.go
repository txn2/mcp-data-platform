package compactor

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// TestPassReplacesEachViewOnce covers #2140: the first pass rewrites every
// source's view, and later passes rewrite only a view whose cutover moved.
func TestPassReplacesEachViewOnce(t *testing.T) {
	r := newRig(t)
	r.sources.list = append(r.sources.list, whsource.Source{Name: "crm", Connection: "warehouse"})
	r.w.Pass(ctx)
	assert.Equal(t, []string{"esp", "crm"}, r.tables.views)
	r.w.Pass(ctx)
	assert.Equal(t, []string{"esp", "crm"}, r.tables.views, "a view whose cutover did not move is not rewritten again")
	assert.True(t, r.w.viewsCurrent)
}

// TestReplaceViewsRetriesOnlyWhatFailed: a source whose view could not be
// rewritten is tried again on the next pass, and one that was is not.
func TestReplaceViewsRetriesOnlyWhatFailed(t *testing.T) {
	r := newRig(t)
	r.tables.err["view"] = errBoom
	err := r.w.ReplaceViews(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "replacing views")
	assert.Empty(t, r.windows.cutovers, "a view that was not written stores no cutover")
	assert.False(t, r.w.viewsCurrent, "an idle pass tries it again")

	delete(r.tables.err, "view")
	require.NoError(t, r.w.ReplaceViews(ctx))
	assert.Equal(t, []string{"esp"}, r.tables.views)
	require.NoError(t, r.w.ReplaceViews(ctx))
	assert.Equal(t, []string{"esp"}, r.tables.views, "a source already rewritten is skipped")
}

// TestReplaceViewsFailures: a source list that cannot be read, a connection
// that cannot be resolved and a cutover that cannot be stored are errors.
func TestReplaceViewsFailures(t *testing.T) {
	r := newRig(t)
	r.sources.err = errBoom
	err := r.w.ReplaceViews(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "listing sources to replace their views")

	r = newRig(t)
	r.tables.err["target"] = errBoom
	err = r.w.ReplaceViews(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "resolving the connection of source esp")

	r = newRig(t)
	r.windows.err["cutover"] = errBoom
	require.Error(t, r.w.ReplaceViews(ctx))
	assert.Empty(t, r.tables.views)
}

// TestTheCutoverMovesPastAWindowOnceItIsCompacted covers #3241: a window is
// read raw until its compacted partition is registered, and the view moves
// past it only after, in the same pass; the window still receiving events
// stays raw.
func TestTheCutoverMovesPastAWindowOnceItIsCompacted(t *testing.T) {
	r := newRig(t)
	r.windows.add("esp", window, 1)
	open := r.windows.add("esp", now.Truncate(time.Hour), 1)
	r.segment(t, window, segAt{"a", 1, 0}, "a")
	r.w.Pass(ctx)
	require.NotEmpty(t, r.tables.cuts)
	last := r.tables.cuts[len(r.tables.cuts)-1]
	assert.Equal(t, open.Start, last.Before, "the compacted window is read compacted, the open one raw")
	assert.Empty(t, last.Raw)
	_, registered := r.tables.registered["esp"+window.String()]
	assert.True(t, registered, "the partition the cutover moved onto is registered")
	assert.Equal(t, open.Start, r.windows.cutovers["esp"].Before, "the stored cutover is the view's")
}

// TestAWindowCompactedAgainIsReadRawWhileItsPartitionMoves covers #3241: a
// late segment makes the view name the window and read it raw, the compaction
// waits for queries planned before, moves the partition, and the view reads
// the window compacted again; a window whose raw segments were released is
// not named.
func TestAWindowCompactedAgainIsReadRawWhileItsPartitionMoves(t *testing.T) {
	r := newRig(t)
	row := r.windows.add("esp", window, 1)
	r.windows.add("esp", now.Truncate(time.Hour), 1)
	r.segment(t, window, segAt{"a", 1, 0}, "a")
	r.w.Pass(ctx)
	require.True(t, row.compacted)

	row.segmentRecorded(now)
	r.segment(t, window, segAt{"b", 1, 5}, "b")
	var seen []whtable.Cutover
	r.tables.beforeRegister = func() { seen = append(seen, r.tables.cuts[len(r.tables.cuts)-1]) }
	r.w.Pass(ctx)
	require.Len(t, seen, 1, "the partition was moved once")
	assert.Equal(t, []time.Time{window}, seen[0].Raw, "while it moved, the view read the window raw")
	last := r.tables.cuts[len(r.tables.cuts)-1]
	assert.Empty(t, last.Raw, "once moved, the view reads it compacted again")

	row.segmentRecorded(now)
	row.rawUnregistered = now
	r.w.Pass(ctx)
	assert.Empty(t, r.windows.cutovers["esp"].Raw, "a window whose raw partition is gone is never read raw")
}

// TestSettleFor: the whole settle for a window the view has just begun to read
// raw, what is left of it for one it read raw before, none for one it does not
// read raw, and none when the setting is negative.
func TestSettleFor(t *testing.T) {
	r := newRig(t)
	r.w.tuning.ViewSettle = 10 * time.Second
	h := whstore.Window{Source: "esp", Start: window, Location: "l"}
	named := whstore.ViewCutover{Before: now, Raw: []time.Time{window}, WrittenAt: now.Add(-4 * time.Second)}
	plain := whstore.ViewCutover{Before: now}
	assert.Equal(t, 10*time.Second, r.w.settleFor([]whstore.Window{h}, plain, named))
	assert.Equal(t, 6*time.Second, r.w.settleFor([]whstore.Window{h}, named, named))
	assert.Zero(t, r.w.settleFor([]whstore.Window{h}, plain, plain))
	r.w.tuning.ViewSettle = -1
	assert.Zero(t, r.w.settleFor([]whstore.Window{h}, plain, named))

	start := time.Now()
	sleepCtx(ctx, 5*time.Millisecond)
	assert.GreaterOrEqual(t, time.Since(start), 5*time.Millisecond)
	done, cancel := context.WithCancel(ctx)
	cancel()
	sleepCtx(done, time.Hour)
}

// TestRawRetentionWaitsForTheCutover covers #3241: a compacted window's raw
// segments are released only once the view reads it compacted, and never
// while a window before it still holds the cutover back.
func TestRawRetentionWaitsForTheCutover(t *testing.T) {
	r := newRig(t)
	old := window.Add(-10 * 24 * time.Hour)
	stuck := r.windows.add("esp", old, 1)
	done := r.windows.add("esp", old.Add(time.Hour), 1)
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.segment(t, old.Add(time.Hour), segAt{"a", 2, 0}, "b")
	r.compactedOver(done)
	require.NoError(t, r.w.Retention(ctx))
	assert.True(t, done.rawUnregistered.IsZero(), "a compacted window after one never compacted is still read raw")

	r.compactedOver(stuck)
	require.NoError(t, r.w.Retention(ctx))
	assert.False(t, done.rawUnregistered.IsZero(), "once the cutover moved past it, its raw segments go")
}

// TestCompactReadsAWindowAnEarlierReleaseMerged: a window holding segments,
// an object an earlier release merged some of them into, and the hidden list
// of what it merged compacts to each event once, never reading the list.
func TestCompactReadsAWindowAnEarlierReleaseMerged(t *testing.T) {
	r := newRig(t)
	r.windows.add("esp", window, 2)
	r.segment(t, window, segAt{"replica-a", 1, 0}, "a", "b")
	r.segment(t, window, segAt{"rollup", 2, 0}, "a", "b", "c")
	dir := whlayout.WindowPrefix("esp", window)
	r.objects.put(dir+".rollup-1792174514131912179.keys", []byte(whlayout.SegmentKey("esp", window, "replica-a", 1)+"\n"))

	assert.True(t, r.w.Pass(ctx))
	row := r.windows.row(whstore.Window{Source: "esp", Start: window})
	require.True(t, row.compacted)
	assert.Equal(t, 2, row.compaction.Segments, "the hidden list is not read as a segment")
	assert.Equal(t, []string{"a", "b", "c"}, r.parquetIDs(t, row.ResourceID))
}
