package sitestore

import (
	"context"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestMedia(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	cols := []string{"prefix", "scope", "scope_id", "folder", "content", "created_by", "created_at"}
	mock.ExpectQuery(q("FROM site_media WHERE site_id = $1 ORDER BY prefix")).WithArgs("site_1").
		WillReturnRows(sqlmock.NewRows(cols).AddRow("/media/", "global", "", "sites/m", true, "jane@example.com", rowTime))
	got, err := s.Media(ctx, "site_1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "sites/m", got[0].Folder)

	mock.ExpectQuery(q("FROM site_media")).WillReturnError(errDown)
	_, err = s.Media(ctx, "site_1")
	require.ErrorContains(t, err, "list media")

	mounts := []site.Mount{{Prefix: "/media/", Scope: "global", Folder: "sites/m", Content: true}, {Prefix: "/v/", Scope: "persona", ScopeID: "web", Folder: "v"}}
	change := func(now ...string) {
		mock.ExpectBegin()
		mock.ExpectQuery(q("FROM sites WHERE id = $1 FOR UPDATE")).WithArgs("site_1").WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
		rows := sqlmock.NewRows(cols)
		for _, at := range now {
			rows.AddRow(at, "global", "", "old", false, "jane@example.com", rowTime)
		}
		mock.ExpectQuery(q("FROM site_media WHERE site_id = $1")).WillReturnRows(rows)
	}
	had := []site.Mount{{Prefix: "/old/", Scope: "global", Folder: "old"}}
	change("/old/")
	mock.ExpectExec(q("DELETE FROM site_media WHERE site_id = $1 AND NOT (prefix = ANY($2))")).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(q("INSERT INTO site_media")).WithArgs("site_1", "/media/", "global", "", "sites/m", "jane@example.com", true).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(q("INSERT INTO site_media")).WithArgs("site_1", "/v/", "persona", "web", "v", "jane@example.com", false).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetMedia(ctx, "site_1", had, mounts, "jane@example.com"))

	change("/new/", "/old/")
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetMedia(ctx, "site_1", had, mounts, "x"), site.ErrFoldersMoved, "somebody added one meanwhile")

	change()
	mock.ExpectExec(q("DELETE FROM site_media")).WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetMedia(ctx, "site_1", nil, mounts, "x"), "remove media")

	change()
	mock.ExpectExec(q("DELETE FROM site_media")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(q("INSERT INTO site_media")).WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetMedia(ctx, "site_1", nil, mounts, "x"), "mount /media/")
}

func TestContentSites(t *testing.T) {
	ctx := context.Background()
	m := site.Mount{Scope: "persona", ScopeID: "web", Folder: "news"}
	s, mock := newMock(t)
	mock.ExpectQuery(q("SELECT site_id FROM site_media WHERE content")).WithArgs("persona", "web", "news").
		WillReturnRows(sqlmock.NewRows([]string{"site_id"}).AddRow("site_1").AddRow("site_2"))
	got, err := s.ContentSites(ctx, m)
	require.NoError(t, err)
	assert.Equal(t, []string{"site_1", "site_2"}, got)

	mock.ExpectQuery(q("FROM site_media")).WillReturnError(errDown)
	_, err = s.ContentSites(ctx, m)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(q("FROM site_media")).WillReturnRows(sqlmock.NewRows([]string{"site_id", "extra"}).AddRow("x", "y"))
	_, err = s.ContentSites(ctx, m)
	require.ErrorContains(t, err, "list sites with content")
	mock.ExpectQuery(q("FROM site_media")).WillReturnRows(sqlmock.NewRows([]string{"site_id"}).AddRow("x").RowError(0, errDown))
	_, err = s.ContentSites(ctx, m)
	require.ErrorIs(t, err, errDown)
}

func TestSetContentNext(t *testing.T) {
	ctx := context.Background()
	e := ContentEnvironment{SiteID: "site_1", Name: "dev", Stamp: "s1"}
	s, mock := newMock(t)
	mock.ExpectExec(q("UPDATE site_environments SET content_next_at")).WithArgs("site_1", "dev", rowTime, "s1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetContentNext(ctx, e, &rowTime))
	mock.ExpectExec(q("UPDATE site_environments SET content_next_at")).WithArgs("site_1", "dev", nil, "s1").WillReturnError(errDown)
	require.ErrorIs(t, s.SetContentNext(ctx, e, nil), errDown)
}

// A file is hidden before its first time and from its last one on, and says
// when that next changes (#3253).
func TestShownBetween(t *testing.T) {
	now := rowTime
	before, after := now.Add(-time.Hour), now.Add(time.Hour)
	for name, tt := range map[string]struct {
		from, until *time.Time
		hidden      bool
		ends, next  *time.Time
	}{
		"no times":         {},
		"not yet":          {from: &after, hidden: true, next: &after},
		"from this moment": {from: &now},
		"shown, then not":  {from: &before, until: &after, ends: &after, next: &after},
		"ends this moment": {until: &now, hidden: true},
		"over":             {from: &before, until: &before, hidden: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := ContentFile{At: now}
			f.shownBetween(tt.from, tt.until)
			assert.Equal(t, tt.hidden, f.Hidden)
			assert.Equal(t, tt.ends, f.Until)
			assert.Equal(t, tt.next, f.Next)
		})
	}
}
