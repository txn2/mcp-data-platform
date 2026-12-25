//go:build integration

package whstore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestWebhookWindowsRealDB runs a window through its whole life against a
// migrated database: segments recorded, claimed once the window has ended,
// dirtied by a segment written during the compaction, compacted again, its raw
// segments released to retention, and expired.
func TestWebhookWindowsRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)

	hour := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	current := time.Now().UTC().Truncate(time.Hour)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: hour, Length: time.Hour}))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: hour, Length: time.Hour}))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: current, Length: time.Hour}))

	claimed, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, claimed, 1, "the window still receiving events is never claimed")
	h := claimed[0]
	assert.Equal(t, hour, h.Start)
	assert.Equal(t, time.Hour, h.Length)
	assert.Equal(t, int64(2), h.Generation)
	assert.Equal(t, 1, h.Attempts)

	again, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	assert.Empty(t, again, "a claimed window is not claimed twice")

	// A segment lands while the compaction runs.
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: hour, Length: time.Hour}))
	require.NoError(t, st.RecordLocation(ctx, h, "res-1", "s3://b/resources/global/global/res-1/"))
	require.NoError(t, st.RecordCompacted(ctx, h, Compaction{
		Segments: 2, Events: 10, Duplicates: 1, Digest: "d", ResourceID: "res-1",
		Location: "s3://b/resources/global/global/res-1/",
	}))
	dirty, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, dirty, 1, "the segment written during the compaction leaves the window owed another")
	assert.Equal(t, int64(3), dirty[0].Generation)
	assert.Equal(t, "res-1", dirty[0].ResourceID)

	none, err := st.RawReleasable(ctx, "esp", time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Empty(t, none, "a dirty window's raw segments are never released")
	read, fresh, err := st.CompactedDigest(ctx, h)
	require.NoError(t, err)
	assert.Equal(t, "d", read)
	assert.False(t, fresh, "a segment recorded since the compaction leaves it stale (#2151)")

	require.NoError(t, st.RecordFailure(ctx, dirty[0], "boom", time.Hour))
	held, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	assert.Empty(t, held, "a failed window is held back")

	status, err := st.Status(ctx, "esp", time.Now())
	require.NoError(t, err)
	assert.Equal(t, 2, status.Pending)
	assert.Equal(t, 1, status.Failing)
	assert.Equal(t, "boom", status.LastError)
	require.NotNil(t, status.OldestWindow)
	assert.Equal(t, hour, *status.OldestWindow)
	assert.Nil(t, status.LastCompactedWindow)

	require.NoError(t, st.RecordCompacted(ctx, dirty[0], Compaction{Segments: 3, Events: 11, Digest: "d3", ResourceID: "res-1", Location: "loc"}))
	read, fresh, err = st.CompactedDigest(ctx, dirty[0])
	require.NoError(t, err)
	assert.Equal(t, "d3", read)
	assert.True(t, fresh)
	_, _, err = st.CompactedDigest(ctx, Window{Source: "esp", Start: hour.Add(-time.Hour)})
	require.Error(t, err, "a window with no record has no compaction")
	status, err = st.Status(ctx, "esp", time.Now())
	require.NoError(t, err)
	require.NotNil(t, status.LastCompactedWindow)
	assert.Equal(t, hour, *status.LastCompactedWindow)
	assert.Empty(t, status.LastError)

	raw, err := st.RawReleasable(ctx, "esp", time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Empty(t, raw, "nothing is released before the view has a stored cutover (#3241)")
	syncCutover(t, st, "esp")
	raw, err = st.RawReleasable(ctx, "esp", time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, raw, 1)
	require.NoError(t, st.MarkRawUnregistered(ctx, raw[0]))
	raw, err = st.RawDeletable(ctx, "esp", 0)
	require.NoError(t, err)
	require.Len(t, raw, 1)
	require.NoError(t, st.MarkRawDeleted(ctx, raw[0]))
	raw, err = st.RawDeletable(ctx, "esp", 0)
	require.NoError(t, err)
	assert.Empty(t, raw)

	ids, err := st.ResourceIDs(ctx, "esp")
	require.NoError(t, err)
	assert.Equal(t, []string{"res-1"}, ids)

	byRes, err := st.SourcesForResources(ctx, []string{"res-1", "other"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"res-1": "esp"}, byRes)

	exp, err := st.Expirable(ctx, "esp", time.Now(), 0)
	require.NoError(t, err)
	require.Len(t, exp, 1, "only the window that has ended is expirable")
	require.NoError(t, st.MarkUnregistered(ctx, exp[0]))
	require.NoError(t, st.MarkExpired(ctx, exp[0]))
	exp, err = st.Expirable(ctx, "esp", time.Now(), 0)
	require.NoError(t, err)
	assert.Empty(t, exp)

	// A segment landing in an expired window makes it expirable again, so its
	// raw objects are deleted rather than served by the view.
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: hour, Length: time.Hour}))
	exp, err = st.Expirable(ctx, "esp", time.Now(), 0)
	require.NoError(t, err)
	assert.Len(t, exp, 1)
	late, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	assert.Empty(t, late, "an expired window is never compacted again")

	byRes, err = st.SourcesForResources(ctx, []string{"res-1"})
	require.NoError(t, err)
	assert.Empty(t, byRes)

	assert.ErrorIs(t, st.MarkExpired(ctx, Window{Source: "esp", Start: hour.Add(-10 * time.Hour)}), ErrChanged)
}

