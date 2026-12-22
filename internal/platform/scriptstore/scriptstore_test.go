package scriptstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/runexclusive"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libraryuse"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// testAuthor is the author every write in these tests is attributed to. It
// carries roles because a version snapshots the authority its author held,
// which is what a run of that version presents.
var testAuthor = script.Author{Email: "jane@example.com", Roles: []string{"analyst"}}

// scriptSelectColumns is the result-set shape a SELECT mock must return, in
// scriptColumns order.
var scriptSelectColumns = []string{
	"id", "name", "display_name", "description", "category", "source_code", "params",
	"owner_email", "tags", "enabled", "status",
	"superseded_by", "deprecated_at", "version",
	"created_at", "updated_at", "library", "library_loads", "exclusive", "is_form", "released_version",
}

var rowTime = time.Unix(1700000000, 0).UTC()

// rowSpec describes the script row a SELECT mock should return.
type rowSpec struct {
	id         string
	name       string
	owner      string
	paramsJSON []byte
	source     string
	category   string
	exclusive  runexclusive.Mode
	released   int
	isForm     bool
}

// scriptRow returns one full result row in scriptColumns order.
func scriptRow(spec rowSpec) []driver.Value {
	source := spec.source
	if source == "" {
		source = "print(1)"
	}
	return []driver.Value{
		spec.id, spec.name, "Daily", "A daily report", spec.category, source, spec.paramsJSON,
		spec.owner, pq.Array([]string{}), true, "active",
		"", nil, 1, rowTime, rowTime,
		false, pq.Array([]string{}), string(spec.exclusive.Or()), spec.isForm, spec.released,
	}
}

func emptyParams(t *testing.T) []byte {
	t.Helper()
	data, err := json.Marshal([]script.Param{})
	require.NoError(t, err)
	return data
}

