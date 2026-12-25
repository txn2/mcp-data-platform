package whstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The real-database tests (store_realdb_integration_test.go) prove the SQL.
// These prove what each method does with what the database answers,
// including every way it can fail.

var (
	ctx     = context.Background()
	start   = time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	errDown = errors.New("down")
)

func newMock(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

func windowRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"source", "window_start", "window_seconds", "generation", "resource_id", "location", "attempts"})
}

func TestMarkSegment(t *testing.T) {
	st, mock := newMock(t)
	mock.ExpectExec(`INSERT INTO webhook_windows`).WithArgs("esp", start, 300, int64(0), int64(0)).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: 5 * time.Minute}))
	mock.ExpectExec(`INSERT INTO webhook_windows`).WithArgs("esp", start, 300, int64(4096), int64(12)).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: 5 * time.Minute, Bytes: 4096, Events: 12}), "a written segment counts its bytes and events")
	mock.ExpectExec(`INSERT INTO webhook_windows`).WillReturnError(errDown)
	assert.Error(t, st.MarkSegment(ctx, SegmentMark{Source: "esp", Start: start, Length: 5 * time.Minute}))
}

func TestClaimOwed(t *testing.T) {
	st, mock := newMock(t)
	mock.ExpectQuery(`UPDATE webhook_windows h`).WillReturnRows(windowRows().AddRow("esp", start, 300, 3, "r", "l", 1))
	got, err := st.ClaimOwed(ctx, start, time.Minute, 5)
	require.NoError(t, err)
	assert.Equal(t, []Window{{Source: "esp", Start: start, Length: 5 * time.Minute, Generation: 3, ResourceID: "r", Location: "l", Attempts: 1}}, got)

	mock.ExpectQuery(`UPDATE webhook_windows h`).WillReturnError(errDown)
	_, err = st.ClaimOwed(ctx, start, time.Minute, 5)
	assert.Error(t, err)

	mock.ExpectQuery(`UPDATE webhook_windows h`).WillReturnRows(sqlmock.NewRows([]string{"source"}).AddRow("esp"))
	_, err = st.ClaimOwed(ctx, start, time.Minute, 5)
	assert.Error(t, err)

	mock.ExpectQuery(`UPDATE webhook_windows h`).WillReturnRows(windowRows().AddRow("esp", start, 300, 3, "r", "l", 1).RowError(0, errDown))
	_, err = st.ClaimOwed(ctx, start, time.Minute, 5)
	assert.Error(t, err)
}