// TestWebhookWindowLengthRealDB proves the claim reads each window's own
// length: a one-minute window is owed a compaction a minute after it starts,
// an hour window only once its hour has ended, and a window a longer setting
// lands a segment in is lengthened rather than compacted early.
func TestWebhookWindowLengthRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)

	start := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: time.Minute}))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start.Add(time.Minute), Length: time.Minute}))

	got, err := st.ClaimOwed(ctx, start.Add(59*time.Second), time.Minute, 10)
	require.NoError(t, err)
	assert.Empty(t, got, "a one-minute window is not owed before its minute ends")
	got, err = st.ClaimOwed(ctx, start.Add(time.Minute), time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, start, got[0].Start)
	assert.Equal(t, time.Minute, got[0].Length)

	// The setting is raised to an hour and a segment lands in the window that
	// started at 10:01: it becomes an hour long and is held until 11:01.
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start.Add(time.Minute), Length: time.Hour}))
	got, err = st.ClaimOwed(ctx, start.Add(30*time.Minute), time.Minute, 10)
	require.NoError(t, err)
	assert.Empty(t, got, "a lengthened window is not compacted while its new length runs")
	got, err = st.ClaimOwed(ctx, start.Add(61*time.Minute), time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, time.Hour, got[0].Length)

	// Lowering it never shortens a window already recorded.
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start.Add(2 * time.Hour), Length: time.Hour}))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start.Add(2 * time.Hour), Length: time.Minute}))
	exp, err := st.Expirable(ctx, "esp", start.Add(2*time.Hour+30*time.Minute), 0)
	require.NoError(t, err)
	for _, w := range exp {
		assert.NotEqual(t, start.Add(2*time.Hour), w.Start, "a window is expirable only once its full length has ended")
	}
}

// TestWebhookStatsRealDB records counts and rejections and reads them back
// the way the source's page does.
func TestWebhookStatsRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)
	now := time.Now().UTC()

	require.NoError(t, st.RecordCounts(ctx, []Count{
		{Source: "esp", Minute: now, Outcome: "accepted", Count: 3},
		{Source: "esp", Minute: now, Outcome: "accepted", Count: 2},
		{Source: "esp", Minute: now.Add(-3 * time.Hour), Outcome: "unauthorized", Count: 4},
		{Source: "gone", Minute: now, Outcome: "accepted", Count: 9},
	}))
	require.NoError(t, st.RecordCounts(ctx, nil))

	// Sixty rejections two minutes apart: too far apart to be one run, so
	// each is a row and the trim keeps the outcome's newest 50.
	rej := make([]Rejection, 0, 61)
	for i := range 60 {
		rej = append(rej, Rejection{Source: "esp", At: now.Add(time.Duration(i-60) * 2 * time.Minute), Outcome: "unauthorized", Reason: "the signature does not match"})
	}
	rej = append(rej, Rejection{Source: "gone", At: now, Outcome: "unauthorized"})
	require.NoError(t, st.RecordRejections(ctx, rej))
	require.NoError(t, st.RecordRejections(ctx, nil))

	status, err := st.Status(ctx, "esp", now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"accepted": 5}, status.LastHour)
	assert.Equal(t, map[string]int64{"accepted": 5, "unauthorized": 4}, status.LastDay)
	assert.Len(t, status.Rejections, maxRejections, "a source keeps its newest 50 rejections of an outcome")
	assert.Nil(t, status.LastSegmentAt)
	assert.Equal(t, 0, status.Pending)

	require.NoError(t, st.PruneCounts(ctx, now.Add(-time.Hour)))
	status, err = st.Status(ctx, "esp", now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"accepted": 5}, status.LastDay)
}

