//go:build integration

package codeversions

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
)

// vendor is a vendor's library that answers as each test sets it.
type vendor struct {
	library VendorLibrary
	source  string
	err     error
	// noSource is what reading the code answers.
	noSource error
}

func (v *vendor) Versions(context.Context, string) (VendorLibrary, error) { return v.library, v.err }

func (v *vendor) Source(context.Context, string, int) (string, error) { return v.source, v.noSource }

// serve is the world's routes with the vendors v, nil for none.
func (w *world) serve(v Vendors) {
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		DB: w.db, Caller: func(*http.Request) *Caller { return &w.who }, Environments: appstore.New(w.db), Vendors: v,
		Save: func(_ http.ResponseWriter, _ *http.Request, s Save) { w.saved = &s },
	})
	w.mux = mux
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(query, args...)
	require.NoError(w.t, err, query)
}

const couldNotLoad = `"detail":"This part could not be loaded. Try again."`

// Something that cannot be read is said to be so, without a word of the
// database, and nothing is saved on what is left.
func TestWhatCannotBeRead_RealDB(t *testing.T) {
	w := newWorld(t)
	lib := w.script("dates", dates12, true, 12, "{}")
	id := w.script("report", report, false, 2, "{dates@11,acme/batching@1}")
	w.version(id, 1, "a\n", `[]`, "", "sam@example.com", "2026-12-01T12:00:00Z")
	w.version(id, 2, "b\n", `[]`, "", "sam@example.com", "2026-12-02T12:00:00Z")
	fails := func(asks [][3]string) {
		t.Helper()
		for _, ask := range asks {
			raw := w.do(ask[0], ask[1], ask[2], 500, nil)
			assert.Contains(t, raw, couldNotLoad, ask[1])
			assert.NotContains(t, raw, "pq:", ask[1])
			assert.NotContains(t, raw, "script_versions", ask[1])
		}
		assert.Nil(t, w.saved)
	}

	w.serve(&vendor{err: errors.New("pq: the catalog is away")})
	w.exec(`UPDATE scripts SET source_code = 'load("lib:acme/batching@1", "batch")' WHERE id = $1::uuid`, id)
	fails([][3]string{{"GET", id + "/libraries", ""}, {"POST", id + "/libraries/use", `{"name":"acme/batching","version":2}`}})
	w.serve(&vendor{library: VendorLibrary{Seen: true}, noSource: errors.New("pq: the catalog is away")})
	fails([][3]string{{"GET", id + "/libraries/changes?name=acme/batching&to=2", ""}})
	w.exec(`UPDATE scripts SET source_code = $2 WHERE id = $1::uuid`, id, report)

	w.exec(`ALTER TABLE application_environments RENAME TO elsewhere`)
	fails([][3]string{{"GET", id + "/versions/list", ""}, {"GET", id + "/versions/2", ""}})
	w.exec(`ALTER TABLE script_versions RENAME TO script_versions_gone`)
	fails([][3]string{
		{"GET", id + "/versions/list", ""},
		{"GET", id + "/versions/2", ""},
		{"POST", id + "/versions/1/restore", ""},
		{"GET", id + "/libraries", ""},
		{"GET", id + "/libraries/changes?name=dates&to=12", ""},
	})
	w.exec(`ALTER TABLE scripts RENAME COLUMN library_loads TO loads`)
	fails([][3]string{{"GET", lib + "/used-by/list", ""}})
	w.exec(`ALTER TABLE scripts RENAME TO scripts_gone`)
	fails([][3]string{{"GET", id + "/libraries", ""}})
}

// What an automation loads says why a library has no news: it is no longer
// there, nobody trusts its vendor, or the reader does not see its catalog.
func TestLibraries_SayWhatIsWrong_RealDB(t *testing.T) {
	w := newWorld(t)
	id := w.script("report", "load(\"lib:gone@3\", \"a\")\nload(\"resource:rates.csv\", \"rows\")\nload(\"lib:acme/batching@2\", \"batch\")\n\ndef main():\n    return 1\n", false, 1, "{}")
	problems := func() map[string]string {
		var got Libraries
		w.do("GET", id+"/libraries", "", 200, &got)
		out := map[string]string{}
		for _, l := range got.Libraries {
			out[l.Name] = l.Problem
			assert.Empty(t, l.Newer, l.Name)
			assert.NotNil(t, l.Newer, l.Name)
		}
		return out
	}
	for name, tc := range map[string]struct {
		vendors Vendors
		want    string
	}{
		"no vendors here":         {nil, "hidden"},
		"the catalog is not seen": {&vendor{library: VendorLibrary{Trusted: true}}, "hidden"},
		"no trust, not seen":      {&vendor{}, "not_trusted"},
		"no trust, seen":          {&vendor{library: VendorLibrary{Seen: true, Versions: []VendorVersion{{Version: 2}, {Version: 1}}}}, "not_trusted"},
		"nothing is wrong":        {&vendor{library: VendorLibrary{Seen: true, Trusted: true, Versions: []VendorVersion{{Version: 2}}}}, ""},
	} {
		w.serve(tc.vendors)
		assert.Equal(t, map[string]string{"gone": "missing", "acme/batching": tc.want}, problems(), name)
	}

	// A version that the vendor does not have, and no vendors at all, are the
	// same answer: there is no such version.
	const none = "The library has no such version."
	for _, v := range []Vendors{nil, &vendor{library: VendorLibrary{Seen: true}, noSource: scriptlib.ErrNotFound}} {
		w.serve(v)
		assert.Contains(t, w.do("GET", id+"/libraries/changes?name=acme/batching&to=9", "", 400, nil), none)
	}

	// Code that does not parse loads nothing, and takes nothing.
	w.exec(`UPDATE scripts SET source_code = 'load("lib:gone@3", ' WHERE id = $1::uuid`, id)
	assert.Empty(t, problems())
	assert.Contains(t, w.do("POST", id+"/libraries/use", `{"name":"gone","version":4}`, 400, nil), "does not use this library")
	w.do("POST", id+"/libraries/use", `{"name":`, 400, nil)
	assert.Nil(t, w.saved)
}