func TestRecordWrites(t *testing.T) {
	st, mock := newMock(t)
	h := Window{Source: "esp", Start: start, Length: time.Hour, Generation: 2}

	mock.ExpectExec(`UPDATE webhook_windows\s+SET compacted_generation`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.RecordCompacted(ctx, h, Compaction{}))
	mock.ExpectExec(`UPDATE webhook_windows\s+SET compacted_generation`).WillReturnResult(sqlmock.NewResult(0, 0))
	assert.ErrorIs(t, st.RecordCompacted(ctx, h, Compaction{}), ErrNotFound)
	mock.ExpectExec(`UPDATE webhook_windows\s+SET compacted_generation`).WillReturnError(errDown)
	assert.Error(t, st.RecordCompacted(ctx, h, Compaction{}))

	mock.ExpectExec(`SET resource_id`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.RecordLocation(ctx, h, "r", "l"))
	mock.ExpectExec(`SET resource_id`).WillReturnError(errDown)
	assert.Error(t, st.RecordLocation(ctx, h, "r", "l"))

	mock.ExpectExec(`SET last_error`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.RecordFailure(ctx, h, "x", time.Minute))
	mock.ExpectExec(`SET last_error`).WillReturnError(errDown)
	assert.Error(t, st.RecordFailure(ctx, h, "x", time.Minute))

	mock.ExpectExec(`SET raw_unregistered_at = NOW\(\) WHERE source = \$1 AND window_start = \$2 AND generation = \$3$`).
		WithArgs("esp", start, h.Generation).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.MarkRawUnregistered(ctx, h))
	mock.ExpectExec(`SET generation = generation \+ 1 .* AND generation = compacted_generation`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, st.OweCompaction(ctx, h), ErrChanged, "a window that moved on is left as it is")
	mock.ExpectExec(`UPDATE webhook_windows\s+SET raw_unregistered_at = CASE`).WithArgs("esp").WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, st.RestartReleases(ctx, "esp"))
	mock.ExpectExec(`UPDATE webhook_windows\s+SET raw_unregistered_at = CASE`).WillReturnError(errDown)
	require.ErrorIs(t, st.RestartReleases(ctx, "esp"), errDown)

	mock.ExpectExec(`SET raw_deleted_at`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.MarkRawDeleted(ctx, h))
	mock.ExpectExec(`SET unregistered_at`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.MarkUnregistered(ctx, h))
	mock.ExpectExec(`SET expired_at`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.MarkExpired(ctx, h))
	mock.ExpectExec(`SET expired_at`).WillReturnError(errDown)
	assert.Error(t, st.MarkExpired(ctx, h))
	mock.ExpectExec(`SET expired_at`).WillReturnResult(sqlmock.NewErrorResult(errDown))
	assert.Error(t, st.MarkExpired(ctx, h))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRetentionReads(t *testing.T) {
	st, mock := newMock(t)
	mock.ExpectQuery(`FROM webhook_windows[\s\S]*FROM webhook_view_cutovers c[\s\S]*window_start < c.before_start[\s\S]*NOT webhook_windows.window_start = ANY\(c.raw_windows\)`).
		WillReturnRows(windowRows())
	got, err := st.RawReleasable(ctx, "esp", start)
	require.NoError(t, err)
	assert.NotNil(t, got)

	mock.ExpectQuery(`raw_unregistered_at <= NOW\(\) - make_interval`).WithArgs("esp", 90.0).WillReturnRows(windowRows())
	_, err = st.RawDeletable(ctx, "esp", 90*time.Second)
	require.NoError(t, err)
	mock.ExpectQuery(`AND unregistered_at <= NOW\(\) - make_interval`).WithArgs("esp", 90.0).WillReturnRows(windowRows())
	_, err = st.ExpiryDeletable(ctx, "esp", 90*time.Second)
	require.NoError(t, err)

	mock.ExpectQuery(`raw_unregistered_at <= NOW\(\) - make_interval`).WithArgs("esp", start.UTC(), 90.0).
		WillReturnRows(windowRows().AddRow("esp", start, 3600, 1, "", "", 0))
	got, err = st.Expirable(ctx, "esp", start, 90*time.Second)
	require.NoError(t, err)
	assert.Len(t, got, 1)

	mock.ExpectQuery(`FROM webhook_windows`).WillReturnError(errDown)
	_, err = st.Expirable(ctx, "esp", start, 90*time.Second)
	assert.Error(t, err)
	mock.ExpectQuery(`FROM webhook_windows`).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
	_, err = st.Expirable(ctx, "esp", start, 90*time.Second)
	assert.Error(t, err)
	mock.ExpectQuery(`FROM webhook_windows`).WillReturnRows(windowRows().AddRow("esp", start, 3600, 1, "", "", 0).RowError(0, errDown))
	_, err = st.Expirable(ctx, "esp", start, 90*time.Second)
	assert.Error(t, err)
}

func TestStats(t *testing.T) {
	st, mock := newMock(t)
	require.NoError(t, st.RecordCounts(ctx, nil))
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_request_counts`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO webhook_status_counts`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, st.RecordCounts(ctx, []Count{{Source: "esp", Minute: start, Outcome: "accepted", Status: 202, Count: 1}}))
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_request_counts`).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, st.RecordCounts(ctx, []Count{{Source: "esp"}}))
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_request_counts`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO webhook_status_counts`).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, st.RecordCounts(ctx, []Count{{Source: "esp"}}), "a batch is recorded in both or neither")
	mock.ExpectBegin().WillReturnError(errDown)
	assert.Error(t, st.RecordCounts(ctx, []Count{{Source: "esp"}}))
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_request_counts`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO webhook_status_counts`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit().WillReturnError(errDown)
	assert.Error(t, st.RecordCounts(ctx, []Count{{Source: "esp"}}))

	rej := []Rejection{{Source: "esp", At: start, Outcome: "unauthorized"}}
	require.NoError(t, st.RecordRejections(ctx, nil))
	// A run that continues the newest row updates it and writes nothing new.
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	require.NoError(t, st.RecordRejections(ctx, rej))
	// One that does not is inserted.
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO webhook_rejections`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(`DELETE FROM webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	require.NoError(t, st.RecordRejections(ctx, rej))

	mock.ExpectBegin().WillReturnError(errDown)
	assert.Error(t, st.RecordRejections(ctx, rej))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, st.RecordRejections(ctx, rej))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnResult(sqlmock.NewErrorResult(errDown))
	mock.ExpectRollback()
	assert.Error(t, st.RecordRejections(ctx, rej))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO webhook_rejections`).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, st.RecordRejections(ctx, rej))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM webhook_rejections`).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, st.RecordRejections(ctx, rej))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM webhook_rejections`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit().WillReturnError(errDown)
	assert.Error(t, st.RecordRejections(ctx, rej))

	mock.ExpectExec(`DELETE FROM webhook_request_counts`).WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectExec(`DELETE FROM webhook_status_counts`).WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectExec(`DELETE FROM webhook_ack_latency`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM webhook_replica_minutes`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM webhook_compactions`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, st.PruneCounts(ctx, start))
	mock.ExpectExec(`DELETE FROM webhook_request_counts`).WillReturnError(errDown)
	assert.Error(t, st.PruneCounts(ctx, start))
	require.NoError(t, mock.ExpectationsWereMet())
}

func countRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"outcome", "hour", "day"})
}

func summaryRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"last_segment", "last_compacted", "pending", "failing", "oldest", "last_error", "segments_open", "segments_p95"})
}

func TestStatus(t *testing.T) {
	st, mock := newMock(t)
	mock.ExpectQuery(`FROM webhook_request_counts`).WillReturnRows(countRows().AddRow("accepted", 2, 5).AddRow("unauthorized", 0, 1))
	mock.ExpectQuery(`FROM webhook_windows`).WillReturnRows(summaryRows().AddRow(start, start, 1, 0, start, nil, 41, 3650))
	mock.ExpectQuery(qLatencyBuckets).WithArgs(start.Add(-time.Hour), start.Add(-24*time.Hour), "esp").
		WillReturnRows(latencyBucketRows().AddRow("esp", 3, 2, 4))
	mock.ExpectQuery(qSlowest).WillReturnRows(slowestRows().AddRow("esp", true, true, 40, start, 1, 2, 30))
	mock.ExpectQuery(`FROM webhook_rejections`).WillReturnRows(rejectionRows().
		AddRow("esp", start, start, 1, "unauthorized", "the token does not match", "", "{}").
		AddRow("esp", start, start, 1, "sender_gone", "the sender disconnected", "abc", "{e1,e2}"))
	s, err := st.Status(ctx, "esp", start)
	require.NoError(t, err)
	assert.Equal(t, AckLatency{
		Count: 2, P50MS: 33, P99MS: 40, MaxMS: 40,
		Slowest: &SlowAck{At: start, TotalMS: 40, BufferMS: 1, MarkMS: 2, PutMS: 30},
	}, s.AckLastHour)
	assert.Equal(t, int64(4), s.AckLastDay.Count)
	require.Len(t, s.Rejections, 2)
	assert.Equal(t, []string{}, s.Rejections[0].EventIDs, "no ids is an empty list, never nil")
	assert.Equal(t, []string{"e1", "e2"}, s.Rejections[1].EventIDs)
	assert.Equal(t, "abc", s.Rejections[1].RequestHash)
	assert.Equal(t, map[string]int64{"accepted": 2}, s.LastHour)
	assert.Equal(t, map[string]int64{"accepted": 5, "unauthorized": 1}, s.LastDay)
	require.NotNil(t, s.LastSegmentAt)
	assert.Equal(t, 1, s.Pending)
	assert.Equal(t, "the token does not match", s.Rejections[0].Reason)
	assert.Equal(t, int64(41), s.SegmentsOpenWindow)
	assert.Equal(t, int64(3650), s.SegmentsPerWindowP95)
}

