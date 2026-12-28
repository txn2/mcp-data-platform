//go:build integration

package homelayout

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestAPersonArrangesTheirOwnHome_RealDB(t *testing.T) {
	db := testdb.New(t)
	mux := http.NewServeMux()
	Mount(mux, db, func(h http.Handler) http.Handler { return h }, func(r *http.Request) string { return r.Header.Get("X-Who") })
	ask := func(who, method, target, body string) (int, Arrangement, string) {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-Who", who)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var a Arrangement
		if w.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &a))
		}
		return w.Code, a, w.Body.String()
	}
	put := func(who string, version int64, widgets string) (int, Arrangement, string) {
		return ask(who, http.MethodPut, path, fmt.Sprintf(`{"version":%d,"widgets":%s}`, version, widgets))
	}
	rows := func() (n int) {
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM home_arrangements`).Scan(&n))
		return n
	}

	// Nothing of their own: the default, which is not stored.
	code, a, body := ask("dana@example.com", http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, code)
	assert.Zero(t, a.Version)
	assert.JSONEq(t, `{"version":0,"widgets":[]}`, body)

	const mine = `[{"kind":"projects","column":0,"width":4,"settings":{"sort":"late","n":5}},{"kind":"projects","column":4,"width":2}]`
	code, a, body = put("Dana@Example.com", 0, mine)
	require.Equal(t, http.StatusOK, code, body)
	first := a.Version
	assert.Positive(t, first)
	_, a, _ = ask("dana@example.com", http.MethodGet, path, "")
	require.Len(t, a.Widgets, 2)
	assert.Equal(t, map[string]json.RawMessage{"sort": json.RawMessage(`"late"`)}, a.Widgets[0].Settings, "a default is not kept")
	assert.Equal(t, first, a.Version)

	// Another person has the default, and cannot touch this one's.
	_, a, _ = ask("sam@example.com", http.MethodGet, path, "")
	assert.Zero(t, a.Version)
	assert.Empty(t, a.Widgets)
	code, _, _ = put("sam@example.com", first, `[]`)
	assert.Equal(t, http.StatusConflict, code)
	code, _, _ = ask("sam@example.com", http.MethodDelete, fmt.Sprintf("%s?version=%d", path, first), "")
	assert.Equal(t, http.StatusOK, code, "Sam has nothing to delete")
	assert.Equal(t, 1, rows())

	// The older window is refused and overwrites nothing.
	code, a, _ = put("dana@example.com", first, `[{"kind":"work","column":0,"width":6}]`)
	require.Equal(t, http.StatusOK, code)
	second := a.Version
	for _, old := range []int64{0, first} {
		code, _, body = put("dana@example.com", old, `[]`)
		assert.Equal(t, http.StatusConflict, code)
		assert.Contains(t, body, "another window")
	}
	code, _, _ = ask("dana@example.com", http.MethodDelete, fmt.Sprintf("%s?version=%d", path, first), "")
	assert.Equal(t, http.StatusConflict, code)
	_, a, _ = ask("dana@example.com", http.MethodGet, path, "")
	require.Len(t, a.Widgets, 1)
	assert.Equal(t, "work", a.Widgets[0].Kind)

	// A reset leaves no row, and a version is never used again.
	code, _, _ = ask("dana@example.com", http.MethodDelete, fmt.Sprintf("%s?version=%d", path, second), "")
	require.Equal(t, http.StatusOK, code)
	assert.Zero(t, rows())
	code, _, _ = put("dana@example.com", second, `[]`)
	assert.Equal(t, http.StatusConflict, code)
	code, a, _ = put("dana@example.com", 0, `[]`)
	require.Equal(t, http.StatusOK, code, "a Home without widgets is one")
	assert.Greater(t, a.Version, second)

	// What a newer release stored stays out, and the rest is read.
	_, err := db.Exec(`UPDATE home_arrangements SET widgets = '[{"kind":"chat","column":0,"width":2},{"kind":"work","column":"left"},{"kind":"work","column":0,"width":2,"settings":{"color":"red","n":8}}]'`)
	require.NoError(t, err)
	_, a, _ = ask("dana@example.com", http.MethodGet, path, "")
	require.Len(t, a.Widgets, 1)
	assert.Equal(t, map[string]json.RawMessage{"n": json.RawMessage(`8`)}, a.Widgets[0].Settings)

	many := strings.TrimSuffix(strings.Repeat(`{"kind":"work","column":0,"width":2},`, maxWidgets+1), ",")
	for _, bad := range []string{`null`, `[{"kind":"weather","column":0,"width":2}]`, `[` + many + `]`, `[{"kind":"work","column":0,"width":2,"settings":{"project":"` + strings.Repeat("a", maxBody) + `"}}]`} {
		code, _, _ = put("dana@example.com", a.Version, bad)
		assert.Equal(t, http.StatusBadRequest, code)
	}
	code, _, _ = ask("dana@example.com", http.MethodDelete, path, "")
	assert.Equal(t, http.StatusBadRequest, code)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		code, _, _ = ask("", method, path, `{}`)
		assert.Equal(t, http.StatusUnauthorized, code)
	}
}

// Two windows that save at once: one of them is kept, and the other is told.
func TestTwoWindowsSaveAtOnce_RealDB(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, testdb.New(t), func(h http.Handler) http.Handler { return h }, func(*http.Request) string { return "dana@example.com" })
	codes := make([]int, 8)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodPut, path, strings.NewReader(`{"version":0,"widgets":[]}`)))
			codes[i] = w.Code
		})
	}
	wg.Wait()
	kept := 0
	for _, code := range codes {
		if code == http.StatusOK {
			kept++
		} else {
			assert.Equal(t, http.StatusConflict, code)
		}
	}
	assert.Equal(t, 1, kept)
}
