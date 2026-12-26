package sitestore

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

const (
	openJSON   = `{"original_id":"site_1","original":"marketing","started_from":"prod","start_release":3,"status":"open","released":0,"original_release":0,"created_by":"a@b","created_at":"2026-10-14T00:00:00Z","ended_by":"","ended_at":null}`
	closedJSON = `{"original_id":"site_1","original":"marketing","started_from":"prod","start_release":3,"status":"closed","ended_by":"a@b","ended_at":"2026-10-15T00:00:00Z","created_at":"2026-10-14T00:00:00Z"}`
)

func branchRow(raw any) *sqlmock.Rows { return sqlmock.NewRows([]string{"branch"}).AddRow(raw) }

// expectOpen locks a branch's row and reads its state.
func expectOpen(mock sqlmock.Sqlmock, state string) {
	mock.ExpectQuery(q("SELECT 1 FROM site_branches WHERE site_id = $1 FOR UPDATE")).WithArgs("site_2").WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
	mock.ExpectQuery(q("FROM site_branches b")).WithArgs("site_2").WillReturnRows(branchRow([]byte(state)))
}

func TestStartBranch(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	b := &site.Branch{OriginalID: "site_1", StartedFrom: "prod", StartRelease: 3, CreatedBy: "a@b"}
	mock.ExpectQuery(q("INSERT INTO site_branches")).WithArgs("site_2", "site_1", "prod", 3, "a@b").
		WillReturnRows(sqlmock.NewRows([]string{"status", "created_at"}).AddRow("open", rowTime))
	require.NoError(t, s.StartBranch(ctx, "site_2", b))
	assert.Equal(t, "open", b.Status)
	assert.Equal(t, rowTime, b.CreatedAt)
	mock.ExpectQuery(q("INSERT INTO site_branches")).WillReturnError(sql.ErrNoRows)
	require.ErrorIs(t, s.StartBranch(ctx, "site_2", b), site.ErrNotFound)
	mock.ExpectQuery(q("INSERT INTO site_branches")).WillReturnError(errDown)
	require.ErrorContains(t, s.StartBranch(ctx, "site_2", b), "record the branch")
}

func TestBranches(t *testing.T) {
	ctx := context.Background()
	cols := []string{"branch", "name", "description", "owner", "releases", "last"}
	s, mock := newMock(t)
	list := func(rows *sqlmock.Rows) ([]site.BranchSummary, error) {
		mock.ExpectQuery(q("WHERE b.original_id = $1 ORDER BY b.created_at DESC")).WithArgs("site_1").WillReturnRows(rows)
		return s.Branches(ctx, "site_1")
	}
	got, err := list(sqlmock.NewRows(cols).AddRow([]byte(openJSON), "redesign", "2026", "a@b", 4, rowTime))
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "redesign", got[0].Name)
	assert.Equal(t, 4, got[0].Releases)
	assert.Equal(t, rowTime, *got[0].ReleasedAt)
	assert.Equal(t, "marketing", got[0].Original)
	assert.True(t, got[0].Open())

	got, err = list(sqlmock.NewRows(cols))
	require.NoError(t, err)
	assert.Equal(t, []site.BranchSummary{}, got, "no branch is [], never null")
	_, err = list(sqlmock.NewRows([]string{"x"}).AddRow(1))
	require.ErrorContains(t, err, "read branch")
	_, err = list(sqlmock.NewRows(cols).AddRow([]byte(`{`), "r", "", "a@b", 0, nil))
	require.ErrorContains(t, err, "read a site's branch")
	_, err = list(sqlmock.NewRows(cols).AddRow([]byte(openJSON), "r", "", "a@b", 0, nil).RowError(0, errDown))
	require.ErrorContains(t, err, "list branches")
	mock.ExpectQuery(q("FROM site_branches b")).WillReturnError(errDown)
	_, err = s.Branches(ctx, "site_1")
	require.ErrorContains(t, err, "list branches")
}

func TestLeftGone(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	read := q("SELECT left_gone FROM site_branches")
	mock.ExpectQuery(read).WithArgs("site_2").WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow("{/team/}"))
	got, err := s.LeftGone(ctx, "site_2")
	require.NoError(t, err)
	assert.Equal(t, []string{"/team/"}, got)
	mock.ExpectQuery(read).WillReturnError(sql.ErrNoRows)
	got, err = s.LeftGone(ctx, "site_2")
	require.NoError(t, err)
	assert.Equal(t, []string{}, got)
	mock.ExpectQuery(read).WillReturnError(errDown)
	_, err = s.LeftGone(ctx, "site_2")
	require.ErrorContains(t, err, "left gone")

	mock.ExpectBegin()
	expectOpen(mock, openJSON)
	mock.ExpectExec(q("UPDATE site_branches SET redirects = CASE WHEN $2::bool")).WithArgs("/team/", true, "site_2").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetLeftGone(ctx, "site_2", "/team/", true))
}