func TestStatusFailures(t *testing.T) {
	steps := []func(sqlmock.Sqlmock){
		func(m sqlmock.Sqlmock) { m.ExpectQuery(`webhook_request_counts`).WillReturnError(errDown) },
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
		},
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(countRows().AddRow("a", 1, 1).RowError(0, errDown))
		},
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(countRows())
			m.ExpectQuery(`FROM webhook_windows`).WillReturnError(errDown)
		},
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(countRows())
			m.ExpectQuery(`FROM webhook_windows`).WillReturnRows(summaryRows().AddRow(nil, nil, 0, 0, nil, nil, 0, 0))
			m.ExpectQuery(qLatencyBuckets).WillReturnRows(latencyBucketRows())
			m.ExpectQuery(qSlowest).WillReturnRows(slowestRows())
			m.ExpectQuery(`FROM webhook_rejections`).WillReturnError(errDown)
		},
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(countRows())
			m.ExpectQuery(`FROM webhook_windows`).WillReturnRows(summaryRows().AddRow(nil, nil, 0, 0, nil, nil, 0, 0))
			m.ExpectQuery(qLatencyBuckets).WillReturnRows(latencyBucketRows())
			m.ExpectQuery(qSlowest).WillReturnRows(slowestRows())
			m.ExpectQuery(`FROM webhook_rejections`).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
		},
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(countRows())
			m.ExpectQuery(`FROM webhook_windows`).WillReturnRows(summaryRows().AddRow(nil, nil, 0, 0, nil, nil, 0, 0))
			m.ExpectQuery(qLatencyBuckets).WillReturnRows(latencyBucketRows())
			m.ExpectQuery(qSlowest).WillReturnRows(slowestRows())
			m.ExpectQuery(`FROM webhook_rejections`).WillReturnRows(
				sqlmock.NewRows([]string{"at", "outcome", "reason"}).AddRow(start, "a", "b").RowError(0, errDown))
		},
		func(m sqlmock.Sqlmock) {
			m.ExpectQuery(`webhook_request_counts`).WillReturnRows(countRows())
			m.ExpectQuery(`FROM webhook_windows`).WillReturnRows(summaryRows().AddRow(nil, nil, 0, 0, nil, nil, 0, 0))
			m.ExpectQuery(qLatencyBuckets).WillReturnError(errDown)
		},
	}
	for i, step := range steps {
		st, mock := newMock(t)
		step(mock)
		_, err := st.Status(ctx, "esp", start)
		assert.Error(t, err, "step %d", i)
	}
}

func TestSourcesForResources(t *testing.T) {
	st, mock := newMock(t)
	got, err := st.SourcesForResources(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	mock.ExpectQuery(`FROM webhook_windows`).WillReturnRows(sqlmock.NewRows([]string{"resource_id", "source"}).AddRow("r", "esp"))
	got, err = st.SourcesForResources(ctx, []string{"r"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"r": "esp"}, got)

	mock.ExpectQuery(`FROM webhook_windows`).WillReturnError(errDown)
	_, err = st.SourcesForResources(ctx, []string{"r"})
	assert.Error(t, err)
	mock.ExpectQuery(`FROM webhook_windows`).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
	_, err = st.SourcesForResources(ctx, []string{"r"})
	assert.Error(t, err)
	mock.ExpectQuery(`FROM webhook_windows`).WillReturnRows(
		sqlmock.NewRows([]string{"resource_id", "source"}).AddRow("r", "esp").RowError(0, errDown))
	_, err = st.SourcesForResources(ctx, []string{"r"})
	assert.Error(t, err)
}

func TestResourceIDs(t *testing.T) {
	st, mock := newMock(t)
	mock.ExpectQuery(`SELECT resource_id FROM webhook_windows`).WithArgs("esp").
		WillReturnRows(sqlmock.NewRows([]string{"resource_id"}).AddRow("a").AddRow("b"))
	got, err := st.ResourceIDs(ctx, "esp")
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got)

	mock.ExpectQuery(`SELECT resource_id`).WillReturnError(errDown)
	_, err = st.ResourceIDs(ctx, "esp")
	assert.Error(t, err)
	mock.ExpectQuery(`SELECT resource_id`).WillReturnRows(sqlmock.NewRows([]string{"a", "b"}).AddRow(1, 2))
	_, err = st.ResourceIDs(ctx, "esp")
	assert.Error(t, err)
	mock.ExpectQuery(`SELECT resource_id`).WillReturnRows(sqlmock.NewRows([]string{"resource_id"}).AddRow("a").RowError(0, errDown))
	_, err = st.ResourceIDs(ctx, "esp")
	assert.Error(t, err)
}

func TestDeleteExpired(t *testing.T) {
	st, mock := newMock(t)
	ctx := context.Background()
	before := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectExec(`DELETE FROM webhook_windows`).WithArgs(before).WillReturnResult(sqlmock.NewResult(0, 4))
	n, err := st.DeleteExpired(ctx, before)
	require.NoError(t, err)
	assert.Equal(t, int64(4), n)
	mock.ExpectExec(`DELETE FROM webhook_windows`).WillReturnError(errDown)
	_, err = st.DeleteExpired(ctx, before)
	assert.Error(t, err)
}

