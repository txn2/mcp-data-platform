//go:build integration

package codeversions

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	dates11 = `FREE = ["2026-12-25"]

def is_holiday(day):
    """Says if a day is a holiday."""
    return day in FREE

def week_of(day):
    """The week of a day."""
    return day

def old_way(day):
    """Is taken away later."""
    return day

def test_week():
    """Tests are not functions of the library."""
    assert.eq(week_of("a"), "a")
`
	dates12 = `FREE = ["2026-12-25", "2027-01-01"]

def is_holiday(day):
    """Says if a day is a holiday."""
    return day in FREE

def week_of(day):
    """The week of a day."""
    return day

def working_days(days):
    """Counts working days."""
    return len([d for d in days if not is_holiday(d)])
`
	report = "load(\"lib:dates@11\", \"is_holiday\", free = \"week_of\")\nload(\"lib:acme/batching@1\", \"batch\")\n\ndef main():\n    \"\"\"Reports.\"\"\"\n    return is_holiday(\"2026-12-25\")\n"
)

type world struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	saved *Save
	in    bool
	seen  bool
	who   Caller
}

func (w *world) Versions(context.Context, string) (VendorLibrary, error) {
	if !w.seen {
		return VendorLibrary{Trusted: true}, nil
	}
	return VendorLibrary{Vendor: "Acme", Trusted: true, Seen: true, Versions: []VendorVersion{{Version: 2, Description: "Faster.", At: time.Now()}, {Version: 1}}}, nil
}

func (*world) Source(_ context.Context, _ string, version int) (string, error) {
	return map[int]string{1: "def batch(rows):\n    return rows\n", 2: "def batch(rows):\n    return rows[:1]\n"}[version], nil
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, db: testdb.New(t), mux: http.NewServeMux(), in: true, seen: true, who: Caller{Email: "sam@example.com"}}
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Caller: func(*http.Request) *Caller {
			if !w.in {
				return nil
			}
			return &w.who
		}, Environments: appstore.New(w.db), Vendors: w,
		Save: func(rw http.ResponseWriter, _ *http.Request, s Save) {
			w.saved = &s
			rw.WriteHeader(http.StatusOK)
		},
	})
	return w
}

func (w *world) script(name, source string, library bool, version int, loads string) string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.db.QueryRow(`INSERT INTO scripts (name, owner_email, source_code, library, version, library_loads)
		VALUES ($1, 'sam@example.com', $2, $3, $4, $5::text[]) RETURNING id::text`, name, source, library, version, loads).Scan(&id))
	return id
}

func (w *world) version(id string, number int, source, params, summary, author, at string) {
	w.t.Helper()
	_, err := w.db.Exec(`INSERT INTO script_versions (script_id, version, source_code, params, change_summary, author, created_at)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7::timestamptz)`, id, number, source, params, summary, author, at)
	require.NoError(w.t, err)
}

func (w *world) do(method, path, body string, want int, into any) string {
	w.t.Helper()
	var in io.Reader = http.NoBody
	if body != "" {
		in = strings.NewReader(body)
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/portal/scripts/"+path, in))
	require.Equal(w.t, want, rec.Code, rec.Body.String())
	if into != nil {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), into))
	}
	return rec.Body.String()
}