// Code may load two versions of a library. Taking a third changes both lines,
// and one that lacks what either line takes is refused.
func TestTake_CodeThatLoadsTwoVersions_RealDB(t *testing.T) {
	w := newWorld(t)
	lib := w.script("dates", dates12, true, 13, "{}")
	w.version(lib, 11, dates11, `[]`, "", "sam@example.com", "2026-12-01T12:00:00Z")
	w.version(lib, 12, dates12, `[]`, "", "sam@example.com", "2026-12-02T12:00:00Z")
	w.version(lib, 13, "def is_holiday(day):\n    return False\n", `[]`, "", "sam@example.com", "2026-12-03T12:00:00Z")
	id := w.script("report", "", false, 1, "{}")
	code := func(source string) { w.exec(`UPDATE scripts SET source_code = $2 WHERE id = $1::uuid`, id, source) }
	take := func(version, want int) string {
		w.saved = nil
		return w.do("POST", id+"/libraries/use", `{"name":"dates","version":`+strconv.Itoa(version)+`}`, want, nil)
	}

	code("load(\"lib:dates@12\", \"week_of\")\nload(\"lib:dates@11\", \"is_holiday\")\n")
	take(12, 200)
	assert.Equal(t, "load(\"lib:dates@12\", \"week_of\")\nload(\"lib:dates@12\", \"is_holiday\")\n", w.saved.Source, "the second line is behind")
	assert.Contains(t, take(13, 400), "no longer has week_of")
	assert.Nil(t, w.saved)
	code("load(\"lib:dates@11\", \"is_holiday\")\nload(\"lib:dates@12\", \"working_days\")\n")
	assert.Contains(t, take(13, 400), "no longer has working_days", "a function that only the newer line takes")

	// Both on one line: each keeps its own place.
	code("load(\"lib:dates@11\", \"is_holiday\"); load(\"lib:dates@1\", w = \"is_holiday\")\n")
	w.version(lib, 1, dates11, `[]`, "", "sam@example.com", "2026-11-01T12:00:00Z")
	take(12, 200)
	assert.Equal(t, "load(\"lib:dates@12\", \"is_holiday\"); load(\"lib:dates@12\", w = \"is_holiday\")\n", w.saved.Source)

	// A value is missed like a function.
	code("load(\"lib:dates@11\", \"FREE\")\n")
	take(12, 200)
	var diff Changes
	w.do("GET", id+"/libraries/changes?name=dates&to=13", "", 200, &diff)
	assert.False(t, diff.Fits)
	assert.Contains(t, diff.Functions, Function{Name: "FREE", Change: "gone", Used: true})
	assert.Contains(t, take(13, 400), "no longer has FREE")
}

// A library's version says which functions it changed, a form that was never
// set is an empty one, and a search takes any characters.
func TestVersions_OfALibrary_RealDB(t *testing.T) {
	w := newWorld(t)
	lib := w.script("dates", dates12, true, 12, "{}")
	w.version(lib, 11, dates11, `null`, "Has +5 holidays (50%).", "sam@example.com", "2026-12-01T12:00:00Z")
	w.version(lib, 12, dates12, `[]`, "Holidays for 2027.", "sam@example.com", "2026-12-02T12:00:00Z")

	var one Detail
	w.do("GET", lib+"/versions/12", "", 200, &one)
	assert.Equal(t, []Function{{Name: "is_holiday", Change: "changed"}, {Name: "working_days", Change: "new"}, {Name: "old_way", Change: "gone"}}, one.Functions)
	assert.True(t, one.RunsNow, "the newest of a library is the one to load")
	assert.Nil(t, one.Roles, "a library runs with the roles of whoever loads it")
	assert.Contains(t, w.do("GET", lib+"/versions/11", "", 200, nil), `"params":[]`)
	w.do("POST", lib+"/versions/11/restore", "", 200, nil)
	assert.NotNil(t, w.saved.Params, "the form is emptied and not left as it is")
	assert.Empty(t, w.saved.Params)

	for query, want := range map[string]int{"%2B5": 1, "50%25": 1, "%25": 1, "(": 1, "-5": 0, "_": 0, "5": 1} {
		var got List
		w.do("GET", lib+"/versions/list?q="+query, "", 200, &got)
		assert.Equal(t, want, got.Total, query)
	}
}