func TestCollapseRejections(t *testing.T) {
	at := func(sec int) time.Time { return start.Add(time.Duration(sec) * time.Second) }
	limited := func(sec int) Rejection {
		return Rejection{Source: "esp", At: at(sec), Outcome: "rate_limited", Reason: "the rate limit was reached"}
	}
	forged := Rejection{Source: "esp", At: at(1), Outcome: "unauthorized", Reason: "the signature does not match"}
	stale := Rejection{Source: "esp", At: at(2), Outcome: "unauthorized", Reason: "the timestamp is outside the tolerance window"}

	got := collapseRejections([]Rejection{limited(0), forged, limited(1), stale, limited(2), limited(200)})
	require.Len(t, got, 4)
	assert.Equal(t, Rejection{
		Source: "esp", FirstAt: at(0), At: at(2), Count: 3,
		Outcome: "rate_limited", Reason: "the rate limit was reached",
	}, got[0], "a run of one outcome and reason is one row, whatever is interleaved from other outcomes")
	assert.Equal(t, int64(1), got[1].Count)
	assert.Equal(t, at(1), got[1].FirstAt, "a single rejection's first is its own time")
	assert.Equal(t, stale.Reason, got[2].Reason, "a different reason starts its own row")
	assert.Equal(t, at(200), got[3].FirstAt, "a rejection more than a minute after the run starts a new one")

	assert.Empty(t, collapseRejections(nil))
	pre := collapseRejections([]Rejection{{Source: "esp", At: at(5), FirstAt: at(9), Count: 4, Outcome: "x"}})
	assert.Equal(t, at(5), pre[0].FirstAt, "a first after the latest is read as the latest")
	assert.Equal(t, int64(4), pre[0].Count, "a run handed in keeps its count")
}

// TestRawRegistrable reads the windows holding raw segments written since a
// time, by source.
func TestRawRegistrable(t *testing.T) {
	st, mock := newMock(t)
	mock.ExpectQuery(`AND last_segment_at >= \$2\s+AND \(raw_deleted_at IS NULL OR raw_deleted_at < last_segment_at\)\s+AND \(raw_unregistered_at IS NULL`).
		WithArgs("esp", start).
		WillReturnRows(windowRows().AddRow("esp", start, 3600, 4, "", "", 0))
	got, err := st.RawRegistrable(context.Background(), "esp", start)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, int64(4), got[0].Generation)

	mock.ExpectQuery(`last_segment_at >=`).WillReturnError(errors.New("down"))
	_, err = st.RawRegistrable(context.Background(), "esp", start)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestCompactedDigest reads the digest of the window's last compaction and
// whether it is still current (#2151).
func TestCompactedDigest(t *testing.T) {
	st, mock := newMock(t)
	w := Window{Source: "esp", Start: start}
	mock.ExpectQuery(`SELECT digest, compacted_at IS NOT NULL AND generation = compacted_generation`).
		WithArgs("esp", start).WillReturnRows(sqlmock.NewRows([]string{"digest", "current"}).AddRow("d", true))
	digest, current, err := st.CompactedDigest(ctx, w)
	require.NoError(t, err)
	assert.Equal(t, "d", digest)
	assert.True(t, current)
	mock.ExpectQuery(`SELECT digest`).WillReturnError(errDown)
	_, _, err = st.CompactedDigest(ctx, w)
	require.ErrorIs(t, err, errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestLive(t *testing.T) {
	s, mock := newMock(t)
	start := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`FROM webhook_windows\s+WHERE source = \$1 AND expired_at IS NULL`).WithArgs("inbox").
		WillReturnRows(sqlmock.NewRows([]string{"source", "window_start", "window_seconds", "generation", "resource_id", "location", "attempts"}).
			AddRow("inbox", start, 3600, 2, "res-1", "s3://b/x/", 1))
	got, err := s.Live(context.Background(), "inbox")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, start, got[0].Start)
	assert.Equal(t, time.Hour, got[0].Length)

	mock.ExpectQuery(`FROM webhook_windows`).WillReturnError(errors.New("down"))
	_, err = s.Live(context.Background(), "inbox")
	assert.Error(t, err)
}
