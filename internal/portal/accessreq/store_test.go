package accessreq

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/undo"
)

var reqCols = []string{
	"id", "target_type", "target_id", "environment", "requester_id", "requester_email", "owner_email", "message", "wanted", "status",
	"permission", "reason", "decided_by", "decided_at", "share_id", "created_at", "expires_at",
}

func mockStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db), mock
}

// rows is one pending request expiring at expires, with more columns after.
func rows(expires time.Time, more ...any) *sqlmock.Rows {
	cols := append([]string{}, reqCols...)
	values := []any{
		"r1", "asset", "a1", "", "u1", "u1@example.com", "o@example.com", "", WantView, StatusPending, "", "", "", nil, "", time.Now(), expires,
	}
	for i := range more {
		cols = append(cols, "more"+string(rune('0'+i)))
	}
	out := sqlmock.NewRows(cols)
	row := make([]driver.Value, 0, len(cols))
	for _, v := range append(values, more...) {
		row = append(row, v)
	}
	return out.AddRow(row...)
}

func TestStoreOpen(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	later := time.Now().Add(time.Hour)
	ask := Request{ID: "r1", TargetType: "asset", TargetID: "a1", RequesterID: "u1", ExpiresAt: later}
	none := func() *sqlmock.Rows { return sqlmock.NewRows(append(append([]string{}, reqCols...), "today")) }

	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(none())
	mock.ExpectExec("UPDATE access_requests SET status = 'expired'").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("INSERT INTO access_requests").WillReturnRows(rows(later))
	got, created, err := s.Open(ctx, ask)
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, "r1", got.ID)

	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(rows(later, 1))
	_, created, err = s.Open(ctx, ask)
	require.NoError(t, err)
	assert.False(t, created, "the pending one is returned")

	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(rows(time.Now().Add(-time.Hour), MaxPerDay))
	_, _, err = s.Open(ctx, ask)
	require.ErrorIs(t, err, ErrTooMany)

	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(none())
	mock.ExpectExec("UPDATE access_requests").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("INSERT INTO access_requests").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(rows(later))
	_, created, err = s.Open(ctx, ask)
	require.NoError(t, err)
	assert.False(t, created, "a racing request returns the one that landed")

	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnError(errors.New("down"))
	_, _, err = s.Open(ctx, ask)
	require.Error(t, err)
	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(none())
	mock.ExpectExec("UPDATE access_requests").WillReturnError(errors.New("down"))
	_, _, err = s.Open(ctx, ask)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStoreReads(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	mock.ExpectQuery("SELECT .* FROM access_requests r WHERE r.id").WillReturnRows(rows(time.Now().Add(-time.Minute)))
	got, err := s.Get(ctx, "r1")
	require.NoError(t, err)
	assert.Equal(t, StatusExpired, got.Status, "a pending request past its expiry reads as expired")
	mock.ExpectQuery("SELECT .* FROM access_requests r WHERE r.id").WillReturnRows(sqlmock.NewRows(reqCols))
	_, err = s.Get(ctx, "x")
	require.ErrorIs(t, err, ErrNotFound)

	mine := ListFilter{Owner: "o@example.com", Limit: 50}
	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnRows(rows(time.Now().Add(time.Hour), "Totals", false, "o@example.com", 240))
	list, total, err := s.ListForOwner(ctx, mine)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "Totals", list[0].TargetName)
	assert.Equal(t, 240, total)
	mock.ExpectQuery("SELECT .* FROM access_requests").WillReturnError(errors.New("down"))
	_, _, err = s.ListForOwner(ctx, mine)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A change is written whole or not at all, and a request whose place was
// taken meanwhile does not wait again.
func TestStoreChange(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	decline := func(_ context.Context, _ undo.Execer, r *Request) error {
		r.Status = StatusDeclined
		return nil
	}
	locked := func() {
		mock.ExpectBegin()
		mock.ExpectQuery("FOR UPDATE").WillReturnRows(rows(time.Now().Add(time.Hour)))
	}

	locked()
	mock.ExpectExec("UPDATE access_requests").WithArgs("r1", StatusDeclined, "", "", "", nil, "").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := s.Change(ctx, "r1", decline)
	require.NoError(t, err)
	assert.Equal(t, StatusDeclined, got.Status)

	locked()
	mock.ExpectRollback()
	_, err = s.Change(ctx, "r1", func(context.Context, undo.Execer, *Request) error { return errDown })
	require.ErrorIs(t, err, errDown)

	locked()
	mock.ExpectExec("UPDATE access_requests").WillReturnError(&pq.Error{Code: uniqueViolation})
	mock.ExpectRollback()
	_, err = s.Change(ctx, "r1", decline)
	require.ErrorIs(t, err, undo.ErrChanged)

	locked()
	mock.ExpectExec("UPDATE access_requests").WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.Change(ctx, "r1", decline)
	require.ErrorIs(t, err, errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCleanMessage(t *testing.T) {
	msg, err := CleanMessage("  hi  ")
	require.NoError(t, err)
	assert.Equal(t, "hi", msg)
}