func newMock(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

// expectLiveRowUpdate stands in for updateTx's write of the live script row.
// It is a QueryRow rather than an Exec because the statement reports, through
// RETURNING, whether the write moved the text the scripts index is built from;
// indexChanged is that answer.
func expectLiveRowUpdate(mock sqlmock.Sqlmock, indexChanged bool) {
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE scripts")).
		WillReturnRows(sqlmock.NewRows([]string{"changed", "library"}).AddRow(indexChanged, false))
	expectRestamp(mock)
}

// expectRestamp stands in for the re-stamp of the script's open runs with its
// exclusive setting, which every write of the live row carries (#1986).
func expectRestamp(mock sqlmock.Sqlmock) {
	mock.ExpectExec(regexp.QuoteMeta("UPDATE script_runs SET exclusive")).
		WillReturnResult(sqlmock.NewResult(0, 0))
}

// expectLiveRowUpdateMissing stands in for updateTx against a script id that no
// longer exists: no row is returned, which is how the statement reports it.
func expectLiveRowUpdateMissing(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE scripts")).
		WillReturnRows(sqlmock.NewRows([]string{"changed", "library"}))
}

// TestGetByName_ResolvesWithinTheOwner proves a name lookup names an owner: two
// people may each keep a "daily", and neither reaches the other's.
func TestGetByName_ResolvesWithinTheOwner(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery(regexp.QuoteMeta("FROM scripts WHERE name = $1 AND owner_email = $2")).
		WithArgs("daily", "jane@example.com").
		WillReturnRows(sqlmock.NewRows(scriptSelectColumns).
			AddRow(scriptRow(rowSpec{id: "script_1", name: "daily", owner: "jane@example.com", paramsJSON: emptyParams(t)})...))

	got, err := s.GetByName(context.Background(), "jane@example.com", "daily")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "daily", got.Name)
	assert.Equal(t, "jane@example.com", got.OwnerEmail)
	assert.Equal(t, []script.Param{}, got.Params, "a nil params slice is normalized so JSON carries [] not null")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestGetByName_UnidentifiedCallerReachesNothing proves the ownerless rows a
// transfer exists to adopt are not addressable by a name lookup: the query is
// never issued.
func TestGetByName_UnidentifiedCallerReachesNothing(t *testing.T) {
	s, mock := newMock(t)

	got, err := s.GetByName(context.Background(), "", "daily")
	require.NoError(t, err)
	assert.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestGet_NotFoundIsNilNil pins the store contract every caller branches on.
func TestGet_NotFoundIsNilNil(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM scripts").WillReturnRows(sqlmock.NewRows(scriptSelectColumns))

	got, err := s.GetByName(context.Background(), "jane@example.com", "missing")
	require.NoError(t, err)
	assert.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGet_QueryErrorIsWrapped(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM scripts").WillReturnError(errors.New("boom"))

	_, err := s.GetByID(context.Background(), "script_1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get script")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGet_MalformedParamsAreReported(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM scripts").
		WillReturnRows(sqlmock.NewRows(scriptSelectColumns).
			AddRow(scriptRow(rowSpec{id: "script_1", name: "daily", owner: "j@example.com", paramsJSON: []byte("{not json")})...))

	_, err := s.GetByName(context.Background(), "jane@example.com", "daily")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unmarshal script params")
}

// TestCreate_WritesTheRowAndItsFirstSnapshot pins the invariant that a script
// never exists without the version history that explains it.
func TestCreate_WritesTheRowAndItsFirstSnapshot(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO scripts")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at", "is_form"}).
			AddRow("script_1", rowTime, rowTime, false))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO script_versions")).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO script_resource_pins")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	sc := &script.Script{Name: "daily", Source: "print(1)", OwnerEmail: "j@example.com"}
	require.NoError(t, s.Create(context.Background(), sc, testAuthor))
	assert.Equal(t, "script_1", sc.ID)
	assert.Equal(t, 1, sc.Version)
	assert.Equal(t, script.StatusActive, sc.Status, "a saved script runs: creation defaults straight to active")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCreate_RollsBackWhenTheSnapshotFails(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO scripts")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at", "is_form"}).
			AddRow("script_1", rowTime, rowTime, false))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO script_versions")).WillReturnError(errors.New("boom"))
	mock.ExpectRollback()

	err := s.Create(context.Background(), &script.Script{Name: "daily"}, testAuthor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "insert script version")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdate_MissingRowIsAnError(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	expectLiveRowUpdateMissing(mock)
	mock.ExpectRollback()

	err := s.Update(context.Background(), &script.Script{ID: "script_1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
	require.NoError(t, mock.ExpectationsWereMet())
}

// expectLockedCascadeRead queues the two reads the delete makes before it
// removes anything: the lock on the script row, which is what stops a child
// row arriving between the read and the delete, and the read of what hangs
// off it.
func expectLockedCascadeRead(mock sqlmock.Sqlmock, id string, handlers, runs, state bool) {
	mock.ExpectQuery(regexp.QuoteMeta("FROM scripts WHERE id = $1 FOR UPDATE")).WithArgs(id).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
	expectLibraryUnused(mock, id)
	mock.ExpectQuery(regexp.QuoteMeta("FROM script_handlers")).WithArgs(id).
		WillReturnRows(sqlmock.NewRows([]string{"a", "b", "c"}).AddRow(handlers, runs, state))
}

// expectLibraryUnused queues the read that refuses deleting a library another
// script loads, answering that none does.
func expectLibraryUnused(mock sqlmock.Sqlmock, id string) {
	mock.ExpectQuery(regexp.QuoteMeta("unnest(u.library_loads)")).WithArgs(id).
		WillReturnRows(sqlmock.NewRows([]string{"users"}).AddRow(pq.Array([]string{})))
}

// TestDelete_RefusesALibraryInUse: a library another script's current source
// loads is not deleted, and the refusal names the scripts (#1941).
func TestDelete_RefusesALibraryInUse(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("FOR UPDATE")).WithArgs("lib").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("lib"))
	mock.ExpectQuery(regexp.QuoteMeta("unnest(u.library_loads)")).WithArgs("lib").
		WillReturnRows(sqlmock.NewRows([]string{"users"}).AddRow(pq.Array([]string{"daily", "weekly"})))
	mock.ExpectRollback()
	_, err := s.Delete(context.Background(), "lib")
	var inUse *libraryuse.InUseError
	require.ErrorAs(t, err, &inUse)
	assert.Equal(t, []string{"daily", "weekly"}, inUse.Users)

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("FOR UPDATE")).WithArgs("lib").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("lib"))
	mock.ExpectQuery(regexp.QuoteMeta("unnest(u.library_loads)")).WithArgs("lib").WillReturnError(errors.New("boom"))
	mock.ExpectRollback()
	_, err = s.Delete(context.Background(), "lib")
	assert.ErrorContains(t, err, "read the scripts loading a library")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestLibrarySource reads one version of a library and answers