// TestDeleteExpiredRealDB covers #1904: the record of a window expired before
// the cutoff is removed; one expired after it, one never expired, and one a
// segment landed in after it expired are kept.
func TestDeleteExpiredRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)
	old := time.Now().UTC().AddDate(0, 0, -100)
	_, err = db.ExecContext(ctx, `INSERT INTO webhook_windows (source, window_start, window_seconds, last_segment_at, expired_at) VALUES
		('esp', $1::timestamptz, 3600, $1::timestamptz, $1::timestamptz + interval '1 hour'),
		('esp', $1::timestamptz + interval '1 hour', 3600, $1::timestamptz, NOW()),
		('esp', $1::timestamptz + interval '2 hour', 3600, $1::timestamptz, NULL),
		('esp', $1::timestamptz + interval '3 hour', 3600, NOW(), $1::timestamptz + interval '1 hour')`, old)
	require.NoError(t, err)

	n, err := st.DeleteExpired(ctx, time.Now().UTC().AddDate(0, 0, -90))
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM webhook_windows`).Scan(&left))
	assert.Equal(t, 3, left)
	var gone int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM webhook_windows WHERE window_start = $1`, old).Scan(&gone))
	assert.Zero(t, gone, "the window expired before the cutoff is the one removed")
}

// TestWebhookOverviewRealDB reads the overview of every source against a
// migrated database (#1979): each source's counts and windows in one pass, a
// failing window's count and error, the series whose totals over the hour are
// the counts table's for the same bound, and the newest rejections of every
// source with the source each came from.
func TestWebhookOverviewRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	now := time.Now().UTC()

	empty, err := st.Overview(ctx, "", now, Span{Since: now.Add(-time.Hour), Step: time.Minute})
	require.NoError(t, err)
	assert.Empty(t, empty.Summaries)
	assert.NotNil(t, empty.Volume)
	assert.Empty(t, empty.Volume)
	assert.NotNil(t, empty.Rejections)
	assert.Empty(t, empty.Rejections)

	_, err = db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch'), ('crm', 'scratch'), ('quiet', 'scratch')`)
	require.NoError(t, err)
	require.NoError(t, st.RecordCounts(ctx, []Count{
		{Source: "esp", Minute: now, Outcome: "accepted", Count: 3},
		{Source: "esp", Minute: now.Add(-2 * time.Minute), Outcome: "accepted", Count: 2},
		{Source: "esp", Minute: now.Add(-5 * time.Minute), Outcome: "unauthorized", Count: 1},
		{Source: "esp", Minute: now.Add(-3 * time.Hour), Outcome: "accepted", Count: 7},
		{Source: "crm", Minute: now.Add(-10 * time.Minute), Outcome: "accepted", Count: 4},
	}))
	window := now.Truncate(time.Minute).Add(-10 * time.Minute)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: window, Length: time.Minute}))
	claimed, err := st.ClaimOwed(ctx, now, time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.NoError(t, st.RecordFailure(ctx, claimed[0], "segment k: not gzip", time.Hour))
	require.NoError(t, st.RecordRejections(ctx, []Rejection{
		{Source: "esp", At: now.Add(-time.Second), Outcome: "unauthorized", Reason: "the signature does not match"},
		{Source: "crm", At: now, Outcome: "too_large", Reason: "the body is over the limit"},
	}))

	ov, err := st.Overview(ctx, "", now, Span{Since: now.Add(-time.Hour), Step: time.Minute})
	require.NoError(t, err)

	esp := ov.Summaries["esp"]
	assert.Equal(t, map[string]int64{"accepted": 5, "unauthorized": 1}, esp.LastHour)
	assert.Equal(t, map[string]int64{"accepted": 12, "unauthorized": 1}, esp.LastDay)
	require.NotNil(t, esp.LastSegmentAt)
	assert.Equal(t, 1, esp.Pending)
	assert.Equal(t, 1, esp.Failing)
	assert.Equal(t, "segment k: not gzip", esp.LastError)
	assert.Zero(t, esp.SegmentsOpenWindow, "the window recorded has ended")
	assert.Equal(t, int64(1), esp.SegmentsPerWindowP95, "one segment recorded against the one window of the day")

	crm := ov.Summaries["crm"]
	assert.Equal(t, map[string]int64{"accepted": 4}, crm.LastHour)
	assert.Nil(t, crm.LastSegmentAt)
	_, hasQuiet := ov.Summaries["quiet"]
	assert.False(t, hasQuiet, "a source with neither counts nor windows has no summary")

	var series, table int64
	for _, p := range ov.Volume {
		series += p.Count
		assert.Equal(t, p.At, p.At.Truncate(time.Minute), "a one-minute bucket starts on a minute")
	}
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(count), 0) FROM webhook_request_counts WHERE minute >= $1`, ov.Since).Scan(&table))
	assert.Equal(t, int64(10), table)
	assert.Equal(t, table, series, "the series over the hour sums to the counts table's rows for the same bound")

	day, err := st.Overview(ctx, "", now, Span{Since: now.Add(-24 * time.Hour), Step: 15 * time.Minute})
	require.NoError(t, err)
	series = 0
	for _, p := range day.Volume {
		series += p.Count
		assert.Zero(t, p.At.Unix()%900, "a fifteen-minute bucket starts on a multiple of fifteen minutes")
	}
	assert.Equal(t, int64(17), series)

	require.Len(t, ov.Rejections, 2)
	assert.Equal(t, "crm", ov.Rejections[0].Source, "newest first")
	assert.Equal(t, "the body is over the limit", ov.Rejections[0].Reason)
	assert.Equal(t, "esp", ov.Rejections[1].Source)
	assert.Equal(t, "the signature does not match", ov.Rejections[1].Reason)
}

// TestRejectionsSurviveABurstRealDB is #2001's acceptance against a migrated
// database: five unauthorized rejections, then five hundred rate_limited ones
// in batches the way the receiver flushes them. The source's page and the
// overview still list all five unauthorized rows with their reasons, and the
// burst is one row that counts it.
func TestRejectionsSurviveABurstRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Microsecond)

	reasons := []string{
		"the signature header is missing",
		"the signature does not match",
		"the timestamp is outside the tolerance window",
		"the timestamp header is missing",
		"the signature does not match",
	}
	for i, reason := range reasons {
		// A minute and more apart, so each attempt is a row of its own.
		require.NoError(t, st.RecordRejections(ctx, []Rejection{{
			Source: "esp", At: now.Add(time.Duration(i-10) * 2 * time.Minute), Outcome: "unauthorized", Reason: reason,
		}}))
	}
	for batch := range 10 {
		burst := make([]Rejection, 0, 50)
		for i := range 50 {
			burst = append(burst, Rejection{
				Source: "esp", At: now.Add(time.Duration(batch*50+i) * time.Millisecond),
				Outcome: "rate_limited", Reason: "the source's rate limit was reached",
			})
		}
		require.NoError(t, st.RecordRejections(ctx, burst))
	}

	unauthorized := func(rs []Rejection) []string {
		out := make([]string, 0, len(rs))
		for _, r := range rs {
			if r.Outcome == "unauthorized" {
				out = append(out, r.Reason)
			}
		}
		return out
	}
	want := []string{reasons[4], reasons[3], reasons[2], reasons[1], reasons[0]}

	status, err := st.Status(ctx, "esp", now)
	require.NoError(t, err)
	require.Len(t, status.Rejections, 6, "five unauthorized rows and one for the burst")
	assert.Equal(t, "rate_limited", status.Rejections[0].Outcome, "newest first")
	assert.Equal(t, int64(500), status.Rejections[0].Count)
	assert.Equal(t, now, status.Rejections[0].FirstAt)
	assert.Equal(t, now.Add(499*time.Millisecond), status.Rejections[0].At)
	assert.Equal(t, want, unauthorized(status.Rejections))

	ov, err := st.Overview(ctx, "", now, Span{Since: now.Add(-time.Hour), Step: time.Minute})
	require.NoError(t, err)
	assert.Equal(t, want, unauthorized(ov.Rejections))
}

// TestAckLatencyRealDB writes two replicas' latency for one minute and a
// third for another, and reads it back: bucket counts summed, the slowest
// kept with its stages, the hour told apart from the day, a source filter
// applied, and the minute pruned with the counts (#2107).
func TestAckLatencyRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch'), ('crm', 'scratch')`)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Minute)
	recent, earlier := now.Add(-5*time.Minute), now.Add(-3*time.Hour)
	one := func(source string, minute time.Time, acks ...SlowAck) Latency {
		l := Latency{Source: source, Minute: minute}
		for _, a := range acks {
			l.Observe(a)
		}
		return l
	}
	require.NoError(t, st.RecordLatency(ctx, []Latency{
		one("esp", recent, SlowAck{At: recent, TotalMS: 8}, SlowAck{At: recent, TotalMS: 40, BufferMS: 5, MarkMS: 10, PutMS: 25}),
		one("esp", earlier, SlowAck{At: earlier, TotalMS: 2600, BufferMS: 1, MarkMS: 2500, PutMS: 99}),
		one("crm", recent, SlowAck{At: recent, TotalMS: 3}),
		one("gone", recent, SlowAck{At: recent, TotalMS: 3}),
	}))
	// A second replica's deliveries in the same minute add to the row.
	require.NoError(t, st.RecordLatency(ctx, []Latency{
		one("esp", recent, SlowAck{At: recent.Add(time.Second), TotalMS: 9}, SlowAck{At: recent, TotalMS: 20}),
	}))

	status, err := st.Status(ctx, "esp", now)
	require.NoError(t, err)
	assert.Equal(t, int64(4), status.AckLastHour.Count, "both replicas' deliveries in the minute are summed")
	assert.Equal(t, int64(40), status.AckLastHour.MaxMS, "the slower of the two replicas' slowest is kept")
	require.NotNil(t, status.AckLastHour.Slowest)
	assert.Equal(t, SlowAck{At: recent, TotalMS: 40, BufferMS: 5, MarkMS: 10, PutMS: 25}, *status.AckLastHour.Slowest)
	assert.Equal(t, int64(10), status.AckLastHour.P50MS)
	assert.Equal(t, int64(5), status.AckLastDay.Count)
	assert.Equal(t, int64(2600), status.AckLastDay.MaxMS)
	assert.Equal(t, int64(2500), status.AckLastDay.Slowest.MarkMS, "the day's slowest names the stage that was slow")

	ov, err := st.Overview(ctx, "crm", now, Span{Since: now.Add(-time.Hour), Step: time.Minute})
	require.NoError(t, err)
	require.Len(t, ov.Summaries, 1, "a source filter reads that source alone")
	assert.Equal(t, int64(1), ov.Summaries["crm"].AckLastDay.Count)

	require.NoError(t, st.PruneCounts(ctx, now.Add(-time.Hour)))
	status, err = st.Status(ctx, "esp", now)
	require.NoError(t, err)
	assert.Equal(t, int64(4), status.AckLastDay.Count, "the minute older than the prune bound is gone")
}

