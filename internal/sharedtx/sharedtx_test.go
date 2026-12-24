package sharedtx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	return db, mock
}

var errRefused = errors.New("refused")

// write is a store's write: a transaction of one statement, refused when asked.
func write(ctx context.Context, d DB, q string, refuse error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("writing: %w", err)
	}
	d.AfterCommit(ctx, func() { noted = append(noted, q) })
	if refuse != nil {
		return refuse
	}
	return tx.Commit()
}

var noted []string

func TestAStoreOutsideRunUsesItsOwnTransaction(t *testing.T) {
	noted = nil
	db, mock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec("one").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec("two").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("three").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))

	d := Over(db)
	require.NoError(t, write(t.Context(), d, "one", nil))
	_, err := d.ExecContext(t.Context(), "two")
	require.NoError(t, err)
	var n int
	require.NoError(t, d.QueryRowContext(t.Context(), "three").Scan(&n))
	assert.Equal(t, 3, n)
	assert.Equal(t, []string{"one"}, noted, "with no shared transaction it runs at once")
}

func TestRunSharesOneTransaction(t *testing.T) {
	noted = nil
	db, mock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(savepoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("page").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(releasePoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("insight").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec("later").WillReturnResult(sqlmock.NewResult(0, 1))

	d := Over(db)
	var inside context.Context
	require.NoError(t, Run(t.Context(), db, func(ctx context.Context) error {
		inside = ctx
		require.NoError(t, write(ctx, d, "page", nil))
		assert.Empty(t, noted, "nothing is announced before the commit")
		_, err := d.ExecContext(ctx, "insight")
		return err
	}))
	assert.Equal(t, []string{"page"}, noted)
	_, err := d.ExecContext(inside, "later")
	require.NoError(t, err, "work after the commit runs on the database")
}

func TestARefusalInRunUndoesEverything(t *testing.T) {
	noted = nil
	db, mock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(savepoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("page").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(releasePoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	err := Run(t.Context(), db, func(ctx context.Context) error {
		require.NoError(t, write(ctx, Over(db), "page", nil))
		return errRefused
	})
	require.ErrorIs(t, err, errRefused)
	assert.Empty(t, noted)
}

func TestAPartOfRunIsUndoneAlone(t *testing.T) {
	noted = nil
	db, mock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(savepoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("first").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(rollbackTo).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(releasePoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(savepoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("second").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(releasePoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	d := Over(db)
	require.NoError(t, Run(t.Context(), db, func(ctx context.Context) error {
		part := Run(ctx, db, func(ctx context.Context) error {
			d.AfterCommit(ctx, func() { noted = append(noted, "undone") })
			_, _ = d.ExecContext(ctx, "first")
			return errRefused
		})
		require.ErrorIs(t, part, errRefused)
		return Run(ctx, db, func(ctx context.Context) error {
			d.AfterCommit(ctx, func() { noted = append(noted, "kept") })
			_, err := d.ExecContext(ctx, "second")
			return err
		})
	}))
	assert.Equal(t, []string{"kept"}, noted)
}

func TestAnotherDatabaseDoesNotJoin(t *testing.T) {
	db, mock := mockDB(t)
	other, otherMock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectCommit()
	otherMock.ExpectExec("elsewhere").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, Run(t.Context(), db, func(ctx context.Context) error {
		_, err := Over(other).ExecContext(ctx, "elsewhere")
		return err
	}))
}

func TestFailuresAreReported(t *testing.T) {
	db, mock := mockDB(t)
	d := Over(db)
	mock.ExpectBegin().WillReturnError(errRefused)
	require.ErrorIs(t, Run(t.Context(), db, func(context.Context) error { return nil }), errRefused)
	mock.ExpectBegin().WillReturnError(errRefused)
	_, err := d.BeginTx(t.Context(), nil)
	require.ErrorIs(t, err, errRefused)
	mock.ExpectBegin()
	mock.ExpectCommit().WillReturnError(errRefused)
	require.ErrorIs(t, Run(t.Context(), db, func(context.Context) error { return nil }), errRefused)
	mock.ExpectQuery("rows").WillReturnError(errRefused)
	rows, err := d.QueryContext(t.Context(), "rows") //nolint:rowserrcheck // the query fails
	require.ErrorIs(t, err, errRefused)
	require.Nil(t, rows)

	mock.ExpectBegin()
	mock.ExpectExec(savepoint).WillReturnError(errRefused)
	mock.ExpectExec(savepoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(releasePoint).WillReturnError(errRefused)
	mock.ExpectExec(savepoint).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(rollbackTo).WillReturnError(errRefused)
	mock.ExpectRollback()
	err = Run(t.Context(), db, func(ctx context.Context) error {
		_, err := d.BeginTx(ctx, nil)
		require.ErrorIs(t, err, errRefused)
		tx, err := d.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.ErrorIs(t, tx.Commit(), errRefused)
		require.ErrorIs(t, tx.Commit(), sql.ErrTxDone)
		require.ErrorIs(t, tx.Rollback(), sql.ErrTxDone)
		tx, err = d.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.ErrorIs(t, tx.Rollback(), errRefused)
		return errRefused
	})
	require.ErrorIs(t, err, errRefused)
}
