package archivedwork

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnArchivedItemRefusesAndAnyOtherPasses(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	answer := func(v bool) *sqlmock.Rows { return sqlmock.NewRows([]string{"exists"}).AddRow(v) }

	require.NoError(t, Page(ctx, db, ""), "nothing is read for no page")
	mock.ExpectQuery(`FROM project_work WHERE page_id = \$1`).WithArgs("kp_1").WillReturnRows(answer(false))
	require.NoError(t, Page(ctx, db, "kp_1"))
	mock.ExpectQuery(`FROM project_work WHERE page_id = \$1`).WithArgs("kp_2").WillReturnRows(answer(true))
	require.ErrorIs(t, Page(ctx, db, "kp_2"), ErrArchived)
	mock.ExpectQuery(`FROM portal_threads t JOIN project_work w`).WithArgs("thr_1").WillReturnRows(answer(false))
	require.NoError(t, Thread(ctx, db, "thr_1"))
	mock.ExpectQuery(`FROM portal_threads t JOIN project_work w`).WithArgs("thr_2").WillReturnRows(answer(true))
	require.ErrorIs(t, Thread(ctx, db, "thr_2"), ErrArchived)

	down := errors.New("db down")
	mock.ExpectQuery(`FROM portal_threads t`).WillReturnError(down)
	err = Thread(ctx, db, "thr_3")
	require.ErrorIs(t, err, down, "a failed read refuses the write")
	assert.NotErrorIs(t, err, ErrArchived)
	assert.NoError(t, mock.ExpectationsWereMet())
}
