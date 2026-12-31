package nojit

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRows(t *testing.T) {
	boom := errors.New("db down")
	opened := func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectExec("^SET LOCAL jit = off$").WillReturnResult(sqlmock.NewResult(0, 0))
	}
	numbers := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"n"}).AddRow(1).AddRow(2) }
	for name, tt := range map[string]struct {
		expect func(m sqlmock.Sqlmock)
		each   error
		want   []int
		err    error
	}{
		"every row": {expect: func(m sqlmock.Sqlmock) {
			opened(m)
			m.ExpectQuery("SELECT n").WithArgs("a").WillReturnRows(numbers())
			m.ExpectCommit()
		}, want: []int{1, 2}},
		"no transaction": {expect: func(m sqlmock.Sqlmock) { m.ExpectBegin().WillReturnError(boom) }, err: boom},
		"no setting": {expect: func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("SET LOCAL").WillReturnError(boom)
			m.ExpectRollback()
		}, err: boom},
		"a query that fails": {expect: func(m sqlmock.Sqlmock) {
			opened(m)
			m.ExpectQuery("SELECT n").WillReturnError(boom)
			m.ExpectRollback()
		}, err: boom},
		"a row that is not read": {expect: func(m sqlmock.Sqlmock) {
			opened(m)
			m.ExpectQuery("SELECT n").WillReturnRows(numbers())
			m.ExpectRollback()
		}, each: boom, want: []int{1}, err: boom},
		"rows that end early": {expect: func(m sqlmock.Sqlmock) {
			opened(m)
			m.ExpectQuery("SELECT n").WillReturnRows(numbers().RowError(1, boom))
			m.ExpectRollback()
		}, want: []int{1}, err: boom},
		"a transaction that does not end": {expect: func(m sqlmock.Sqlmock) {
			opened(m)
			m.ExpectQuery("SELECT n").WillReturnRows(numbers())
			m.ExpectCommit().WillReturnError(boom)
		}, want: []int{1, 2}, err: boom},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			tt.expect(mock)
			var got []int
			err = Rows(t.Context(), db, func(rows *sql.Rows) error {
				var n int
				require.NoError(t, rows.Scan(&n))
				got = append(got, n)
				return tt.each
			}, "SELECT n", "a")
			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.want, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestUnder(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	mock.ExpectExec("^SET LOCAL jit = off; SET LOCAL work_mem = '16MB'$").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	require.NoError(t, Under(t.Context(), db, Off+"; SET LOCAL work_mem = '16MB'", func(*sql.Tx) error { return nil }))
	require.NoError(t, mock.ExpectationsWereMet())
}