// scriptlib.ErrNotFound for one that does not exist.
func TestLibrarySource(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery(regexp.QuoteMeta("WHERE s.library AND s.name = $1 AND v.version = $2")).WithArgs("dates", 2).
		WillReturnRows(sqlmock.NewRows([]string{"source_code"}).AddRow("def f():\n    return 1\n"))
	src, err := s.LibrarySource(context.Background(), "dates", 2)
	require.NoError(t, err)
	assert.Equal(t, "def f():\n    return 1\n", src)

	mock.ExpectQuery(regexp.QuoteMeta("WHERE s.library")).WithArgs("dates", 9).WillReturnError(sql.ErrNoRows)
	_, err = s.LibrarySource(context.Background(), "dates", 9)
	require.ErrorIs(t, err, scriptlib.ErrNotFound)

	mock.ExpectQuery(regexp.QuoteMeta("WHERE s.library")).WithArgs("dates", 3).WillReturnError(errors.New("boom"))
	_, err = s.LibrarySource(context.Background(), "dates", 3)
	assert.ErrorContains(t, err, "read library dates@3")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestUsedBy lists the scripts loading a library with the version each loads.
func TestUsedBy(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery(regexp.QuoteMeta("unnest(s.library_loads)")).WithArgs("dates").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name", "owner_email", "version", "latest"}).
			AddRow("s1", "weekly", "Weekly", "jane@example.com", 2, 3).
			AddRow("s2", "survey", "Survey", "sam@example.com", 3, 3))
	uses, err := s.UsedBy(context.Background(), "dates")
	require.NoError(t, err)
	assert.Equal(t, []libraryuse.Use{
		{ScriptID: "s1", Name: "weekly", DisplayName: "Weekly", OwnerEmail: "jane@example.com", Version: 2, Latest: 3, Behind: true},
		{ScriptID: "s2", Name: "survey", DisplayName: "Survey", OwnerEmail: "sam@example.com", Version: 3, Latest: 3},
	}, uses, "a script loading an older version than the newest is behind (#3252)")

	mock.ExpectQuery(regexp.QuoteMeta("FROM unnest($1::text[], $2::int[])")).
		WillReturnRows(sqlmock.NewRows([]string{"name", "pinned", "latest", "version", "summary", "author", "created_at"}).
			AddRow("dates", 3, 3, nil, "", nil, nil))
	assert.Equal(t, []scriptlib.Pin{{Name: "dates", Version: 3, Latest: 3, Changes: []scriptlib.PinChange{}}},
		s.LibraryPins(context.Background(), []string{"dates@3"}), "the store reads each pin beside its newest version")

	mock.ExpectQuery(regexp.QuoteMeta("unnest(s.library_loads)")).WithArgs("none").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name", "owner_email", "version", "latest"}))
	uses, err = s.UsedBy(context.Background(), "none")
	require.NoError(t, err)
	assert.Equal(t, []libraryuse.Use{}, uses, "an empty list is [], never null")

	mock.ExpectQuery(regexp.QuoteMeta("unnest(s.library_loads)")).WillReturnError(errors.New("boom"))
	_, err = s.UsedBy(context.Background(), "x")
	assert.ErrorContains(t, err, "list the scripts loading x")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestDelete(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	expectLockedCascadeRead(mock, "script_1", true, true, true)
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM scripts")).WithArgs("script_1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	removed, err := s.Delete(context.Background(), "script_1")
	require.NoError(t, err)
	assert.Equal(t, script.Removed{Handlers: true, Runs: true, State: true}, removed)

	// A script that was never scheduled, never ran and saved no state reports
	// none of the three, which is what keeps the caller's account of the
	// delete from naming what was not there.
	mock.ExpectBegin()
	expectLockedCascadeRead(mock, "bare", false, false, false)
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM scripts")).WithArgs("bare").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	removed, err = s.Delete(context.Background(), "bare")
	require.NoError(t, err)
	assert.Equal(t, script.Removed{}, removed)

	// A script already gone is found at the lock, before anything is read or
	// removed, and is a not-found rather than a failure of the platform's own.
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("FOR UPDATE")).WithArgs("gone").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()
	_, err = s.Delete(context.Background(), "gone")
	require.ErrorIs(t, err, script.ErrNotFound)

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("FOR UPDATE")).WithArgs("unlockable").
		WillReturnError(errors.New("boom"))
	mock.ExpectRollback()
	_, err = s.Delete(context.Background(), "unlockable")
	assert.ErrorContains(t, err, "lock script for delete")

	mock.ExpectBegin()
	expectLockedCascadeRead(mock, "bad", false, false, false)
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM scripts")).WithArgs("bad").
		WillReturnError(errors.New("boom"))
	mock.ExpectRollback()
	_, err = s.Delete(context.Background(), "bad")
	assert.ErrorContains(t, err, "delete script")

	// A failure reading the cascade fails the delete rather than reporting an
	// empty account of a removal that happened.
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("FOR UPDATE")).WithArgs("unreadable").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("unreadable"))
	expectLibraryUnused(mock, "unreadable")
	mock.ExpectQuery(regexp.QuoteMeta("FROM script_handlers")).WithArgs("unreadable").
		WillReturnError(errors.New("boom"))
	mock.ExpectRollback()
	_, err = s.Delete(context.Background(), "unreadable")
	assert.ErrorContains(t, err, "read what a script delete cascades")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestBuildListQuery covers the filter assembly directly, including the