// TestIdentifiedRejectionsRealDB keeps a refused delivery's hash and event
// ids, never folds it into a run, and reads it back only within the range and
// for the source asked for (#2107).
func TestIdentifiedRejectionsRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch'), ('crm', 'scratch')`)
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, st.RecordRejections(ctx, []Rejection{
		{Source: "esp", At: now.Add(-3 * time.Hour), Outcome: "sender_gone", Reason: "gone", RequestHash: "h0", EventIDs: []string{"old"}},
		{Source: "esp", At: now.Add(-2 * time.Second), Outcome: "sender_gone", Reason: "gone", RequestHash: "h1", EventIDs: []string{"a", "b"}},
		{Source: "esp", At: now.Add(-time.Second), Outcome: "sender_gone", Reason: "gone", RequestHash: "h2", EventIDs: []string{"c"}},
		{Source: "crm", At: now, Outcome: "unauthorized", Reason: "bad"},
	}))
	require.NoError(t, st.RecordRejections(ctx, []Rejection{{Source: "esp", At: now, Outcome: "sender_gone", Reason: "gone"}}))

	status, err := st.Status(ctx, "esp", now)
	require.NoError(t, err)
	require.Len(t, status.Rejections, 4, "no rejection is folded into one that names its events")
	assert.Empty(t, status.Rejections[0].EventIDs)
	assert.NotNil(t, status.Rejections[0].EventIDs, "no ids is an empty list")
	assert.Equal(t, []string{"c"}, status.Rejections[1].EventIDs)
	assert.Equal(t, "h1", status.Rejections[2].RequestHash)
	assert.Equal(t, []string{"a", "b"}, status.Rejections[2].EventIDs)

	ov, err := st.Overview(ctx, "esp", now, Span{Since: now.Add(-time.Hour), Step: time.Minute})
	require.NoError(t, err)
	assert.Len(t, ov.Rejections, 3, "the rejection older than the range is left out")
	for _, r := range ov.Rejections {
		assert.Equal(t, "esp", r.Source)
	}
	all, err := st.Overview(ctx, "", now, Span{Since: now.Add(-24 * time.Hour), Step: 15 * time.Minute})
	require.NoError(t, err)
	assert.Len(t, all.Rejections, 5)
}

