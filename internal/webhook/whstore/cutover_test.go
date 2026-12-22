package whstore

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cutoverExpect expects SyncCutover's lock of the stored cutover, answering
// before, raw and written, then the computation answering next and nextRaw.
func cutoverExpect(mock sqlmock.Sqlmock, before time.Time, raw []int64, next time.Time, nextRaw []int64) {
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_view_cutovers`).WithArgs("esp").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`FROM webhook_view_cutovers WHERE source = \$1 FOR UPDATE`).WithArgs("esp").
		WillReturnRows(sqlmock.NewRows([]string{"before_start", "raw", "written_at"}).AddRow(before, pq.Int64Array(raw), start))
	mock.ExpectQuery(`WITH live AS`).WithArgs("esp", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"before_start", "raw"}).AddRow(next, pq.Int64Array(nextRaw)))
}

// TestSyncCutoverWritesAMovedCutoverAndStoresItAfter covers #3241: the view is
// written with the cutover the windows give, and that cutover is stored only
// once the write succeeded.
func TestSyncCutoverWritesAMovedCutoverAndStoresItAfter(t *testing.T) {
	st, mock := newMock(t)
	late := start.Add(-time.Hour)
	next := start.Add(time.Hour)
	cutoverExpect(mock, start, nil, next, []int64{late.Unix()})
	written := start.Add(time.Minute)
	mock.ExpectQuery(`UPDATE webhook_view_cutovers`).WithArgs("esp", next, pq.Int64Array{late.Unix()}).
		WillReturnRows(sqlmock.NewRows([]string{"written_at"}).AddRow(written))
	mock.ExpectCommit()
	var got []ViewCutover
	synced, err := st.SyncCutover(ctx, "esp", false, func(c ViewCutover) error {
		got = append(got, c)
		return nil
	})
	require.NoError(t, err)
	assert.True(t, synced.Wrote)
	assert.Equal(t, start, synced.Prev.Before)
	assert.Equal(t, next, synced.Next.Before)
	assert.Equal(t, []time.Time{late}, synced.Next.Raw)
	assert.True(t, synced.Next.Names(late))
	assert.Equal(t, written, synced.Next.WrittenAt)
	require.Len(t, got, 1)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestSyncCutoverLeavesAViewThatHoldsItsCutover: a cutover the view already
// holds is not written again unless forced, and a failed write stores nothing.
func TestSyncCutoverLeavesAViewThatHoldsItsCutover(t *testing.T) {
	st, mock := newMock(t)
	cutoverExpect(mock, start, []int64{}, start, []int64{})
	mock.ExpectCommit()
	synced, err := st.SyncCutover(ctx, "esp", false, func(ViewCutover) error {
		t.Fatal("a cutover the view holds is written again")
		return nil
	})
	require.NoError(t, err)
	assert.False(t, synced.Wrote)
	assert.Equal(t, start, synced.Next.WrittenAt)

	cutoverExpect(mock, start, []int64{}, start, []int64{})
	mock.ExpectRollback()
	synced, err = st.SyncCutover(ctx, "esp", true, func(ViewCutover) error { return errDown })
	require.ErrorIs(t, err, errDown)
	assert.False(t, synced.Wrote)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestSyncCutoverFailures: each statement that fails is an error naming the
// source, and nothing is stored.
func TestSyncCutoverFailures(t *testing.T) {
	noop := func(ViewCutover) error { return nil }
	st, mock := newMock(t)
	mock.ExpectBegin().WillReturnError(errDown)
	_, err := st.SyncCutover(ctx, "esp", false, noop)
	require.ErrorContains(t, err, "beginning the view cutover of webhook source esp")

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_view_cutovers`).WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = st.SyncCutover(ctx, "esp", false, noop)
	require.ErrorContains(t, err, "adding the view cutover")

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_view_cutovers`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`FOR UPDATE`).WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = st.SyncCutover(ctx, "esp", false, noop)
	require.ErrorContains(t, err, "reading the view cutover")

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO webhook_view_cutovers`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"before_start", "raw", "written_at"}).
		AddRow(time.Time{}, pq.Int64Array{}, start))
	mock.ExpectQuery(`WITH live AS`).WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = st.SyncCutover(ctx, "esp", false, noop)
	require.ErrorContains(t, err, "computing the view cutover")

	cutoverExpect(mock, time.Time{}, nil, start, nil)
	mock.ExpectQuery(`UPDATE webhook_view_cutovers`).WillReturnError(errDown)
	mock.ExpectRollback()
	synced, err := st.SyncCutover(ctx, "esp", false, noop)
	require.ErrorContains(t, err, "storing the view cutover")
	assert.True(t, synced.Wrote, "the view was written; the stored cutover stays behind it")

	cutoverExpect(mock, time.Time{}, nil, start, nil)
	mock.ExpectQuery(`UPDATE webhook_view_cutovers`).WillReturnRows(sqlmock.NewRows([]string{"written_at"}).AddRow(start))
	mock.ExpectCommit().WillReturnError(errDown)
	_, err = st.SyncCutover(ctx, "esp", false, noop)
	require.ErrorContains(t, err, "storing the view cutover")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestCutoverValues: the year-one instant the column defaults to reads as the
// zero cutover, and Same compares both sides.
func TestCutoverValues(t *testing.T) {
	assert.True(t, utc(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)).IsZero())
	assert.Equal(t, start, utc(start.In(time.FixedZone("x", 3600))))
	a := ViewCutover{Before: start, Raw: []time.Time{start.Add(-time.Hour)}}
	assert.True(t, a.Same(ViewCutover{Before: start, Raw: []time.Time{start.Add(-time.Hour)}}))
	assert.False(t, a.Same(ViewCutover{Before: start}))
	assert.False(t, a.Same(ViewCutover{Before: start.Add(time.Hour), Raw: a.Raw}))
	assert.False(t, a.Names(start))
}