// three-column search clause whose placeholder index is repeated.
func TestBuildListQuery(t *testing.T) {
	enabled := true
	query, args := buildListQuery(script.ListFilter{
		OwnerEmail: "j@example.com",
		Enabled:    &enabled, Status: "active", Search: "sales", Limit: 10,
	})
	assert.Contains(t, query, "owner_email = $1")
	assert.Contains(t, query, "enabled = $2")
	assert.Contains(t, query, "status = $3")
	assert.Contains(t, query, "(name ILIKE $4 OR display_name ILIKE $4 OR description ILIKE $4)")
	assert.Contains(t, query, "LIMIT $5")
	assert.NotContains(t, query, "MISSING", "every placeholder must be numbered")
	require.Len(t, args, 5)
	assert.Equal(t, "%sales%", args[3])
	assert.Equal(t, 10, args[4])

	// No owner is the administrator's listing: every script, unfiltered.
	query, args = buildListQuery(script.ListFilter{})
	assert.NotContains(t, query, "WHERE")
	assert.Equal(t, []any{defaultListLimit}, args)

	// An over-large limit is clamped rather than honored.
	_, args = buildListQuery(script.ListFilter{Limit: 100000})
	assert.Equal(t, defaultListLimit, args[0])
}

// TestBuildListQuery_FacetAxes covers the two axes the listing gained with the
// category (#1369). The tag arm is an OVERLAP rather than a containment: naming
// two tags asks for the scripts carrying either, which is the union of two
// shelves and not their intersection.
// TestBuildListQuery_Kind narrows to libraries or to the scripts that run
// (#1941).
func TestBuildListQuery_Kind(t *testing.T) {
	library := true
	query, args := buildListQuery(script.ListFilter{Library: &library})
	assert.Contains(t, query, "library = $1")
	assert.Equal(t, true, args[0])
}

