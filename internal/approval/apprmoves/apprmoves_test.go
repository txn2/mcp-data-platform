package apprmoves

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const admin = "admin@example.com"

func mockStore(t *testing.T) (Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return Store{DB: db}, mock
}

func TestUnused(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	columns := []string{"id", "sha", "version", "by", "at"}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	expect := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery("status = 'approved' AND calls_used = 0").WithArgs("app_1", "prod")
	}
	expect().WillReturnRows(sqlmock.NewRows(columns).AddRow("apr_1", "m5", 5, admin, at))
	got, err := s.readUnused(ctx, "app_1", "prod")
	require.NoError(t, err)
	assert.Equal(t, []Approved{{ID: "apr_1", Stamp: "m5", Release: 5, By: admin, At: at}}, got)
	expect().WillReturnError(errors.New("down"))
	_, err = s.readUnused(ctx, "app_1", "prod")
	require.ErrorContains(t, err, "reading the approved moves: down")
	expect().WillReturnRows(sqlmock.NewRows(columns).AddRow("apr_1", "m5", "five", admin, at))
	_, err = s.readUnused(ctx, "app_1", "prod")
	require.ErrorContains(t, err, "reading an approved move")
	expect().WillReturnRows(sqlmock.NewRows(columns).AddRow("apr_1", "m5", 5, admin, at).RowError(0, errors.New("cut off")))
	_, err = s.readUnused(ctx, "app_1", "prod")
	require.ErrorContains(t, err, "cut off")

	expect().WillReturnRows(sqlmock.NewRows(columns).AddRow("apr_1", "m5", 5, admin, at))
	assert.Len(t, s.Unused(ctx, "app_1", "prod"), 1)
	expect().WillReturnError(errors.New("down"))
	assert.Empty(t, s.Unused(ctx, "app_1", "prod"), "what cannot be read lets nothing through")
}

func TestUse(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	for name, tc := range map[string]struct {
		say  func(*sqlmock.ExpectedExec)
		want string
	}{
		"used":           {func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewResult(0, 1)) }, ""},
		"used before":    {func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewResult(0, 0)) }, ErrUsed.Error()},
		"not written":    {func(e *sqlmock.ExpectedExec) { e.WillReturnError(errors.New("down")) }, "using an approval: down"},
		"count not read": {func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewErrorResult(errors.New("lost"))) }, "using an approval: lost"},
	} {
		mock.ExpectBegin()
		tc.say(mock.ExpectExec("UPDATE approval_requests SET calls_approved = 1").WithArgs("apr_1"))
		mock.ExpectRollback()
		tx, err := s.DB.BeginTx(ctx, nil)
		require.NoError(t, err)
		err = s.Use(ctx, tx, "apr_1")
		if tc.want == "" {
			require.NoError(t, err, name)
		} else {
			require.ErrorContains(t, err, tc.want, name)
		}
		require.NoError(t, tx.Rollback())
	}
}