// TestWebhookSpoolStateRealDB writes a receiver's spool state twice and reads
// it back, and removes a replica that stopped reporting a week ago (#2121).
func TestWebhookSpoolStateRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	oldest := now.Add(-time.Minute)
	require.NoError(t, st.RecordSpool(ctx, SpoolState{
		Replica: "gone", Dir: "/s", StartedAt: now.Add(-9 * 24 * time.Hour), UpdatedAt: now.Add(-8 * 24 * time.Hour),
	}))
	require.NoError(t, st.RecordSpool(ctx, SpoolState{Replica: "mcp-0", Dir: "/s", Events: 1, StartedAt: now, UpdatedAt: now}))
	require.NoError(t, st.RecordSpool(ctx, SpoolState{
		Replica: "mcp-0", Dir: "/s", Bytes: 99, Events: 3, Files: 1, Oldest: &oldest, MaxBytes: 1 << 30,
		MaxAge: time.Hour, Drained: 7, DrainFailures: 1, LastError: "boom", StartedAt: now, UpdatedAt: now,
	}))
	got, err := st.SpoolStates(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1, "the replica that stopped reporting a week ago is removed")
	assert.Equal(t, "mcp-0", got[0].Replica)
	assert.Equal(t, int64(3), got[0].Events)
	assert.Equal(t, time.Hour, got[0].MaxAge)
	require.NotNil(t, got[0].Oldest)
	assert.True(t, oldest.Equal(*got[0].Oldest))
	assert.Equal(t, "boom", got[0].LastError)
}