// TestBuildListQuery_HandlerTypes narrows to the scripts holding a handler of
// a type, to the scripts holding none, or to either (#2435), read from the
// script_handlers view, in the listing and in both counts.
func TestBuildListQuery_HandlerTypes(t *testing.T) {
	holds := "EXISTS (SELECT 1 FROM script_handlers h WHERE h.script_id = scripts.id AND h.type = ANY($1))"
	empty := "NOT EXISTS (SELECT 1 FROM script_handlers h WHERE h.script_id = scripts.id)"
	cases := []struct {
		name     string
		types    []string
		contains []string
		absent   []string
		firstArg any
	}{
		{
			name: "kinds", types: []string{"schedule", "form"},
			contains: []string{holds}, absent: []string{empty},
			firstArg: pq.Array([]string{"schedule", "form"}),
		},
		{
			name: "none alone takes no argument", types: []string{"none"},
			contains: []string{"WHERE " + empty}, absent: []string{"h.type = ANY"},
			firstArg: defaultListLimit,
		},
		{
			name: "none or a kind is a disjunction", types: []string{"none", "webhook"},
			contains: []string{"(" + holds + " OR " + empty + ")"},
			firstArg: pq.Array([]string{"webhook"}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := script.ListFilter{HandlerTypes: tc.types}
			query, args := buildListQuery(f)
			count, _ := buildCountQuery(f)
			scheduled, _ := buildScheduledCountQuery(f)
			for _, q := range []string{query, count, scheduled} {
				for _, want := range tc.contains {
					assert.Contains(t, q, want)
				}
				for _, not := range tc.absent {
					assert.NotContains(t, q, not)
				}
			}
			assert.Equal(t, tc.firstArg, args[0])
		})
	}

	// No types is no filter.
	query, _ := buildListQuery(script.ListFilter{HandlerTypes: []string{}})
	assert.NotContains(t, query, "script_handlers")
}

func TestBuildListQuery_FacetAxes(t *testing.T) {
	query, args := buildListQuery(script.ListFilter{Category: "reporting"})
	assert.Contains(t, query, "category = $1")
	require.Len(t, args, 2)
	assert.Equal(t, "reporting", args[0])

	query, _ = buildListQuery(script.ListFilter{Tags: []string{"sales", "weekly"}})
	assert.Contains(t, query, "tags && $1")

	// Both axes together are a conjunction: a reader who pressed a category and
	// a tag asked for the scripts that are both.
	query, _ = buildListQuery(script.ListFilter{Category: "reporting", Tags: []string{"sales"}})
	assert.Contains(t, query, "category = $1 AND tags && $2")

	// An empty tag list is not a filter for "no tags", which would answer an
	// unfiltered listing with nothing.
	query, _ = buildListQuery(script.ListFilter{Tags: []string{}})
	assert.NotContains(t, query, "tags &&")
}

