package whimap

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rereadCols() []string {
	return []string{
		"source", "folder", "since", "started_by", "started_at", "state", "updated_at", "finished_at", "read",
		"filed", "already_filed", "not_allowed", "unauthenticated", "unreadable", "limited", "error", "total", "continue_from",
	}
}

// TestRereadsStore: Start records a waiting re-read or refuses while one is
// under way, Get reads the latest, Owed lists what a poller takes up, and
// Record writes progress; each failure names what it was doing.
func TestRereadsStore(t *testing.T) {
	assert.Nil(t, NewRereads(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test
	s := NewRereads(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 42, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	row := func() *sqlmock.Rows {
		return sqlmock.NewRows(rereadCols()).AddRow("inbox", "INBOX", "2026-12-01", "admin@example.com", now, "waiting", now,
			nil, 0, 0, 0, 0, 0, 0, false, "", 1140, "2026-12-09")
	}
	in := Reread{Source: "inbox", Folder: "INBOX", Since: "2026-12-01", StartedBy: "admin@example.com"}

	mock.ExpectQuery("INSERT INTO webhook_imap_rereads").
		WithArgs("inbox", "INBOX", "2026-12-01", "admin@example.com", now, rereadStale.Seconds()).WillReturnRows(row())
	got, err := s.Start(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, RereadWaiting, got.State)
	assert.Equal(t, "2026-12-01", got.Since)
	assert.EqualValues(t, 1140, got.Total)
	assert.Equal(t, "2026-12-09", got.ContinueFrom)

	mock.ExpectQuery("INSERT INTO webhook_imap_rereads").WillReturnError(sql.ErrNoRows)
	_, err = s.Start(ctx, in)
	assert.ErrorIs(t, err, ErrRereadRunning, "a re-read waiting or running refuses another")
	mock.ExpectQuery("INSERT INTO webhook_imap_rereads").WillReturnError(errors.New("db down"))
	_, err = s.Start(ctx, in)
	assert.ErrorContains(t, err, "recording the re-read of inbox")

	mock.ExpectQuery("FROM webhook_imap_rereads WHERE source").WillReturnRows(row())
	latest, err := s.Get(ctx, "inbox")
	require.NoError(t, err)
	assert.Equal(t, "INBOX", latest.Folder)
	mock.ExpectQuery("FROM webhook_imap_rereads WHERE source").WillReturnError(sql.ErrNoRows)
	none, err := s.Get(ctx, "inbox")
	require.NoError(t, err)
	assert.Nil(t, none)
	mock.ExpectQuery("FROM webhook_imap_rereads WHERE source").WillReturnError(errors.New("db down"))
	_, err = s.Get(ctx, "inbox")
	assert.ErrorContains(t, err, "reading the re-read")

	mock.ExpectQuery("ORDER BY started_at").WithArgs(now.Add(-rereadStale)).WillReturnRows(row())
	owed, err := s.Owed(ctx)
	require.NoError(t, err)
	assert.Len(t, owed, 1)
	mock.ExpectQuery("ORDER BY started_at").WillReturnError(errors.New("db down"))
	_, err = s.Owed(ctx)
	assert.ErrorContains(t, err, "listing the re-reads owed")
	mock.ExpectQuery("ORDER BY started_at").WillReturnRows(sqlmock.NewRows([]string{"source"}).AddRow("x"))
	_, err = s.Owed(ctx)
	assert.ErrorContains(t, err, "scanning a re-read")
	mock.ExpectQuery("ORDER BY started_at").WillReturnRows(row().RowError(0, errors.New("db down")))
	_, err = s.Owed(ctx)
	assert.ErrorContains(t, err, "iterating the re-reads owed")

	asked := func(v bool) *sqlmock.Rows { return sqlmock.NewRows([]string{"stop_asked"}).AddRow(v) }
	for _, c := range []struct {
		rows *sqlmock.Rows
		stop bool
		why  string
	}{
		{asked(false), false, "nobody asked"},
		{asked(true), true, "somebody asked"},
		{sqlmock.NewRows([]string{"stop_asked"}), true, "it is over, or another replaced it"},
	} {
		mock.ExpectQuery("UPDATE webhook_imap_rereads").WillReturnRows(c.rows)
		stop, err := s.Record(ctx, *latest)
		require.NoError(t, err)
		assert.Equal(t, c.stop, stop, c.why)
	}
	mock.ExpectQuery("UPDATE webhook_imap_rereads").WillReturnError(errors.New("db down"))
	_, err = s.Record(ctx, *latest)
	assert.ErrorContains(t, err, "recording the re-read of inbox")

	mock.ExpectQuery("SET stop_asked = true").WithArgs("inbox", now, now.Add(-rereadStale)).WillReturnRows(row())
	_, err = s.Stop(ctx, "inbox")
	require.NoError(t, err)
	mock.ExpectQuery("SET stop_asked = true").WillReturnError(sql.ErrNoRows)
	_, err = s.Stop(ctx, "inbox")
	assert.ErrorIs(t, err, ErrNoReread)
	mock.ExpectQuery("SET stop_asked = true").WillReturnError(errors.New("db down"))
	_, err = s.Stop(ctx, "inbox")
	assert.ErrorContains(t, err, "stopping the re-read of inbox")

	mb := NewMailbox(nil, nil)
	_, err = mb.StartReread(ctx, in)
	assert.ErrorIs(t, err, ErrNoRereads)
	_, err = mb.StopReread(ctx, "inbox")
	assert.ErrorIs(t, err, ErrNoReread)
	nothing, err := mb.LatestReread(ctx, "inbox")
	require.NoError(t, err)
	assert.Nil(t, nothing)
	mb = mb.WithRereads(s)
	mock.ExpectQuery("INSERT INTO webhook_imap_rereads").WillReturnRows(row())
	_, err = mb.StartReread(ctx, in)
	require.NoError(t, err)
	mock.ExpectQuery("FROM webhook_imap_rereads WHERE source").WillReturnRows(row())
	latest, err = mb.LatestReread(ctx, "inbox")
	require.NoError(t, err)
	assert.NotNil(t, latest)
	require.NoError(t, mock.ExpectationsWereMet())
}