// TestRawRegistrableRealDB covers #2133 against a migrated database: the
// windows a retention pass registers raw partitions for, by when their last
// segment was written and whether their segments were released.
func TestRawRegistrableRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)

	current := time.Now().UTC().Truncate(time.Hour)
	older := current.Add(-3 * time.Hour)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: current, Length: time.Hour}))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: older, Length: time.Hour}))
	_, err = db.ExecContext(ctx, `UPDATE webhook_windows SET last_segment_at = NOW() - INTERVAL '3 hours' WHERE window_start = $1`, older)
	require.NoError(t, err)

	since := time.Now().Add(-time.Hour)
	got, err := st.RawRegistrable(ctx, "esp", since)
	require.NoError(t, err)
	require.Len(t, got, 1, "only the window written since")
	assert.Equal(t, current, got[0].Start)

	require.NoError(t, st.MarkRawDeleted(ctx, got[0]))
	got, err = st.RawRegistrable(ctx, "esp", since)
	require.NoError(t, err)
	assert.Empty(t, got, "a window whose segments were released holds none")
	_, err = db.ExecContext(ctx, `UPDATE webhook_windows SET raw_deleted_at = NOW() - INTERVAL '1 minute' WHERE window_start = $1`, current)
	require.NoError(t, err)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: current, Length: time.Hour}))
	got, err = st.RawRegistrable(ctx, "esp", since)
	require.NoError(t, err)
	assert.Len(t, got, 1, "a segment landing after the release brings it back")
}

