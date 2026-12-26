package filelist

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// holds is a row of what a library has: its scope, files, bytes, when the
// newest was changed and how many are new.
func holds(rows *sqlmock.Rows, scope, id string, files, fresh int) *sqlmock.Rows {
	return rows.AddRow(scope, id, files, files*100, day.Add(time.Duration(files)*time.Hour), fresh)
}

func (s *site) scopes(rows *sqlmock.Rows) {
	s.reads(1)
	s.mock.ExpectQuery("SELECT resources.scope, COALESCE").WillReturnRows(rows)
}

var (
	scopeColumns  = []string{"scope", "id", "files", "size", "newest", "new"}
	folderColumns = []string{"scope", "id", "path", "description", "files", "size", "newest", "fresh", "total"}
)

func byLibrary(out *Libraries) map[string]Library {
	by := map[string]Library{}
	for _, l := range out.Items {
		by[l.Library] = l
	}
	return by
}

func TestTheLibrariesOfAMember(t *testing.T) {
	s := newSite(t, ann())
	rows := sqlmock.NewRows(scopeColumns)
	holds(rows, "user", "u-ann", 3, 0)
	holds(rows, "user", "ann@example.com", 2, 1)
	holds(rows, "global", "", 7, 0)
	holds(rows, "project", "p1", 4, 0)
	holds(rows, "project", "gone", 4, 0)
	s.scopes(rows)
	s.mock.ExpectQuery(`MAX\(sh.shared_at\)`).WillReturnRows(sqlmock.NewRows([]string{"n", "size", "at", "new"}).AddRow(6, 60, day, 2))
	s.mock.ExpectQuery("FROM projects").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("p1", "Harbor Street"))
	got := into[Libraries](t, s.get(t, "/libraries"))
	names := make([]string, 0, len(got.Items))
	for _, l := range got.Items {
		names = append(names, l.Library)
	}
	assert.Equal(t, []string{"mine", "shared", "global", "persona:analyst", "project:p1"}, names, "the persona's without a file too, and none of a project that is gone")
	by := byLibrary(&got)
	assert.Equal(t, []int{5, 500, 1}, []int{by["mine"].Files, int(by["mine"].SizeBytes), by["mine"].New}, "files kept by the address are theirs too")
	assert.Equal(t, day.Add(3*time.Hour), *by["mine"].NewestAt)
	assert.Equal(t, 2, by["shared"].New)
	assert.Equal(t, "Harbor Street", by["project:p1"].Name)
	assert.True(t, by["mine"].MayAdd)
	assert.False(t, by["global"].MayAdd)
	assert.False(t, by["persona:analyst"].MayAdd)
}

func TestTheLibrariesOfAnAdministrator(t *testing.T) {
	s := newSite(t, boss())
	s.store.Personas = func() []string { return []string{"finance", "analyst"} }
	rows := sqlmock.NewRows(scopeColumns)
	holds(rows, "user", "u-gus", 1, 1)
	holds(rows, "user", "u-ann", 2, 0)
	holds(rows, "user", "u-bob", 3, 0)
	holds(rows, "persona", "finance", 4, 0)
	s.scopes(rows)
	s.mock.ExpectQuery(`MAX\(sh.shared_at\)`).WillReturnRows(sqlmock.NewRows([]string{"n", "size", "at", "new"}).AddRow(0, 0, nil, 0))
	got := into[Libraries](t, s.get(t, "/libraries"))
	by := byLibrary(&got)
	require.Len(t, got.Items, 7)
	assert.Equal(t, []int{1, 1}, []int{by["outside"].Files, by["outside"].People})
	assert.Equal(t, []int{5, 2}, []int{by["colleagues"].Files, by["colleagues"].People})
	assert.Equal(t, 4, by["persona:finance"].Files)
	assert.Contains(t, by, "persona:analyst")
	assert.True(t, by["global"].MayAdd)
	assert.Nil(t, by["shared"].NewestAt)
}

// A guest is not told of what everybody in the company has.
func TestAGuestHasNoGlobal(t *testing.T) {
	guest := Caller{Claims: resource.Claims{Sub: "u-gus", Email: "gus@client.example", NoGlobal: true}, Key: "u-gus", External: true}
	s := newSite(t, guest)
	s.scopes(sqlmock.NewRows(scopeColumns))
	s.mock.ExpectQuery(`MAX\(sh.shared_at\)`).WillReturnRows(sqlmock.NewRows([]string{"n", "size", "at", "new"}).AddRow(0, 0, nil, 0))
	got := into[Libraries](t, s.get(t, "/libraries"))
	assert.Len(t, got.Items, 2)
	refused(t, s.get(t, "/folders?library=global"), http.StatusNotFound, "this library is not there")
	refused(t, s.get(t, "/people?of=outside"), http.StatusNotFound, "this library is not there")
}

func TestLibrariesThatCannotBeRead(t *testing.T) {
	shared := func(s *site) {
		s.mock.ExpectQuery(`MAX\(sh.shared_at\)`).WillReturnRows(sqlmock.NewRows([]string{"n", "size", "at", "new"}).AddRow(0, 0, nil, 0))
	}
	for name, expect := range map[string]func(*site){
		"files": func(s *site) {
			shared(s)
			s.reads(1)
			s.mock.ExpectQuery("SELECT resources.scope").WillReturnError(errors.New("secret"))
		},
		"half": func(s *site) {
			shared(s)
			s.scopes(holds(sqlmock.NewRows(scopeColumns), "global", "", 1, 0).RowError(0, errors.New("secret")))
		},
		"shared": func(s *site) {
			s.scopes(sqlmock.NewRows(scopeColumns))
			s.mock.ExpectQuery(`MAX\(sh.shared_at\)`).WillReturnError(errors.New("secret"))
		},
		"projects": func(s *site) {
			shared(s)
			s.scopes(holds(sqlmock.NewRows(scopeColumns), "project", "p1", 1, 0))
			s.mock.ExpectQuery("FROM projects").WillReturnError(errors.New("secret"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, ann())
			expect(s)
			refused(t, s.get(t, "/libraries"), http.StatusInternalServerError, "could not be read")
		})
	}
}

