package shareguest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMockStore(t *testing.T) (*PostgresLinkStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewPostgresLinkStore(db), mock
}

func TestPostgresLinkStoreIssue(t *testing.T) {
	now := time.Now()
	since := now.Add(-time.Hour)
	l := Link{ID: "l1", ShareID: "sh1", TokenHash: "hash", CreatedAt: now, ExpiresAt: now.Add(LinkTTL)}
	down := errors.New("db down")
	// steps are the statements in their order, each failing at its turn.
	steps := []func(sqlmock.Sqlmock, error){
		func(m sqlmock.Sqlmock, err error) {
			m.ExpectExec(`DELETE FROM portal_share_guest_links`).WithArgs(now.Add(-purgeAge)).WillReturnResult(sqlmock.NewResult(0, 0)).WillReturnError(err)
		},
		func(m sqlmock.Sqlmock, err error) { m.ExpectBegin().WillReturnError(err) },
		func(m sqlmock.Sqlmock, err error) {
			m.ExpectExec(`FROM portal_shares WHERE id = \$1 FOR UPDATE`).WithArgs("sh1").WillReturnResult(sqlmock.NewResult(0, 1)).WillReturnError(err)
		},
		func(m sqlmock.Sqlmock, err error) {
			m.ExpectQuery(`SELECT COUNT`).WithArgs("sh1", since).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2)).WillReturnError(err)
		},
		func(m sqlmock.Sqlmock, err error) {
			m.ExpectExec(`INSERT INTO portal_share_guest_links`).WithArgs(l.ID, l.ShareID, l.TokenHash, l.CreatedAt, l.ExpiresAt).
				WillReturnResult(sqlmock.NewResult(0, 1)).WillReturnError(err)
		},
		func(m sqlmock.Sqlmock, err error) { m.ExpectCommit().WillReturnError(err) },
	}
	for fails := range len(steps) + 1 {
		store, mock := newMockStore(t)
		for i, step := range steps[:min(fails+1, len(steps))] {
			if i == fails {
				step(mock, down)
			} else {
				step(mock, nil)
			}
		}
		before, ok, err := store.Issue(context.Background(), l, since, 3)
		if fails == len(steps) {
			require.NoError(t, err)
			assert.True(t, ok)
			assert.Equal(t, 2, before)
			continue
		}
		require.Error(t, err, "step %d", fails)
		assert.False(t, ok)
	}

	store, mock := newMockStore(t)
	for _, step := range steps[:4] {
		step(mock, nil)
	}
	mock.ExpectRollback()
	before, ok, err := store.Issue(context.Background(), l, since, 2)
	require.NoError(t, err)
	assert.False(t, ok, "two were asked for, and two are the most")
	assert.Equal(t, 2, before)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresLinkStoreClaim(t *testing.T) {
	store, mock := newMockStore(t)
	now := time.Now()

	// A winning claim returns the row id.
	mock.ExpectQuery(`UPDATE portal_share_guest_links`).
		WithArgs("hash", "sh1", now).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("l1"))
	ok, err := store.Claim(context.Background(), "hash", "sh1", now)
	require.NoError(t, err)
	assert.True(t, ok)

	// No matching row (used, expired, or foreign share): ok=false, no error.
	mock.ExpectQuery(`UPDATE portal_share_guest_links`).
		WithArgs("hash", "sh1", now).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	ok, err = store.Claim(context.Background(), "hash", "sh1", now)
	require.NoError(t, err)
	assert.False(t, ok)

	mock.ExpectQuery(`UPDATE portal_share_guest_links`).
		WillReturnError(errors.New("db down"))
	_, err = store.Claim(context.Background(), "hash", "sh1", now)
	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresLinkStoreAskedSince(t *testing.T) {
	store, mock := newMockStore(t)
	since := time.Now().Add(-time.Hour)
	at := since.Add(time.Minute)

	mock.ExpectQuery(`SELECT created_at FROM portal_share_guest_links`).
		WithArgs("sh1", since).
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(at).AddRow(at.Add(time.Minute)))
	got, err := store.AskedSince(context.Background(), "sh1", since)
	require.NoError(t, err)
	assert.Equal(t, []time.Time{at, at.Add(time.Minute)}, got)

	mock.ExpectQuery(`SELECT created_at FROM portal_share_guest_links`).
		WillReturnError(errors.New("db down"))
	_, err = store.AskedSince(context.Background(), "sh1", since)
	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}
