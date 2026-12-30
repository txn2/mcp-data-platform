package filelist

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var fileColumns = []string{
	"id", "name", "filename", "scope", "scope_id", "library_name", "path", "description", "type", "size", "tags", "version", "created", "updated",
	"uploader_sub", "uploader", "changed_by", "read", "from", "until", "site", "thumb", "dark", "shared_by", "shared_at", "may", "persona", "new",
}

// sharing is who shared a file with the caller and what they may do with it,
// empty for one the caller has without a share.
type sharing struct{ by, may string }

// one is a file of the list as the database gives it.
func one(rows *sqlmock.Rows, id string, scope resource.Scope, scopeID string, shared sharing) *sqlmock.Rows {
	var by, at, perm any
	if shared.by != "" {
		by, at, perm = shared.by, day, shared.may
	}
	return rows.AddRow(id, "Name of "+id, id+".csv", string(scope), scopeID, "Owner of "+id, "reports", "", "text/csv", 10, nil, 1, day, day,
		"u-bob", "bob@example.com", "bob@example.com", nil, nil, nil, false, false, false, by, at, perm, "", false)
}

// reads lets n numbers be read, each in a transaction of its own.
func (s *site) reads(n int) {
	for range n {
		s.mock.ExpectBegin()
		s.mock.ExpectExec("SET LOCAL jit").WillReturnResult(sqlmock.NewResult(0, 0))
		s.mock.ExpectRollback()
	}
}

// counted answers the numbers beside the list, of a list with every filter
// open but the one by tag, or with a search, where that one is among them.
func (s *site) counted() {
	s.reads(24)
	columns := []string{"part", "value", "n"}
	whole := sqlmock.NewRows(columns).AddRow(-1, "", 41).AddRow(0, "0", 1).AddRow(0, "1", 2).AddRow(0, "2", 3).
		AddRow(1, "tables", 9).AddRow(2, "csv", 9).AddRow(3, "", 9).AddRow(3, "read", 8).AddRow(4, "0", 4).AddRow(5, "bob@example.com", 9).
		AddRow(7, "", 9).AddRow(7, "bob@example.com", 8)
	searched := sqlmock.NewRows(columns).AddRow(-1, "", 41).AddRow(8, "weekly", 9).AddRow(9, "0", 5).AddRow(2, "csv", 9)
	s.mock.ExpectQuery(`\) AS f9_0`).WillReturnRows(searched)
	s.mock.ExpectQuery(`::text AS v7`).WillReturnRows(whole)
	s.mock.ExpectQuery(`unnest\(v0\)`).WillReturnRows(sqlmock.NewRows(columns).AddRow(-1, "", 62).AddRow(0, "weekly", 9))
	s.mock.ExpectQuery(`^SELECT count\(\*\) FROM resources`).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(62))
}

// page answers the files of the page: which they are, and then what is shown.
func (s *site) page(rows *sqlmock.Rows, ids ...string) {
	on := sqlmock.NewRows([]string{"id"})
	for _, id := range ids {
		on.AddRow(id)
	}
	s.mock.ExpectQuery("^SELECT resources.id FROM resources").WillReturnRows(on)
	if len(ids) > 0 {
		s.mock.ExpectQuery("^SELECT resources.id, resources.display_name").WillReturnRows(rows)
	}
}

// The reads of links are the whole process's, so tests that set them do not run
// beside others.
func links(t *testing.T, rows map[string]linkfilter.Row, trees ...[]project.Ref) {
	t.Helper()
	t.Cleanup(func() { linkfilter.InstallRows(nil); linkfilter.InstallTrees(nil) })
	linkfilter.InstallRows(func(context.Context, string, []string) (map[string]linkfilter.Row, error) { return rows, nil })
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) { return trees, nil })
}

