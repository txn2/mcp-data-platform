package resource

import (
	"context"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func folderStorePG(t *testing.T) (*postgresStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s, ok := NewPostgresStore(db).(*postgresStore)
	require.True(t, ok)
	return s, mock
}

var persona = ScopeFilter{Scope: ScopePersona, ScopeID: "ops"}

func countRow(n int) *sqlmock.Rows { return sqlmock.NewRows([]string{"count"}).AddRow(n) }

func TestFolderChain(t *testing.T) {
	assert.Equal(t, []string{"a", "a/b", "a/b/c"}, folderChain("a/b/c"))
	assert.Equal(t, []string{"a"}, folderChain("a"))
}

func TestPostgresCreateFolder(t *testing.T) {
	t.Run("records the chain", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM resources").
			WithArgs("persona", "ops", "data/new", "data/new/%").WillReturnRows(countRow(0))
		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM resource_folders").WillReturnRows(countRow(0))
		mock.ExpectExec("INSERT INTO resource_folders").
			WithArgs("persona", sqlmock.AnyArg(), "data", "me@example.com", sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO resource_folders").
			WithArgs("persona", sqlmock.AnyArg(), "data/new", "me@example.com", sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		require.NoError(t, s.CreateFolder(context.Background(), persona, "data/new", "me@example.com"))
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("a folder in use exists", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(2))
		assert.ErrorIs(t, s.CreateFolder(context.Background(), persona, "data", ""), ErrFolderExists)
	})
	t.Run("a stored folder exists", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectQuery("FROM resource_folders").WillReturnRows(countRow(1))
		assert.ErrorIs(t, s.CreateFolder(context.Background(), persona, "data", ""), ErrFolderExists)
	})
	t.Run("the read fails", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnError(errors.New("down"))
		assert.ErrorContains(t, s.CreateFolder(context.Background(), persona, "data", ""), "counting resources")
	})
	t.Run("the write fails", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectQuery("FROM resource_folders").WillReturnRows(countRow(0))
		mock.ExpectExec("INSERT INTO resource_folders").WillReturnError(errors.New("down"))
		assert.ErrorContains(t, s.CreateFolder(context.Background(), persona, "data", ""), "recording folder")
	})
}

func TestPostgresDeleteFolder(t *testing.T) {
	t.Run("deleted", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM resource_folders").
			WithArgs("persona", "ops", "data", "data/%").WillReturnResult(sqlmock.NewResult(0, 3))
		mock.ExpectExec("SELECT resource_folder_moved").WithArgs("persona/ops/data", nil).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, s.DeleteFolder(context.Background(), persona, "data"))
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("a global folder's write grants go with it (#2684)", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM resource_folders").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM portal_shares WHERE folder_path IS NOT NULL").WithArgs("reports").
			WillReturnResult(sqlmock.NewResult(0, 2))
		mock.ExpectExec("SELECT resource_folder_moved").WithArgs("global/reports", nil).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, s.DeleteFolder(context.Background(), ScopeFilter{Scope: ScopeGlobal}, "reports"))
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("the grants delete fails", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM resource_folders").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM portal_shares").WillReturnError(errors.New("down"))
		mock.ExpectRollback()
		assert.ErrorContains(t, s.DeleteFolder(context.Background(), ScopeFilter{Scope: ScopeGlobal}, "reports"), "write grants")
	})
	t.Run("the attributes cannot go with it", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM resource_folders").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("SELECT resource_folder_moved").WillReturnError(errors.New("down"))
		mock.ExpectRollback()
		assert.ErrorContains(t, s.DeleteFolder(context.Background(), persona, "data"), "attributes")
	})
	t.Run("holds files", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(1))
		assert.ErrorIs(t, s.DeleteFolder(context.Background(), persona, "data"), ErrFolderNotEmpty)
	})
	t.Run("names nothing", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM resource_folders").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()
		assert.ErrorIs(t, s.DeleteFolder(context.Background(), persona, "data"), ErrFolderEmpty)
	})
	t.Run("the count fails", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnError(errors.New("down"))
		assert.Error(t, s.DeleteFolder(context.Background(), persona, "data"))
	})
	t.Run("the delete fails", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM resource_folders").WillReturnError(errors.New("down"))
		mock.ExpectRollback()
		assert.ErrorContains(t, s.DeleteFolder(context.Background(), persona, "data"), "deleting folder")
	})
}

func TestPostgresFolderExists(t *testing.T) {
	s, mock := folderStorePG(t)
	mock.ExpectQuery("FROM resource_folders").WillReturnRows(countRow(1))
	ok, err := s.FolderExists(context.Background(), ScopeFilter{Scope: ScopeGlobal}, "brand")
	require.NoError(t, err)
	assert.True(t, ok)
}

