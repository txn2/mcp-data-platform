package apireadop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var cols = []string{"method", "path", "added_by", "added_at"}

func TestClean(t *testing.T) {
	m, p, err := Clean(" post ", "/reports/{id}/search ")
	require.NoError(t, err)
	assert.Equal(t, "POST", m)
	assert.Equal(t, "/reports/{id}/search", p)
	for _, bad := range [][2]string{
		{"GET", "/x"},
		{"", "/x"},
		{"POST", "x"},
		{"POST", ""},
		{"POST", "/x?a=1"},
		{"POST", "/x/*"},
		{"POST", "/x/../y"},
		{"POST", "/x%2Fy"},
		{"POST", "//x"},
		{"POST", "/{a}/{b}"},
		{"POST", "/" + strings.Repeat("x", MaxPath)},
	} {
		_, _, err := Clean(bad[0], bad[1])
		require.Error(t, err, bad)
	}
}

func TestReads(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := &Store{DB: db}
	// The catalog declares /reports/purge beside /reports/{id}.
	name := func(_ context.Context, _, method, path string) string {
		if path == "/reports/purge" {
			return "purge"
		}
		return method + " one"
	}
	for _, c := range []struct {
		method, path string
		want, asked  bool
	}{
		{"POST", "/search", true, true},
		{"post", "/search?page=2", true, true},
		{"PUT", "/search", false, true},
		{"POST", "/search/all", false, true},
		{"POST", "/reports/7", true, true},
		{"POST", "/reports/purge", false, true},
		{"POST", "/reports/7/8", false, true},
		{"POST", "/reports/%2e", false, false},
		{"POST", "/reports/../search", false, false},
		{"POST", "search", false, false},
	} {
		if c.asked {
			mock.ExpectQuery("FROM api_read_operations").WithArgs("crm").WillReturnRows(sqlmock.NewRows(cols).
				AddRow("POST", "/search", "a", time.Now()).AddRow("POST", "/reports/{id}", "a", time.Now()))
		}
		assert.Equal(t, c.want, s.Reads(ctx, name, "crm", c.method, c.path), c.method+" "+c.path)
	}
	mock.ExpectQuery("FROM api_read_operations").WillReturnError(errors.New("down"))
	assert.False(t, s.Reads(ctx, name, "crm", "POST", "/search"), "what cannot be decided writes")
	assert.False(t, (*Store)(nil).Reads(ctx, nil, "crm", "POST", "/search"))
	assert.False(t, s.Reads(ctx, nil, "", "POST", "/search"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore(t *testing.T) {
	ctx, boom := context.Background(), errors.New("down")
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := &Store{DB: db}
	mock.ExpectExec("INSERT INTO api_read_operations").WithArgs("crm", "POST", "/s", "sam").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Add(ctx, "crm", "POST", "/s", "sam"))
	mock.ExpectExec("INSERT").WillReturnError(boom)
	require.ErrorIs(t, s.Add(ctx, "crm", "POST", "/s", "sam"), boom)
	mock.ExpectExec("DELETE").WithArgs("crm", "POST", "/s").WillReturnResult(sqlmock.NewResult(0, 1))
	ok, err := s.Remove(ctx, "crm", "POST", "/s")
	require.NoError(t, err)
	assert.True(t, ok)
	mock.ExpectExec("DELETE").WillReturnError(boom)
	_, err = s.Remove(ctx, "crm", "POST", "/s")
	require.ErrorIs(t, err, boom)
	mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewErrorResult(boom))
	_, err = s.Remove(ctx, "crm", "POST", "/s")
	require.ErrorIs(t, err, boom)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(cols))
	got, err := s.List(ctx, "crm")
	require.NoError(t, err)
	assert.NotNil(t, got)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(cols).AddRow("a", "b", "c", "not a time"))
	_, err = s.List(ctx, "crm")
	require.Error(t, err)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(cols).AddRow("a", "b", "c", time.Now()).RowError(0, boom))
	_, err = s.List(ctx, "crm")
	require.ErrorIs(t, err, boom)
}
