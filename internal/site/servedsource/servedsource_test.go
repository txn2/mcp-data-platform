package servedsource

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestCheck(t *testing.T) {
	down := errors.New("down")
	promote := site.Pointer{SiteID: "site_1", Environment: "prod", From: "dev", Looked: 1, To: 1}
	const serves, made = "SELECT COALESCE\\(release_number, 0\\) FROM site_environments", "SELECT created_by, created_at FROM site_releases"
	number := func(n int) *sqlmock.Rows { return sqlmock.NewRows([]string{"n"}).AddRow(n) }
	for name, tc := range map[string]struct {
		move   site.Pointer
		expect func(mock sqlmock.Sqlmock)
		want   error
		newer  *basedon.NewerError
	}{
		"nobody said what they looked at": {move: site.Pointer{From: "dev", To: 1}, expect: func(sqlmock.Sqlmock) {}},
		"what was looked at is served": {move: promote, expect: func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(serves).WithArgs("site_1", "dev").WillReturnRows(number(1))
		}},
		"another one is served": {move: promote, newer: &basedon.NewerError{Asked: 1, Current: 2, By: "dana@example.com"}, expect: func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(serves).WillReturnRows(number(2))
			mock.ExpectQuery(made).WithArgs("site_1", 2).WillReturnRows(sqlmock.NewRows([]string{"by", "at"}).AddRow("dana@example.com", time.Now()))
		}},
		"nothing is known of who made it": {move: promote, newer: &basedon.NewerError{Asked: 1, Current: 2}, expect: func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(serves).WillReturnRows(number(2))
			mock.ExpectQuery(made).WillReturnError(sql.ErrNoRows)
		}},
		"no such environment": {move: promote, want: site.ErrNoEnvironment, expect: func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(serves).WillReturnError(sql.ErrNoRows)
		}},
		"the environment cannot be read": {move: promote, want: down, expect: func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(serves).WillReturnError(down)
		}},
		"the release cannot be read": {move: promote, want: down, expect: func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(serves).WillReturnRows(number(2))
			mock.ExpectQuery(made).WillReturnError(down)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			mock.ExpectBegin()
			tx, err := db.BeginTx(context.Background(), nil)
			require.NoError(t, err)
			tc.expect(mock)
			err = Check(context.Background(), tx, tc.move)
			if tc.newer != nil {
				newer, ok := errors.AsType[*basedon.NewerError](err)
				require.True(t, ok, "%v", err)
				assert.Equal(t, []any{tc.newer.Asked, tc.newer.Current, tc.newer.By}, []any{newer.Asked, newer.Current, newer.By})
				assert.EqualError(t, err, "prod takes only the release dev serves, and dev serves release 2, not 1. Promote prod from dev to serve 2.")
			} else {
				require.ErrorIs(t, err, tc.want)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