// treeMock expects the statements of moving one file and its stored folders,
// each answering with failAt's error when it is that step.
func treeMock(mock sqlmock.Sqlmock, failAt string, parked int64, left int) {
	down := errors.New("down")
	exec := func(step, pattern string, n int64) bool {
		e := mock.ExpectExec(pattern)
		if step == failAt {
			e.WillReturnError(down)
			return false
		}
		e.WillReturnResult(sqlmock.NewResult(0, n))
		return true
	}
	mock.ExpectBegin()
	if !exec("park", "SET uri = .1 .. r.id", parked) || parked != 1 || !exec("move", "UPDATE resources r SET", 1) {
		return
	}
	q := mock.ExpectQuery("SELECT COUNT.* FROM resources WHERE .* AND NOT .id = ANY")
	if failAt == "left" {
		q.WillReturnError(down)
		return
	}
	q.WillReturnRows(countRow(left))
	if left > 0 || !exec("alias", "INSERT INTO resource_uri_aliases", 1) || !exec("clear alias", "DELETE FROM resource_uri_aliases", 0) {
		return
	}
	q = mock.ExpectQuery("SELECT path, created_by, created_at, description FROM resource_folders")
	if failAt == "read" {
		q.WillReturnError(down)
		return
	}
	q.WillReturnRows(sqlmock.NewRows([]string{"path", "created_by", "created_at", "description"}).
		AddRow("a/b", "x@example.com", time.Unix(0, 0), "Daily exports"))
	if !exec("clear", "DELETE FROM resource_folders", 1) || !exec("write", "INSERT INTO resource_folders .*description", 1) ||
		!exec("chain", "INSERT INTO resource_folders", 1) || !exec("folders", "INSERT INTO resource_folders .*unnest", 1) {
		return
	}
	if !exec("attributes", "SELECT resource_folder_moved", 1) {
		return
	}
	c := mock.ExpectCommit()
	switch failAt {
	case "commit":
		c.WillReturnError(down)
	case "conflict at commit":
		c.WillReturnError(errors.New("duplicate key value violates unique constraint"))
	}
}

func treeMove() []Move {
	return []Move{{
		ID: "r1", Scope: ScopeUser, ScopeID: "u1", Path: "z", URI: "mcp://user/u1/z/f.csv", FromURI: "mcp://persona/ops/a/b/f.csv",
		From: From{Library: persona, Path: "a/b"},
	}}
}