// Of a file that is only shared the reader is told neither its library nor its
// folder, and may do with it what the share says.
func TestWhereAFileIsAndWhatMayBeDoneWithIt(t *testing.T) {
	links(t, map[string]linkfilter.Row{"own": {Projects: []project.Ref{{ID: "p1", Name: "Harbor Street"}}}})
	s := newSite(t, ann())
	s.counted()
	rows := sqlmock.NewRows(fileColumns)
	one(rows, "own", resource.ScopeUser, "ann@example.com", sharing{})
	one(rows, "team", resource.ScopePersona, "analyst", sharing{})
	one(rows, "all", resource.ScopeGlobal, "", sharing{})
	one(rows, "editable", resource.ScopeUser, "u-bob", sharing{"bob@example.com", "editor"})
	one(rows, "readable", resource.ScopePersona, "finance", sharing{"bob@example.com", "viewer"})
	// The files come in any order, and one is gone since.
	s.page(rows, "own", "team", "gone", "all", "editable", "readable")
	page := into[Page](t, s.get(t, "/list?f.tag=Weekly&sort=-size"))

	type may struct {
		library, name, path string
		change, move, del   bool
	}
	got := map[string]may{}
	for _, r := range page.Items {
		got[r.ID] = may{r.Library, r.LibraryName, r.Path, r.MayChange, r.MayMove, r.MayDelete}
	}
	assert.Equal(t, map[string]may{
		"own":      {"mine", "", "reports", true, true, true},
		"team":     {"persona:analyst", "Owner of team", "reports", false, false, false},
		"all":      {"global", "Owner of all", "reports", false, false, false},
		"editable": {"shared", "", "", true, false, false},
		"readable": {"shared", "", "", false, false, false},
	}, got)
	assert.Equal(t, "change", page.Items[3].Shared.May)
	assert.Equal(t, "read", page.Items[4].Shared.May)
	assert.Equal(t, "Harbor Street", page.Items[0].Projects[0].Name)
	assert.NotNil(t, page.Items[1].Projects)
	assert.NotNil(t, page.Items[1].Tags)
	assert.Equal(t, []string{"csv", "tables"}, []string{page.Items[0].Kind, page.Items[0].Group})

	assert.Equal(t, []int{41, 62}, []int{page.Total, page.All})
	assert.Equal(t, []listquery.Value{{Value: "read", Count: 8}}, unlabelled(page.Filters["may"]), "a file without a share is no value of it")
	assert.Equal(t, []listquery.Value{{Value: "bob@example.com", Count: 8}}, unlabelled(page.Filters["shared_by"]))
	assert.NotEmpty(t, page.Filters["kind"][0].Label)
	assert.NotContains(t, page.Filters, "unopened", "who reads what is for administrators")
}

func unlabelled(values []listquery.Value) []listquery.Value {
	out := make([]listquery.Value, len(values))
	for i, v := range values {
		out[i] = listquery.Value{Value: v.Value, Count: v.Count}
	}
	return out
}

// Where words are in the text of a file, the text around them is shown.
func TestTheTextAroundTheWords(t *testing.T) {
	links(t, nil)
	s := newSite(t, boss())
	s.counted()
	s.page(one(one(sqlmock.NewRows(fileColumns), "b", resource.ScopeUser, "u-gus", sharing{}), "a", resource.ScopeGlobal, "", sharing{}), "a", "b")
	s.mock.ExpectQuery("ts_headline").WillReturnRows(sqlmock.NewRows([]string{"id", "text"}).
		AddRow("a", "the opening of the "+wordFrom+"harbor"+wordTo+" store").AddRow("b", "no word marked"))
	page := into[Page](t, s.get(t, "/list?q=harbor"))
	require.Len(t, page.Items, 2)
	assert.Equal(t, []Part{{Text: "the opening of the "}, {Text: "harbor", Match: true}, {Text: " store"}}, page.Items[0].Found.Parts)
	assert.Nil(t, page.Items[1].Found)
	assert.Equal(t, "user:u-gus", page.Items[1].Library)
	assert.True(t, page.Items[1].MayMove)
	assert.Equal(t, 5, page.Filters["unopened"][0].Count)
}