func TestVersions_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.script("report", "c\n", false, 7, "{}")
	other := w.script("clean-up", "", false, 1, "{}")
	w.version(id, 1, "a\nb\n", `[]`, "", "jane@example.com", "2026-12-01T12:00:00Z")
	w.version(id, 2, "a\nB\nc\n", `[{"name":"region","type":"string","required":true,"label":"Region"}]`, "The report has 7 columns.", "sam@example.com", "2026-12-02T12:00:00Z")
	w.version(id, 7, "a\nB\nc\n", `[{"name":"region","type":"string","required":false,"label":"Region"},{"name":"week","type":"string","required":true}]`, "", "jane@example.com", "2026-12-15T03:00:00Z")
	_, err := w.db.Exec(`UPDATE script_versions SET saved_by_script = $2::uuid, change_id = 'c1', change_scripts = 3 WHERE script_id = $1::uuid AND version = 2`, id, other)
	require.NoError(t, err)
	w.version(other, 1, "", `[]`, "", "sam@example.com", "2026-12-02T12:00:00Z")
	_, err = w.db.Exec(`UPDATE script_versions SET change_id = 'c1', change_scripts = 3 WHERE script_id = $1::uuid`, other)
	require.NoError(t, err)

	var got List
	raw := w.do("GET", id+"/versions/list", "", 200, &got)
	require.Len(t, got.Items, 3)
	assert.NotContains(t, raw, `"source"`)
	newest, second, first := got.Items[0], got.Items[1], got.Items[2]
	assert.True(t, newest.RunsNow)
	assert.Equal(t, 2, newest.Previous)
	assert.Equal(t, []string{"form"}, newest.Changed)
	assert.Equal(t, FormChanges{New: []string{"week"}, Changed: []string{"Region"}}, newest.Form)
	assert.Equal(t, [2]int{2, 1}, [2]int{second.LinesAdded, second.LinesRemoved})
	assert.Equal(t, []string{"code", "form"}, second.Changed)
	assert.Equal(t, "clean-up", second.ByAutomation.Name)
	require.NotNil(t, second.SavedTogether)
	assert.Len(t, second.SavedTogether.Scripts, 1)
	assert.Equal(t, 1, second.SavedTogether.Others)
	assert.Zero(t, first.Previous)
	assert.Empty(t, first.Changed)

	for query, want := range map[string][]int{
		"q=columns": {2}, "q=7": {7, 2}, "q=version+2": {2}, "q=clean": {2}, "q=jane": {7, 1},
		"q=Dec+14&tz=America/New_York": {7}, "q=Dec+15": {7}, "q=nothing": {}, "per_page=1&page=2": {2},
	} {
		w.do("GET", id+"/versions/list?"+query, "", 200, &got)
		numbers := []int{}
		for _, v := range got.Items {
			numbers = append(numbers, v.Version)
		}
		assert.Equal(t, want, numbers, query)
	}
	w.do("GET", id+"/versions/list?f.x=1", "", 400, nil)

	var one Detail
	w.do("GET", id+"/versions/2", "", 200, &one)
	assert.Equal(t, "a\nB\nc\n", one.Source)
	assert.Equal(t, 1, one.With.Version)
	assert.Equal(t, [2]int{1, 7}, [2]int{one.Previous, one.Next})
	w.do("GET", id+"/versions/7?with=1", "", 200, &one)
	assert.Len(t, one.Between, 2)
	assert.Equal(t, 2, one.Previous)
	var alone Detail
	w.do("GET", id+"/versions/7?with=0", "", 200, &alone)
	assert.Nil(t, alone.With)
	w.do("GET", id+"/versions/3", "", 404, nil)
	w.do("GET", id+"/versions/x", "", 404, nil)
	w.do("GET", id+"/versions/7?with=5", "", 400, nil)

	w.do("POST", id+"/versions/1/restore", `{"user_agreed":true}`, 200, nil)
	assert.Equal(t, &Save{Source: "a\nb\n", Params: w.saved.Params, Summary: "It is version 1 again.", Agreed: true}, w.saved)
	assert.NotNil(t, w.saved.Params)
	w.do("POST", id+"/versions/1/restore", "", 200, nil)
	assert.Empty(t, w.saved.Summary)
	w.do("POST", id+"/versions/7/restore", "", 400, nil)
	w.do("POST", id+"/versions/5/restore", "", 404, nil)
	w.do("POST", id+"/versions/1/restore", "{", 400, nil)

	w.in = false
	w.do("GET", id+"/versions/list", "", 401, nil)
	w.in = true
	w.do("GET", "3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55/versions/list", "", 404, nil)
}

// Which version runs where, and the roles of its runs for those who may know.
func TestVersions_WhereEachRuns_RealDB(t *testing.T) {
	w := newWorld(t)
	exec := func(stmt string, args ...any) {
		_, err := w.db.ExecContext(t.Context(), stmt, args...)
		require.NoError(t, err, stmt)
	}
	id := w.script("report", "c\n", false, 4, "{}")
	for n := 1; n <= 4; n++ {
		w.version(id, n, "c\n", `[]`, "", "jane@example.com", "2026-12-01T12:00:00Z")
	}
	exec(`UPDATE script_versions SET author_roles = '{analyst,finance}' WHERE script_id = $1::uuid AND version = 4`, id)
	type where struct {
		now  []int
		envs map[int][]string
	}
	read := func() where {
		var got List
		w.do("GET", id+"/versions/list", "", 200, &got)
		out := where{envs: map[int][]string{}}
		for _, v := range got.Items {
			if v.RunsNow {
				out.now = append(out.now, v.Version)
			}
			if len(v.Environments) > 0 {
				out.envs[v.Version] = v.Environments
			}
			var one Detail
			w.do("GET", id+"/versions/"+strconv.Itoa(v.Version), "", 200, &one)
			assert.Equal(t, []any{v.RunsNow, v.Environments, v.Roles}, []any{one.RunsNow, one.Environments, one.Roles})
		}
		return out
	}
	assert.Equal(t, where{[]int{4}, map[int][]string{}}, read(), "every save runs at once")

	exec(`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app1', 'store', 'sam@example.com', 'sam@example.com')`)
	exec(`INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app1', 'script', $1, 'sam@example.com')`, id)
	for n := 1; n <= 2; n++ {
		exec(`INSERT INTO application_releases (application_id, number, action, created_by) VALUES ('app1', $1, 'release', 'sam@example.com')`, n)
		exec(`INSERT INTO application_release_pins (application_id, number, kind, part_id, version) VALUES ('app1', $1, 'script', $2, $1 + 1)`, n, id)
	}
	exec(`INSERT INTO application_environments (application_id, name, position, release) VALUES ('app1', 'prod', 0, 1)`)
	exec(`UPDATE scripts SET released_version = 2 WHERE id = $1::uuid`, id)
	assert.Equal(t, where{[]int{2}, map[int][]string{}}, read(), "the only environment runs the released version")
	exec(`UPDATE application_environments SET position = 2 WHERE name = 'prod'`)
	exec(`INSERT INTO application_environments (application_id, name, position, release) VALUES ('app1', 'dev', 0, 2), ('app1', 'test', 1, 2)`)
	assert.Equal(t, where{[]int{2}, map[int][]string{3: {"dev", "test"}, 2: {"prod"}}}, read())
	exec(`UPDATE application_environments SET release = 0 WHERE name = 'prod'`)
	assert.Equal(t, where{nil, map[int][]string{3: {"dev", "test"}}}, read(), "the last environment holds no release")

	for who, want := range map[Caller][]string{
		{Email: "sam@example.com"}: {"analyst", "finance"}, {Email: "jane@example.com"}: nil, {}: nil, {Email: "root@example.com", Admin: true}: {"analyst", "finance"},
	} {
		w.who = who
		var got List
		raw := w.do("GET", id+"/versions/list", "", 200, &got)
		assert.Equal(t, want, got.Items[0].Roles, "%+v", who)
		assert.Equal(t, want != nil, strings.Contains(raw, "finance"), "%+v", who)
	}
}