func TestPostgresMoveFolderTree(t *testing.T) {
	tree := FolderRename{Library: persona, From: "a/b", To: "z", ToLibrary: ScopeFilter{Scope: ScopeUser, ScopeID: "u1"}}
	for name, tc := range map[string]struct {
		failAt string
		parked int64
		left   int
		want   string
		is     error
	}{
		"the folder moves":                {parked: 1},
		"a file changed since":            {parked: 0, is: ErrFolderChanged},
		"a file added since":              {parked: 1, left: 1, is: ErrFolderChanged},
		"an address taken at commit":      {parked: 1, failAt: "conflict at commit", is: ErrURIConflict},
		"the addresses cannot be vacated": {parked: 1, failAt: "park", want: "vacating"},
		"the files cannot be written":     {parked: 1, failAt: "move", want: "moving the folder's files"},
		"what is left cannot be counted":  {parked: 1, failAt: "left", want: "counting what is left"},
		"an alias cannot be recorded":     {parked: 1, failAt: "alias", want: "recording previous"},
		"an alias cannot be cleared":      {parked: 1, failAt: "clear alias", want: "clearing resource uri aliases"},
		"the folders cannot be read":      {parked: 1, failAt: "read", want: "reading folders"},
		"the folders cannot be cleared":   {parked: 1, failAt: "clear", want: "clearing moved folders"},
		"a folder cannot be written":      {parked: 1, failAt: "write", want: "writing moved folder"},
		"an ancestor cannot be recorded":  {parked: 1, failAt: "chain", want: "recording folder"},
		"a file's folder cannot be kept":  {parked: 1, failAt: "folders", want: "recording folders"},
		"the attributes cannot follow":    {parked: 1, failAt: "attributes", want: "attributes"},
		"the commit fails":                {parked: 1, failAt: "commit", want: "committing folder move"},
	} {
		t.Run(name, func(t *testing.T) {
			s, mock := folderStorePG(t)
			treeMock(mock, tc.failAt, tc.parked, tc.left)
			err := s.MoveFolderTree(context.Background(), tree, treeMove())
			switch {
			case tc.is != nil:
				require.ErrorIs(t, err, tc.is)
			case tc.want != "":
				require.ErrorContains(t, err, tc.want)
			default:
				require.NoError(t, err)
			}
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
	t.Run("cannot begin", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectBegin().WillReturnError(errors.New("down"))
		assert.ErrorContains(t, s.MoveFolderTree(context.Background(), tree, nil), "beginning folder move")
	})
}

// TestMoveFolderGrants: a folder's write grants follow it inside Global and end
// when it leaves (#3570).
func TestMoveFolderGrants(t *testing.T) {
	global := ScopeFilter{Scope: ScopeGlobal}
	for name, tc := range map[string]struct {
		tree    FolderRename
		pattern string
		want    string
	}{
		"inside Global": {FolderRename{Library: global, From: "a", To: "b"}, "UPDATE portal_shares", "moving the folder's write grants"},
		"out of Global": {FolderRename{Library: global, From: "a", To: "a", ToLibrary: persona}, "DELETE FROM portal_shares", "ending the folder's write grants"},
		"in another":    {FolderRename{Library: persona, From: "a", To: "b"}, "", ""},
		"into Global":   {FolderRename{Library: persona, From: "a", To: "a", ToLibrary: global}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			for _, fails := range []bool{false, true} {
				s, mock := folderStorePG(t)
				mock.ExpectBegin()
				if tc.pattern != "" {
					e := mock.ExpectExec(tc.pattern)
					e.WillReturnResult(sqlmock.NewResult(0, 1))
					if fails {
						e.WillReturnError(errors.New("down"))
					}
				}
				tx, err := s.db.BeginTx(context.Background(), nil)
				require.NoError(t, err)
				err = moveFolderGrants(context.Background(), tx, tc.tree)
				if fails && tc.pattern != "" {
					require.ErrorContains(t, err, tc.want)
				} else {
					require.NoError(t, err)
				}
				assert.NoError(t, mock.ExpectationsWereMet())
			}
		})
	}
}

func TestPostgresFolderReads(t *testing.T) {
	ctx := context.Background()
	s, mock := folderStorePG(t)
	mock.ExpectQuery("FROM resources WHERE uri = ANY").WillReturnRows(resourceRows("mcp://persona/ops/a/f.csv"))
	got, err := s.FiledAt(ctx, []string{"mcp://persona/ops/a/f.csv"})
	require.NoError(t, err)
	require.Len(t, got, 1)

	mock.ExpectQuery("FROM resources WHERE .*path LIKE .* ORDER BY path, filename, id LIMIT").WillReturnError(errors.New("down"))
	_, err = s.FilesUnder(ctx, persona, "a", 3)
	require.ErrorContains(t, err, "reading files")

	mock.ExpectQuery("SELECT COUNT.* FROM resource_folders").WillReturnRows(countRow(4))
	n, err := s.FoldersUnder(ctx, persona, "a")
	require.NoError(t, err)
	assert.Equal(t, 4, n)

	mock.ExpectQuery("SELECT DISTINCT site_id FROM site_mounted_folders").WithArgs("persona", "ops", "a").
		WillReturnRows(sqlmock.NewRows([]string{"site_id"}).AddRow("site_1"))
	ids, err := s.SitesMounting(ctx, persona, "a")
	require.NoError(t, err)
	assert.Equal(t, []string{"site_1"}, ids)
	mock.ExpectQuery("SELECT DISTINCT site_id").WillReturnError(errors.New("down"))
	_, err = s.SitesMounting(ctx, persona, "a")
	require.ErrorContains(t, err, "sites serving a folder")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresPeople(t *testing.T) {
	s, mock := folderStorePG(t)
	mock.ExpectQuery("SELECT scope_id, SUM").WillReturnRows(
		sqlmock.NewRows([]string{"scope_id", "count", "email"}).
			AddRow("sub-1", 4, "one@example.com").
			AddRow("two@example.com", 1, nil).
			AddRow("sub-3", 0, nil))
	people, err := s.People(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []Person{
		{ScopeID: "sub-1", Email: "one@example.com", Count: 4},
		{ScopeID: "two@example.com", Email: "two@example.com", Count: 1},
		{ScopeID: "sub-3", Email: "", Count: 0},
	}, people)

	s, mock = folderStorePG(t)
	mock.ExpectQuery("SELECT scope_id").WillReturnError(errors.New("down"))
	_, err = s.People(context.Background())
	assert.ErrorContains(t, err, "listing people")
}

// TestPostgresInsertRecordsTheFolderOrNothing: the folder is written in the
// file's transaction, so a failure recording it or committing both is a
// failed insert (#1872).
func TestPostgresInsertRecordsTheFolderOrNothing(t *testing.T) {
	r := Resource{ID: "id-1", Scope: ScopeGlobal, Path: "samples", Filename: "x.csv", URI: "mcp://global/samples/x.csv"}
	t.Run("the folder cannot be recorded", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO resources").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("INSERT INTO resource_folders").WillReturnError(errors.New("down"))
		assert.ErrorContains(t, s.Insert(context.Background(), r), "recording folder")
	})
	t.Run("the commit fails", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO resources").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("INSERT INTO resource_folders").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit().WillReturnError(errors.New("down"))
		assert.ErrorContains(t, s.Insert(context.Background(), r), "committing insert")
	})
	t.Run("cannot begin", func(t *testing.T) {
		s, mock := folderStorePG(t)
		mock.ExpectBegin().WillReturnError(errors.New("down"))
		assert.ErrorContains(t, s.Insert(context.Background(), r), "beginning insert")
	})
}