// TestScanScript_ReadsTheCategory proves the column reaches the record. The
// scan order is positional, so a column added to scriptColumns without a
// matching destination silently shifts every field after it.
func TestScanScript_ReadsTheCategory(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery(regexp.QuoteMeta("FROM scripts WHERE id = $1")).
		WillReturnRows(sqlmock.NewRows(scriptSelectColumns).AddRow(scriptRow(rowSpec{
			id: "script_1", name: "daily", owner: "jane@example.com", paramsJSON: emptyParams(t), category: "reporting",
		})...))

	got, err := s.GetByID(context.Background(), "script_1")

	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "reporting", got.Category)
	assert.Equal(t, "daily", got.Name, "the fields after the new column still land where they belong")
	assert.Equal(t, "A daily report", got.Description)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestList(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM scripts").
		WillReturnRows(sqlmock.NewRows(scriptSelectColumns).
			AddRow(scriptRow(rowSpec{id: "script_1", name: "a", owner: "j@example.com", paramsJSON: emptyParams(t)})...).
			AddRow(scriptRow(rowSpec{id: "script_2", name: "b", owner: "j@example.com", paramsJSON: emptyParams(t)})...))

	got, err := s.List(context.Background(), script.ListFilter{})
	require.NoError(t, err)
	assert.Len(t, got, 2)
	require.NoError(t, mock.ExpectationsWereMet())

	mock.ExpectQuery("FROM scripts").WillReturnError(errors.New("boom"))
	_, err = s.List(context.Background(), script.ListFilter{})
	assert.ErrorContains(t, err, "list scripts")
}

func TestList_ScanErrorPropagates(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM scripts").
		WillReturnRows(sqlmock.NewRows(scriptSelectColumns).
			AddRow(scriptRow(rowSpec{id: "script_1", name: "a", owner: "j@example.com", paramsJSON: []byte("{bad")})...))

	_, err := s.List(context.Background(), script.ListFilter{})
	assert.ErrorContains(t, err, "unmarshal script params")
}

// TestScriptColumns_MatchTheScanOrder is the cheap guard against the classic
// store bug: adding a column to the SELECT list without adding a destination to
// scanScript, which fails at runtime with a scan-arity error nobody sees until
// the query runs. Commas inside a function call (COALESCE) do not separate
// columns, so the split has to respect nesting.
func TestScriptColumns_MatchTheScanOrder(t *testing.T) {
	assert.Len(t, splitTopLevel(scriptColumns), len(scriptSelectColumns),
		"scriptColumns and the scan destinations in scanScript must have the same arity")
	assert.Len(t, splitTopLevel(versionColumns), len(versionSelectColumns),
		"versionColumns and the scan destinations in scanVersion must have the same arity")
}

// splitTopLevel splits a SQL column list on the commas that separate columns,
// ignoring commas nested inside parentheses.
func splitTopLevel(list string) []string {
	var (
		out   []string
		depth int
		start int
	)
	for i, r := range list {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(list[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(list[start:]))
}

func TestWithTx_BeginAndCommitErrors(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin().WillReturnError(errors.New("boom"))
	err := s.withTx(context.Background(), "op", func(*sql.Tx) error { return nil })
	assert.ErrorContains(t, err, "begin op")

	mock.ExpectBegin()
	mock.ExpectCommit().WillReturnError(errors.New("boom"))
	err = s.withTx(context.Background(), "op", func(*sql.Tx) error { return nil })
	assert.ErrorContains(t, err, "commit op")
	require.NoError(t, mock.ExpectationsWereMet())
}

// A script an application's release holds reads its released version, which
// is the version a run executes (#2411).
func TestGetByID_ReadsTheReleasedVersion(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM scripts").WillReturnRows(sqlmock.NewRows(scriptSelectColumns).
		AddRow(scriptRow(rowSpec{id: "s1", name: "api", owner: "jane@example.com", paramsJSON: emptyParams(t), released: 1})...))
	sc, err := s.GetByID(context.Background(), "s1")
	require.NoError(t, err)
	assert.Equal(t, 1, sc.ReleasedVersion)
	assert.Equal(t, 1, sc.RunVersion())
	sc.ReleasedVersion = 0
	assert.Equal(t, sc.Version, sc.RunVersion(), "a script in no released application runs its newest version")
}