func TestChosenRedirects(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	read := q("SELECT redirects FROM site_branches")
	mock.ExpectQuery(read).WithArgs("site_2").WillReturnRows(sqlmock.NewRows([]string{"r"}).AddRow([]byte(`{"/team":"/about"}`)))
	got, err := s.ChosenRedirects(ctx, "site_2")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"/team": "/about"}, got)
	mock.ExpectQuery(read).WillReturnError(sql.ErrNoRows)
	got, err = s.ChosenRedirects(ctx, "site_2")
	require.NoError(t, err)
	assert.Empty(t, got)
	mock.ExpectQuery(read).WillReturnError(errDown)
	_, err = s.ChosenRedirects(ctx, "site_2")
	require.ErrorContains(t, err, "redirects of a branch")

	mock.ExpectBegin()
	expectOpen(mock, openJSON)
	mock.ExpectQuery(q("UPDATE site_branches SET redirects = (redirects - $2::text[]) || $3::jsonb")).
		WithArgs("site_2", sqlmock.AnyArg(), []byte(`{"/team":"/about"}`), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"r"}).AddRow([]byte(`{"/team":"/about"}`)))
	mock.ExpectCommit()
	got, err = s.ChooseRedirects(ctx, "site_2", map[string]string{"/team": "/about", "/map": ""})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"/team": "/about"}, got)

	mock.ExpectBegin()
	expectOpen(mock, closedJSON)
	mock.ExpectRollback()
	_, err = s.ChooseRedirects(ctx, "site_2", map[string]string{"/team": "/about"})
	require.Error(t, err)
}

func TestCloseBranch(t *testing.T) {
	ctx := context.Background()
	closing := q("UPDATE site_branches SET status = 'closed'")
	t.Run("an open branch", func(t *testing.T) {
		s, mock := newMock(t)
		mock.ExpectBegin()
		expectOpen(mock, openJSON)
		mock.ExpectExec(closing).WithArgs("a@b", "site_2").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, s.CloseBranch(ctx, "site_2", "a@b"))
	})
	t.Run("one that ended", func(t *testing.T) {
		s, mock := newMock(t)
		mock.ExpectBegin()
		expectOpen(mock, closedJSON)
		mock.ExpectRollback()
		err := s.CloseBranch(ctx, "site_2", "a@b")
		_, ended := errors.AsType[*site.BranchEndedError](err)
		assert.True(t, ended, "%v", err)
	})
	t.Run("a site that is no branch", func(t *testing.T) {
		s, mock := newMock(t)
		mock.ExpectBegin()
		mock.ExpectQuery(q("FOR UPDATE")).WillReturnError(sql.ErrNoRows)
		mock.ExpectRollback()
		require.ErrorIs(t, s.CloseBranch(ctx, "site_2", "a@b"), site.ErrNotFound)
	})
	t.Run("the lock, the read and the write fail", func(t *testing.T) {
		s, mock := newMock(t)
		mock.ExpectBegin()
		mock.ExpectQuery(q("FOR UPDATE")).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorContains(t, s.CloseBranch(ctx, "site_2", "a@b"), "lock the branch")

		mock.ExpectBegin()
		mock.ExpectQuery(q("FOR UPDATE")).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
		mock.ExpectQuery(q("FROM site_branches b")).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorContains(t, s.CloseBranch(ctx, "site_2", "a@b"), "read the branch's state")

		mock.ExpectBegin()
		expectOpen(mock, `{`)
		mock.ExpectRollback()
		require.ErrorContains(t, s.CloseBranch(ctx, "site_2", "a@b"), "read a site's branch")

		mock.ExpectBegin()
		expectOpen(mock, openJSON)
		mock.ExpectExec(closing).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorContains(t, s.CloseBranch(ctx, "site_2", "a@b"), "change the branch")
	})
}