// A project the reader cannot open is left out of the filters, and named so.
func TestAFilterByAProjectThatIsNotTheirs(t *testing.T) {
	links(t, nil, []project.Ref{{ID: "p1", Name: "Harbor Street"}})
	s := newSite(t, ann())
	s.counted()
	s.mock.ExpectQuery("in_projects").WillReturnRows(sqlmock.NewRows([]string{"projects", "count"}).AddRow("{p1}", 1).AddRow("{}", 1))
	s.page(nil)
	page := into[Page](t, s.get(t, "/list?f.project=secret"))
	assert.Equal(t, []string{"project"}, page.Removed)
	assert.Equal(t, []listquery.Value{{Value: "p1", Count: 1}, {Value: "none", Count: 1}}, unlabelled(page.Filters["project"]))
}

// The files are answered without waiting for the numbers, and the numbers
// without the files.
func TestThePartsOfAPage(t *testing.T) {
	links(t, nil)
	s := newSite(t, ann())
	s.reads(2)
	rows := sqlmock.NewRows(fileColumns)
	for _, id := range []string{"a", "b", "c"} {
		one(rows, id, resource.ScopeGlobal, "", sharing{})
	}
	s.page(rows, "a", "b", "c")
	page := into[Page](t, s.get(t, "/list?only=rows&page=3&per_page=2"))
	assert.Len(t, page.Items, 2)
	assert.Equal(t, 7, page.Total, "the two pages before it, this one, and one more")
	assert.True(t, page.Capped)
	assert.Empty(t, page.Filters)

	s = newSite(t, ann())
	s.reads(1)
	s.page(nil)
	page = into[Page](t, s.get(t, "/list?only=rows"))
	assert.NotNil(t, page.Items)
	assert.False(t, page.Capped)

	s = newSite(t, ann())
	s.counted()
	page = into[Page](t, s.get(t, "/list?only=counts&f.tag=weekly"))
	assert.Empty(t, page.Items)
	assert.Equal(t, 41, page.Total)
	refused(t, s.get(t, "/list?only=numbers"), http.StatusBadRequest, "only is rows or counts")
}

// In the list by upload a row stands for the files of one upload, and its
// number is asked for apart. A file only shared with the reader is by itself.
func TestListByUpload(t *testing.T) {
	links(t, nil)
	s := newSite(t, ann())
	s.reads(3)
	s.mock.ExpectQuery(`seen.library FROM resources`).WillReturnRows(sqlmock.NewRows([]string{"id", "by", "scope", "scope_id", "path", "at", "told"}).
		AddRow("a", "bob@example.com", "global", "", "photos", day, true).
		AddRow("b", "bob@example.com", "global", "", "photos", day.Add(-time.Minute), true).
		AddRow("c", "bob@example.com", "user", "u-bob", "photos", day.Add(-time.Minute), false).
		AddRow("d", "bob@example.com", "global", "", "photos", day.Add(-oneUpload), true))
	s.mock.ExpectQuery(`u.place`).WillReturnRows(sqlmock.NewRows([]string{"place", "n"}).AddRow(1, 2))
	s.mock.ExpectQuery(`WITH ORDINALITY|resources.filename`).WillReturnRows(one(one(sqlmock.NewRows(fileColumns), "c", resource.ScopeUser, "u-bob", sharing{by: "bob@example.com", may: "viewer"}), "a", resource.ScopeGlobal, "", sharing{}))
	page := into[Page](t, s.get(t, "/list?group=uploads&sort=-changed&per_page=2"))
	require.Len(t, page.Items, 2)
	assert.Equal(t, &Upload{Files: 2}, page.Items[0].Upload)
	assert.Nil(t, page.Items[1].Upload)
	assert.True(t, page.Capped)
	assert.Equal(t, 3, page.Total)
}

