package resourcedownload

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPostgresUses: the first download of a single-download link is recorded,
// a second is told apart, rows a day past their link are swept first, and a
// database that fails is an error.
func TestPostgresUses(t *testing.T) {
	assert.Nil(t, NewUses(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	u := NewUses(db)
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	exp := now.Add(time.Hour)

	sweep := `DELETE FROM resource_download_uses WHERE expires_at < \$1`
	insert := `INSERT INTO resource_download_uses \(link_id, resource_id, used_at, expires_at\) VALUES \(\$1, \$2, \$3, \$4\)\s+ON CONFLICT \(link_id\) DO NOTHING`
	mock.ExpectExec(sweep).WithArgs(now.Add(-24 * time.Hour)).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(insert).WithArgs("n1", "r1", now, exp).WillReturnResult(sqlmock.NewResult(0, 1))
	fresh, err := u.claim(ctx, "n1", "r1", exp, now)
	require.NoError(t, err)
	assert.True(t, fresh)

	mock.ExpectExec(sweep).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(insert).WillReturnResult(sqlmock.NewResult(0, 0))
	fresh, err = u.claim(ctx, "n1", "r1", exp, now)
	require.NoError(t, err)
	assert.False(t, fresh, "a second download")

	mock.ExpectExec(sweep).WillReturnError(errors.New("db down"))
	_, err = u.claim(ctx, "n2", "r1", exp, now)
	require.Error(t, err)
	mock.ExpectExec(sweep).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(insert).WillReturnError(errors.New("db down"))
	_, err = u.claim(ctx, "n2", "r1", exp, now)
	require.Error(t, err)
	mock.ExpectExec(sweep).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(insert).WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	_, err = u.claim(ctx, "n2", "r1", exp, now)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresZipLinks: a zip link is kept with its files after expired rows
// are swept, read back while it lives, and a failing database is an error.
func TestPostgresZipLinks(t *testing.T) {
	assert.Nil(t, NewZipLinks(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	z := NewZipLinks(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	l := zipLink{ID: "z1", Name: "x.zip", By: "u1", Expires: now.Add(time.Hour), Files: []zipFile{{ID: "r1", Key: "k1", Entry: "a.csv"}}}

	sweep := `DELETE FROM resource_zip_links WHERE expires_at <= \$1`
	insert := `INSERT INTO resource_zip_links \(id, name, minted_by, files, created_at, expires_at\)`
	mock.ExpectExec(sweep).WithArgs(now).WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectExec(insert).WithArgs("z1", "x.zip", "u1", []byte(`[{"id":"r1","key":"k1","entry":"a.csv"}]`), now, l.Expires).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, z.save(ctx, l, now))
	mock.ExpectExec(sweep).WillReturnError(errors.New("db down"))
	require.Error(t, z.save(ctx, l, now))
	mock.ExpectExec(sweep).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(insert).WillReturnError(errors.New("db down"))
	require.Error(t, z.save(ctx, l, now))

	sel := `SELECT name, files, expires_at FROM resource_zip_links WHERE id = \$1 AND expires_at > \$2`
	mock.ExpectQuery(sel).WithArgs("z1", now).WillReturnRows(sqlmock.NewRows([]string{"name", "files", "expires_at"}).
		AddRow("x.zip", []byte(`[{"id":"r1","key":"k1","entry":"a.csv"}]`), l.Expires))
	got, found, err := z.load(ctx, "z1", now)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, zipLink{ID: "z1", Name: "x.zip", Expires: l.Expires, Files: l.Files}, got)

	mock.ExpectQuery(sel).WillReturnRows(sqlmock.NewRows([]string{"name", "files", "expires_at"}))
	_, found, err = z.load(ctx, "z2", now)
	require.NoError(t, err)
	assert.False(t, found, "none, or expired")
	mock.ExpectQuery(sel).WillReturnError(errors.New("db down"))
	_, _, err = z.load(ctx, "z1", now)
	require.Error(t, err)
	mock.ExpectQuery(sel).WillReturnRows(sqlmock.NewRows([]string{"name", "files", "expires_at"}).AddRow("x.zip", []byte(`{`), l.Expires))
	_, _, err = z.load(ctx, "z1", now)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
