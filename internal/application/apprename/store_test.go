package apprename

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
)

func mockStore(t *testing.T) (Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db), mock
}

func TestPostgresStore_Rename(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)

	mock.ExpectExec(`UPDATE applications SET name`).WithArgs("app_1", "a", "b").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Rename(ctx, "app_1", "a", "b"))

	mock.ExpectExec(`UPDATE applications SET name`).WillReturnError(&pq.Error{Code: pgUniqueViolation})
	require.ErrorIs(t, s.Rename(ctx, "app_1", "a", "b"), application.ErrNameTaken, "another application holds it")

	mock.ExpectExec(`UPDATE applications SET name`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT CASE`).WithArgs("b").WillReturnRows(sqlmock.NewRows([]string{"holder"}).AddRow("site"))
	require.ErrorIs(t, s.Rename(ctx, "app_1", "a", "b"), application.ErrNameTaken, "a site holds it")

	mock.ExpectExec(`UPDATE applications SET name`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT CASE`).WillReturnRows(sqlmock.NewRows([]string{"holder"}).AddRow(""))
	var refused *appsvc.RefusedError
	require.ErrorAs(t, s.Rename(ctx, "app_1", "a", "b"), &refused, "renamed meanwhile")
	assert.Contains(t, refused.Msg, "no longer named a")

	mock.ExpectExec(`UPDATE applications SET name`).WillReturnError(errors.New("down"))
	assert.Error(t, s.Rename(ctx, "app_1", "a", "b"))

	mock.ExpectExec(`UPDATE applications SET name`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT CASE`).WillReturnError(errors.New("down"))
	assert.Error(t, s.Rename(ctx, "app_1", "a", "b"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_Holder(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectQuery(`SELECT CASE`).WithArgs("shop").WillReturnRows(sqlmock.NewRows([]string{"holder"}).AddRow("application"))
	h, err := s.Holder(context.Background(), "shop")
	require.NoError(t, err)
	assert.Equal(t, "application", h)
	mock.ExpectQuery(`SELECT CASE`).WillReturnError(errors.New("down"))
	_, err = s.Holder(context.Background(), "shop")
	assert.Error(t, err)
}