func TestLibraries_RealDB(t *testing.T) {
	w := newWorld(t)
	lib := w.script("dates", dates12, true, 12, "{}")
	w.version(lib, 11, dates11, `[]`, "Weeks.", "sam@example.com", "2026-12-01T12:00:00Z")
	w.version(lib, 12, dates12, `[]`, "Holidays for 2027.", "sam@example.com", "2026-12-02T12:00:00Z")
	id := w.script("report", report, false, 4, "{dates@11,acme/batching@1}")
	w.script("newer", "", false, 1, "{dates@12}")
	w.script("shared", "", true, 1, "{dates@11}")

	var got Libraries
	w.do("GET", id+"/libraries", "", 200, &got)
	require.Len(t, got.Libraries, 2)
	own, vendor := got.Libraries[0], got.Libraries[1]
	assert.Equal(t, [3]int{11, 12, 1}, [3]int{own.Version, own.Newest, own.Line})
	assert.Equal(t, []string{"is_holiday", "week_of"}, own.Functions)
	require.Len(t, own.Newer, 1)
	assert.Equal(t, "Holidays for 2027.", own.Newer[0].ChangeSummary)
	assert.Equal(t, "Acme", vendor.Vendor)
	assert.Len(t, vendor.Newer, 1)

	var diff Changes
	w.do("GET", id+"/libraries/changes?name=dates&to=12", "", 200, &diff)
	assert.Equal(t, []Function{{Name: "is_holiday", Change: "changed", Used: true}, {Name: "working_days", Change: "new"}, {Name: "old_way", Change: "gone"}}, diff.Functions)
	assert.True(t, diff.Fits)
	w.do("GET", id+"/libraries/changes?name=dates&to=9", "", 400, nil)
	w.do("GET", id+"/libraries/changes?name=nope&to=9", "", 400, nil)

	w.do("POST", id+"/libraries/use", `{"name":"dates","version":12,"user_agreed":true}`, 200, nil)
	assert.Equal(t, strings.Replace(report, "lib:dates@11", "lib:dates@12", 1), w.saved.Source)
	assert.Nil(t, w.saved.Params)
	assert.Equal(t, "It uses version 12 of “dates”.", w.saved.Summary)
	w.do("POST", id+"/libraries/use", `{"name":"dates","version":11}`, 400, nil)
	_, err := w.db.Exec(`UPDATE scripts SET source_code = replace(source_code, '"week_of"', '"old_way"') WHERE id = $1`, id)
	require.NoError(t, err)
	assert.Contains(t, w.do("POST", id+"/libraries/use", `{"name":"dates","version":12}`, 400, nil), "no longer has old_way")
	w.do("POST", id+"/libraries/use", `{"name":"acme/batching","version":2}`, 200, nil)

	w.seen = false
	assert.NotContains(t, w.do("GET", id+"/libraries", "", 200, &got), "Faster.", "a vendor's news are for those who see its catalog")
	w.do("POST", id+"/libraries/use", `{"name":"acme/batching","version":2}`, 400, nil)
	w.do("GET", id+"/libraries/changes?name=acme/batching&to=2", "", 400, nil)

	var users Users
	w.do("GET", lib+"/used-by/list", "", 200, &users)
	require.Len(t, users.Items, 3)
	assert.True(t, users.Items[0].Older)
	assert.Equal(t, 1, users.Libraries)
	assert.Equal(t, `load("lib:dates@12", "is_holiday", "week_of", "working_days")`, users.Line)
	assert.Equal(t, 2, users.Filters["show"][0].Count)
	w.do("GET", lib+"/used-by/list?f.show=older&q=shared&sort=-owner", "", 200, &users)
	assert.Equal(t, 1, users.Total)
	w.do("GET", id+"/used-by/list", "", 200, &users)
	assert.Empty(t, users.Line)
	assert.Zero(t, users.Total)
	w.do("GET", lib+"/used-by/list?f.show=x", "", 400, nil)
}