// A person's files can be in two libraries, by their id and by their address,
// which are one folder on the page.
func TestTheFoldersOfAPlace(t *testing.T) {
	s := newSite(t, ann())
	s.reads(1)
	s.mock.ExpectQuery("folder f").WillReturnRows(sqlmock.NewRows(folderColumns).
		AddRow("user", "u-ann", "reports", "", 5, 50, day, 1, 5).AddRow("user", "ann@example.com", "reports", "All reports", 1, 10, nil, 0, 5).
		AddRow("user", "u-ann", "reports/weekly", "", 2, 20, day, 0, 5).AddRow("user", "ann@example.com", "reports/weekly", "Every Monday", 3, 30, day.Add(time.Hour), 1, 5).
		AddRow("user", "u-ann", "reports/yearly", "", 0, 0, nil, 0, 5))
	got := into[Folders](t, s.get(t, "/folders?library=mine&path=reports&direct=true"))
	require.NotNil(t, got.Folder)
	assert.Equal(t, []any{"reports", "All reports", 6}, []any{got.Folder.Name, got.Folder.Description, got.Folder.Files})
	require.Len(t, got.Items, 2)
	assert.Equal(t, 2, got.Total)
	weekly := got.Items[0]
	assert.Equal(t, []any{"mine", "weekly", "Every Monday", 5, 1}, []any{weekly.Library, weekly.Name, weekly.Description, weekly.Files, weekly.New})
	assert.Equal(t, day.Add(time.Hour), *weekly.NewestAt)
	assert.True(t, weekly.MayChange)
}

// A search says of each folder whose it is.
func TestFindingFolders(t *testing.T) {
	s := newSite(t, boss())
	s.reads(1)
	s.mock.ExpectQuery("strpos").WillReturnRows(sqlmock.NewRows(folderColumns).
		AddRow("project", "p1", "a/reports", "", 1, 1, day, 0, 700).AddRow("user", "u-ann", "reports", "", 1, 1, day, 0, 700).AddRow("global", "", "reports", "", 1, 1, day, 0, 700))
	s.mock.ExpectQuery("FROM projects").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("p1", "Harbor Street"))
	s.mock.ExpectQuery("unnest").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u-ann", "Ann Lind"))
	got := into[Folders](t, s.get(t, "/folders?q=Reports"))
	assert.Nil(t, got.Folder)
	assert.Equal(t, 700, got.Total)
	require.Len(t, got.Items, 3)
	assert.Equal(t, []string{"Harbor Street", "Ann Lind", ""}, []string{got.Items[0].LibraryName, got.Items[1].LibraryName, got.Items[2].LibraryName})
	assert.Equal(t, "reports", got.Items[0].Name)
}

// The folder asked for is not counted among those in it, wherever it stands
// among them.
func TestTheFolderItselfIsNotOneOfItsFolders(t *testing.T) {
	s := newSite(t, ann())
	s.reads(1)
	s.mock.ExpectQuery(`ORDER BY f.path <> \$\d+, LOWER`).WillReturnRows(sqlmock.NewRows(folderColumns).
		AddRow("global", "", "m", "", 1, 1, day, 0, 3).AddRow("global", "", "m/a", "", 1, 1, day, 0, 3).AddRow("global", "", "m/z", "", 1, 1, day, 0, 3))
	assert.Equal(t, 2, into[Folders](t, s.get(t, "/folders?library=global&path=m")).Total)
}

// A place shows all its folders, as far as a page can hold them, and a search
// ends sooner.
func TestWhereFoldersEnd(t *testing.T) {
	for words, most := range map[string]int{"": 10_000, "f": 500} {
		out := &Folders{}
		for i := range 10_001 {
			out.take(Folder{Library: Global, Path: fmt.Sprintf("f%d", i)}, Place{Library: Global}, words)
		}
		assert.Len(t, out.Items, most, words)
	}
}

func TestFolderRefusals(t *testing.T) {
	s := newSite(t, ann())
	refused(t, s.get(t, "/folders"), http.StatusBadRequest, "name a library, or words to find")
	refused(t, s.get(t, "/folders?library=persona:finance"), http.StatusNotFound, "this library is not there")
	for _, fails := range []func(){
		func() {
			s.reads(1)
			s.mock.ExpectQuery("folder f").WillReturnError(errors.New("secret"))
		},
		func() {
			s.reads(1)
			s.mock.ExpectQuery("folder f").WillReturnRows(sqlmock.NewRows([]string{"a"}).AddRow("b"))
		},
		func() {
			s.reads(1)
			s.mock.ExpectQuery("folder f").WillReturnRows(sqlmock.NewRows(folderColumns).AddRow("user", "u-bob", "x", "", 1, 1, day, 0, 1))
			s.mock.ExpectQuery("unnest").WillReturnError(errors.New("secret"))
		},
		func() {
			s.reads(1)
			s.mock.ExpectQuery("folder f").WillReturnRows(sqlmock.NewRows(folderColumns).AddRow("project", "p1", "x", "", 1, 1, day, 0, 1))
			s.mock.ExpectQuery("FROM projects").WillReturnError(errors.New("secret"))
		},
	} {
		fails()
		refused(t, s.get(t, "/folders?library=mine"), http.StatusInternalServerError, "could not be read")
	}
}