// A release of a branch is the original's release, the move of its dev and the
// end of the branch, or none of them.
func TestReleaseBranch(t *testing.T) {
	ctx := context.Background()
	move := func() *site.Pointer {
		return &site.Pointer{SiteID: "site_1", Environment: "dev", After: 6, Action: site.ActionBranch, Actor: "a@b", Detail: "redesign release 4"}
	}
	lock := func(mock sqlmock.Sqlmock) {
		mock.ExpectBegin()
		mock.ExpectQuery(q("FROM sites WHERE id = $1 FOR UPDATE")).WithArgs("site_1").WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
	}
	recorded := func(mock sqlmock.Sqlmock) {
		lock(mock)
		expectOpen(mock, openJSON)
		mock.ExpectQuery(q("FROM sites WHERE id = $1 FOR UPDATE")).WithArgs("site_1").WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
		mock.ExpectQuery(q("FROM site_branches b")).WithArgs("site_1").WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(q("SELECT COALESCE(MAX(number), 0) + 1")).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(7))
		mock.ExpectQuery(q("INSERT INTO site_releases")).WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(rowTime))
		mock.ExpectExec(q("INSERT INTO site_release_files")).WillReturnResult(sqlmock.NewResult(0, 2))
		mock.ExpectQuery(q("FROM site_release_changes(r.id)")).WillReturnRows(sqlmock.NewRows([]string{"a", "c", "r", "b"}).AddRow(1, 4, 0, int64(-20)))
		mock.ExpectQuery(q("FOR SHARE")).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
		mock.ExpectQuery(q("FROM site_branches b")).WithArgs("site_1").WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(q("FOR UPDATE OF e")).WillReturnRows(sqlmock.NewRows([]string{"n", "pruned"}).AddRow(6, false))
		mock.ExpectExec(q("UPDATE site_environments")).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(q("INSERT INTO site_deployments")).WithArgs("site_1", "dev", "branch", 6, 7, "a@b", "", "redesign release 4", false).WillReturnResult(sqlmock.NewResult(0, 1))
	}
	release := func() *site.Release {
		r := newRelease()
		r.Number = 0
		return r
	}
	t.Run("an open branch", func(t *testing.T) {
		s, mock := newMock(t)
		recorded(mock)
		mock.ExpectExec(q("UPDATE site_branches SET status = 'released'")).WithArgs("site_2", 4, 7, "a@b").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, s.ReleaseBranch(ctx, "site_2", 4, release(), move()))
	})
	t.Run("ending it fails, and the release goes with it", func(t *testing.T) {
		s, mock := newMock(t)
		recorded(mock)
		mock.ExpectExec(q("UPDATE site_branches SET status = 'released'")).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorContains(t, s.ReleaseBranch(ctx, "site_2", 4, release(), move()), "end the branch")
	})
	t.Run("another person released it first", func(t *testing.T) {
		s, mock := newMock(t)
		lock(mock)
		expectOpen(mock, closedJSON)
		mock.ExpectRollback()
		_, ended := errors.AsType[*site.BranchEndedError](s.ReleaseBranch(ctx, "site_2", 4, release(), move()))
		assert.True(t, ended)
	})
	t.Run("the original is gone", func(t *testing.T) {
		s, mock := newMock(t)
		mock.ExpectBegin()
		mock.ExpectQuery(q("FROM sites WHERE id = $1 FOR UPDATE")).WillReturnError(sql.ErrNoRows)
		mock.ExpectRollback()
		require.ErrorIs(t, s.ReleaseBranch(ctx, "site_2", 4, release(), move()), site.ErrNotFound)
	})
	t.Run("the release cannot be written", func(t *testing.T) {
		s, mock := newMock(t)
		lock(mock)
		expectOpen(mock, openJSON)
		mock.ExpectQuery(q("FROM sites WHERE id = $1 FOR UPDATE")).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorContains(t, s.ReleaseBranch(ctx, "site_2", 4, release(), move()), "lock site")
	})
}

// A site read says what it is a branch of, and one whose state cannot be read
// is an error, never an ordinary site.
func TestGet_ABranch(t *testing.T) {
	ctx := context.Background()
	row := func(raw any) *sqlmock.Rows {
		return sqlmock.NewRows(siteCols).AddRow("site_2", "redesign", "", "a@b", "prod", "a@b", rowTime, rowTime, raw)
	}
	s, mock := newMock(t)
	mock.ExpectQuery(q("FROM sites WHERE id = $1")).WillReturnRows(row([]byte(closedJSON)))
	mock.ExpectQuery(q("FROM site_environments")).WillReturnRows(sqlmock.NewRows(envCols))
	mock.ExpectQuery(q("FROM site_media")).WillReturnRows(sqlmock.NewRows([]string{"prefix"}))
	got, err := s.Get(ctx, "site_2")
	require.NoError(t, err)
	assert.Equal(t, "marketing", got.Branch.Original)
	require.ErrorContains(t, got.Branch.ReadOnly(), "read-only")
	mock.ExpectQuery(q("FROM sites WHERE id = $1")).WillReturnRows(row([]byte(`{`)))
	_, err = s.Get(ctx, "site_2")
	require.ErrorContains(t, err, "read a site's branch")
}

func TestPoint_AnEndedBranchMovesNowhere(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(q("FOR SHARE")).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
	mock.ExpectQuery(q("FROM site_branches b")).WillReturnRows(branchRow([]byte(closedJSON)))
	mock.ExpectRollback()
	_, ended := errors.AsType[*site.BranchEndedError](s.Point(context.Background(), site.Pointer{SiteID: "site_2", Environment: "dev", To: 1}))
	assert.True(t, ended)
}