// TestLiveWindowsRealDB: Live lists a source's windows not yet expired,
// oldest first, and nothing of another source (#2836).
func TestLiveWindowsRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('inbox', 'scratch'), ('other', 'scratch')`)
	require.NoError(t, err)
	a := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	b := a.Add(time.Hour)
	for _, start := range []time.Time{b, a} {
		require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "inbox", Start: start, Length: time.Hour, Bytes: 10}))
	}
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "other", Start: a, Length: time.Hour, Bytes: 10}))

	live, err := st.Live(ctx, "inbox")
	require.NoError(t, err)
	require.Len(t, live, 2)
	assert.Equal(t, a, live[0].Start.UTC())
	assert.Equal(t, b, live[1].Start.UTC())

	require.NoError(t, st.MarkExpired(ctx, live[0]))
	live, err = st.Live(ctx, "inbox")
	require.NoError(t, err)
	require.Len(t, live, 1, "an expired window serves no events")
	assert.Equal(t, b, live[0].Start.UTC())
}

// TestRetentionStepsRealDB covers #3037 against a migrated database: each of
// the two things retention takes away leaves the tables in one step and its
// files in another, the second only once the delay has passed since the first,
// and a segment landing in between voids the first.
func TestRetentionStepsRealDB(t *testing.T) {
	const delay = time.Hour
	type step struct {
		begin  func(*Store) ([]Window, error)
		finish func(*Store) ([]Window, error)
		first  func(*Store, Window) error
		last   func(*Store, Window) error
		column string
	}
	ctx := context.Background()
	for name, s := range map[string]step{
		"raw segments": {
			begin: func(st *Store) ([]Window, error) {
				if _, err := st.SyncCutover(ctx, "esp", false, func(ViewCutover) error { return nil }); err != nil {
					return nil, err
				}
				return st.RawReleasable(ctx, "esp", time.Now().Add(time.Minute))
			},
			finish: func(st *Store) ([]Window, error) { return st.RawDeletable(ctx, "esp", delay) },
			first:  func(st *Store, w Window) error { return st.MarkRawUnregistered(ctx, w) },
			last:   func(st *Store, w Window) error { return st.MarkRawDeleted(ctx, w) },
			column: "raw_unregistered_at",
		},
		"whole window": {
			// The raw partition goes first (#3240); how long before the other
			// is TestExpiryTakesTheRawPartitionFirstRealDB's.
			begin: func(st *Store) ([]Window, error) {
				raw, err := st.ExpiryRawReleasable(ctx, "esp", time.Now())
				if err != nil {
					return nil, err
				}
				for _, w := range raw {
					if err := st.MarkRawUnregistered(ctx, w); err != nil {
						return nil, err
					}
				}
				return st.Expirable(ctx, "esp", time.Now(), 0)
			},
			finish: func(st *Store) ([]Window, error) { return st.ExpiryDeletable(ctx, "esp", delay) },
			first:  func(st *Store, w Window) error { return st.MarkUnregistered(ctx, w) },
			last:   func(st *Store, w Window) error { return st.MarkExpired(ctx, w) },
			column: "unregistered_at",
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := testdb.New(t)
			st := New(db)
			_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
			require.NoError(t, err)
			start := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
			require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: time.Hour, Bytes: 10}))
			compact := func() {
				got, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 5)
				require.NoError(t, err)
				require.Len(t, got, 1)
				require.NoError(t, st.RecordCompacted(ctx, got[0], Compaction{Digest: "d", ResourceID: "r", Location: "l"}))
			}
			read := func(f func(*Store) ([]Window, error)) []Window {
				got, err := f(st)
				require.NoError(t, err)
				return got
			}
			// age moves every time the window holds an hour and more into the
			// past, which is what the delay passing looks like.
			age := func() {
				_, err := db.ExecContext(ctx, `UPDATE webhook_windows SET last_segment_at = last_segment_at - INTERVAL '61 minutes',
					raw_unregistered_at = raw_unregistered_at - INTERVAL '61 minutes', unregistered_at = unregistered_at - INTERVAL '61 minutes'`)
				require.NoError(t, err)
			}
			compact()

			owed := read(s.begin)
			require.Len(t, owed, 1)
			assert.Empty(t, read(s.finish), "nothing is deleted before it is unregistered")
			require.NoError(t, s.first(st, owed[0]))
			assert.Empty(t, read(s.begin), "it is unregistered once")
			assert.Empty(t, read(s.finish), "and nothing is deleted before the delay")
			registrable, err := st.RawRegistrable(ctx, "esp", start)
			require.NoError(t, err)
			assert.Empty(t, registrable, "and the raw partition is not put back")

			// An administrator's partition sync puts it back: start over.
			age()
			require.NoError(t, st.RestartReleases(ctx, "esp"))
			assert.Empty(t, read(s.finish))
			owed = read(s.begin)
			require.Len(t, owed, 1)
			require.NoError(t, s.first(st, owed[0]))

			// So does a segment landing in the window.
			age()
			require.Len(t, read(s.finish), 1)
			require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: time.Hour, Bytes: 10}))
			assert.Empty(t, read(s.finish), "the new segment's events are in no file that was read")
			require.ErrorIs(t, s.last(st, owed[0]), ErrChanged, "nor is a window chosen before it landed finished")
			claimed, err := st.ClaimOwed(ctx, time.Now(), time.Minute, 5)
			require.NoError(t, err)
			if s.column == "unregistered_at" {
				assert.Empty(t, claimed, "a window being expired is not compacted")
			} else {
				require.Len(t, claimed, 1, "the window is owed a compaction")
				require.NoError(t, st.RecordCompacted(ctx, claimed[0], Compaction{Digest: "d2", ResourceID: "r", Location: "l"}))
			}

			owed = read(s.begin)
			require.Len(t, owed, 1)
			require.NoError(t, s.first(st, owed[0]))
			age()
			owed = read(s.finish)
			require.Len(t, owed, 1)
			require.NoError(t, s.last(st, owed[0]))
			assert.Empty(t, read(s.finish), "it is finished once")
			assert.Empty(t, read(s.begin))
		})
	}
}

// TestExpiryTakesTheRawPartitionFirstRealDB covers the double count of #3240: a
// compacted window's raw partition is unregistered first, and the window is
// expirable only once that has stood for the delay. One never compacted has no
// second partition to wait for.
func TestExpiryTakesTheRawPartitionFirstRealDB(t *testing.T) {
	const delay = time.Hour
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)
	start := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: time.Hour, Bytes: 10}))
	raw := func() []Window {
		got, err := st.ExpiryRawReleasable(ctx, "esp", time.Now())
		require.NoError(t, err)
		return got
	}
	expirable := func() []Window {
		got, err := st.Expirable(ctx, "esp", time.Now(), delay)
		require.NoError(t, err)
		return got
	}
	age := func() {
		_, err := db.ExecContext(ctx, `UPDATE webhook_windows SET last_segment_at = last_segment_at - INTERVAL '61 minutes',
			raw_unregistered_at = raw_unregistered_at - INTERVAL '61 minutes'`)
		require.NoError(t, err)
	}
	assert.Empty(t, raw())
	assert.Len(t, expirable(), 1, "a window never compacted leaves in one step")

	claimed, err := st.ClaimOwed(ctx, time.Now(), time.Hour, 5)
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.NoError(t, st.RecordCompacted(ctx, claimed[0], Compaction{Digest: "d", ResourceID: "r", Location: "l"}))
	assert.Empty(t, expirable(), "its raw partition goes first")
	owed := raw()
	require.Len(t, owed, 1)
	require.NoError(t, st.MarkRawUnregistered(ctx, owed[0]))
	assert.Empty(t, raw(), "once")
	assert.Empty(t, expirable(), "and the compacted one waits for the delay")
	age()
	assert.Len(t, expirable(), 1)

	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: time.Hour, Bytes: 10}))
	assert.Empty(t, expirable(), "a segment landing since may have put the raw partition back")
	assert.Len(t, raw(), 1)
	early, err := st.ExpiryRawReleasable(ctx, "esp", start)
	require.NoError(t, err)
	assert.Empty(t, early, "a window not past retention is left")
}

// TestExpiryWaitsForACompactionRealDB: a window a compaction holds is neither
// chosen for expiry nor recorded as unregistered, since the compaction would
// register its partition again; one owed a compaction its last read segments
// cannot satisfy is made so by OweCompaction, once.
func TestExpiryWaitsForACompactionRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)
	start := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: time.Hour, Bytes: 10}))
	before, err := st.Expirable(ctx, "esp", time.Now(), 0)
	require.NoError(t, err)
	require.Len(t, before, 1)

	claimed, err := st.ClaimOwed(ctx, time.Now(), time.Hour, 5)
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	held, err := st.Expirable(ctx, "esp", time.Now(), 0)
	require.NoError(t, err)
	assert.Empty(t, held)
	require.ErrorIs(t, st.MarkUnregistered(ctx, before[0]), ErrChanged)

	require.NoError(t, st.RecordCompacted(ctx, claimed[0], Compaction{Digest: "d"}))
	require.NoError(t, st.OweCompaction(ctx, claimed[0]))
	require.ErrorIs(t, st.OweCompaction(ctx, claimed[0]), ErrChanged)
	owed, err := st.ClaimOwed(ctx, time.Now(), time.Hour, 5)
	require.NoError(t, err)
	require.Len(t, owed, 1)
	assert.Equal(t, claimed[0].Generation+1, owed[0].Generation)
}

// syncCutover stores the cutover source's windows give, as writing its view
// does.
func syncCutover(t *testing.T, st *Store, source string) ViewCutover {
	t.Helper()
	synced, err := st.SyncCutover(context.Background(), source, false, func(ViewCutover) error { return nil })
	require.NoError(t, err)
	return synced.Next
}

// TestViewCutoverRealDB covers #3241 against a migrated database: the cutover
// is the start of the earliest window never compacted, it never moves back, a
// window before it that a late segment reopened is named while its raw segments
// are all there, and raw retention releases only below it and never a window it
// names.
func TestViewCutoverRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch')`)
	require.NoError(t, err)

	none := syncCutover(t, st, "esp")
	assert.True(t, none.Before.IsZero(), "a source with no window reads every window raw")
	assert.Empty(t, none.Raw)

	base := time.Now().UTC().Truncate(time.Hour).Add(-72 * time.Hour)
	a, b, c := base, base.Add(time.Hour), base.Add(2*time.Hour)
	for _, w := range []time.Time{a, b, c} {
		require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: w, Length: time.Hour, Bytes: 10}))
	}
	compact := func(w time.Time) {
		t.Helper()
		_, err := db.ExecContext(ctx, `UPDATE webhook_windows SET compacted_generation = generation, compacted_at = NOW(), location = 'l'
			WHERE source = 'esp' AND window_start = $1`, w)
		require.NoError(t, err)
	}
	compact(a)
	compact(c)
	got := syncCutover(t, st, "esp")
	assert.Equal(t, b, got.Before, "the earliest window never compacted holds the cutover")
	assert.Empty(t, got.Raw)
	_, err = db.ExecContext(ctx, `UPDATE webhook_windows SET last_segment_at = NOW() - INTERVAL '10 days'`)
	require.NoError(t, err)
	released, err := st.RawReleasable(ctx, "esp", time.Now())
	require.NoError(t, err)
	require.Len(t, released, 1, "a compacted window after the cutover is still read raw")
	assert.Equal(t, a, released[0].Start)

	compact(b)
	got = syncCutover(t, st, "esp")
	assert.Equal(t, c.Add(time.Hour), got.Before, "with every window compacted, the end of the latest")

	// A late segment reopens a; its raw segments are all there, so it is named.
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: a, Length: time.Hour, Bytes: 10}))
	got = syncCutover(t, st, "esp")
	assert.Equal(t, []time.Time{a}, got.Raw)
	assert.Equal(t, c.Add(time.Hour), got.Before, "the cutover never moves back")
	_, err = db.ExecContext(ctx, `UPDATE webhook_windows SET last_segment_at = NOW() - INTERVAL '10 days'`)
	require.NoError(t, err)
	compact(a)
	released, err = st.RawReleasable(ctx, "esp", time.Now())
	require.NoError(t, err)
	for _, w := range released {
		assert.NotEqual(t, a, w.Start, "a window the stored cutover names is not released")
	}

	// Released, a window reopened by a late segment stays compacted.
	_, err = db.ExecContext(ctx, `UPDATE webhook_windows SET raw_unregistered_at = NOW() - INTERVAL '9 days' WHERE window_start = $1`, b)
	require.NoError(t, err)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: b, Length: time.Hour, Bytes: 10}))
	got = syncCutover(t, st, "esp")
	assert.NotContains(t, got.Raw, b, "a window whose raw partition was released is read compacted")
}