func TestListByUploadFails(t *testing.T) {
	links(t, nil)
	s := newSite(t, ann())
	s.reads(1)
	s.mock.ExpectQuery(`seen.library FROM resources`).WillReturnError(errors.New("secret of the database"))
	refused(t, s.get(t, "/list?group=uploads&sort=-changed"), http.StatusInternalServerError, "could not be read")
}

func TestListRefusals(t *testing.T) {
	links(t, nil)
	s := newSite(t, ann())
	for q, says := range map[string]string{
		"f.color=red":                           "this list has no filter",
		"f.unopened=30d":                        "this list has no filter",
		"sort=color":                            "this list has no order",
		"q=" + strings.Repeat("a", maxSearch+1): "more than 500 characters",
		"attr=a.b:is:c":                         "no attributes to filter by",
		"group=days":                            "group is uploads",
		"group=uploads":                         "group=uploads needs sort=-changed",
		"group=uploads&sort=-changed&page=2":    "answers the first page alone",
	} {
		refused(t, s.get(t, "/list?"+q), http.StatusBadRequest, says)
		refused(t, s.get(t, "/mine/place?"+q), http.StatusBadRequest, says)
	}
	s.caller = boss()
	// The rows alone: beside the numbers, whichever is read first says why.
	refused(t, s.get(t, "/list?f.unopened=90d&only=rows"), http.StatusBadRequest, "f.unopened is 30d")
	for _, library := range []string{"nowhere", "persona:finance", "colleagues", "user:"} {
		s = newSite(t, ann())
		for range 2 {
			s.mock.ExpectQuery("identity_subjects").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(""))
		}
		refused(t, s.get(t, "/list?library="+library), http.StatusNotFound, "this library is not there, or you cannot open it")
		refused(t, s.get(t, "/mine/place?library="+library), http.StatusNotFound, "this library is not there, or you cannot open it")
	}
}

// A part that cannot be read fails the page rather than leaving a gap in it.
func TestAListThatCannotBeRead(t *testing.T) {
	links(t, nil)
	for name, expect := range map[string]func(*site){
		"files": func(s *site) {
			s.mock.ExpectQuery("^SELECT resources.id FROM resources").WillReturnError(errors.New("secret"))
		},
		"half file": func(s *site) { s.page(sqlmock.NewRows([]string{"id"}).AddRow("a"), "a") },
		"text": func(s *site) {
			s.page(one(sqlmock.NewRows(fileColumns), "a", resource.ScopeGlobal, "", sharing{}), "a")
			s.mock.ExpectQuery("ts_headline").WillReturnError(errors.New("secret"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, ann())
			s.counted()
			expect(s)
			refused(t, s.get(t, "/list?q=harbor"), http.StatusInternalServerError, "the list could not be read")
		})
	}
	s := newSite(t, ann())
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) { return nil, errors.New("secret") })
	refused(t, s.get(t, "/list"), http.StatusInternalServerError, "the list could not be read")
	refused(t, s.get(t, "/mine/place"), http.StatusInternalServerError, "the list could not be read")
}

func TestThePlaceOfAFile(t *testing.T) {
	links(t, nil)
	s := newSite(t, ann())
	ids := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"id"}).AddRow("a").AddRow("mine").AddRow("z") }
	s.mock.ExpectQuery(`ORDER BY sh.shared_at DESC`).WillReturnRows(ids())
	got := into[listquery.Place](t, s.get(t, "/mine/place?library=shared"))
	assert.Equal(t, listquery.Place{Previous: "a", Next: "z", Position: 2, Total: 3}, got)
	s.mock.ExpectQuery(`ORDER BY LOWER\(resources.display_name\)`).WillReturnRows(ids())
	assert.Zero(t, into[listquery.Place](t, s.get(t, "/theirs/place?path=/reports/")).Position, "a file that is not in the list has no place")
}
