package autoact

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestRoutes(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
		mu.Unlock()
		if strings.Contains(r.URL.Path, "hidden") {
			httpjson.WriteError(w, http.StatusNotFound, "script not found")
		}
	})
	saved := &script.Script{}
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		Routes: routes,
		Edit: func(_ http.ResponseWriter, _ *http.Request, mutate func(*script.Script)) (*script.Script, bool) {
			mutate(saved)
			return saved, true
		},
	})
	ask := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal"+path, strings.NewReader(body)))
		return rec
	}

	require.Equal(t, http.StatusOK, ask("/scripts/a/enable", "").Code)
	assert.True(t, saved.Enabled)
	assert.Contains(t, ask("/scripts/a/disable", "").Body.String(), "The automation is turned off.")
	assert.False(t, saved.Enabled)

	got := ask("/scripts/bulk", `{"action":"disable","ids":["a","hidden"]}`)
	assert.JSONEq(t, `{"action":"disable","requested":2,"applied":["a"],"skipped":[{"id":"hidden","reason":"not found or no access"}]}`, got.Body.String())
	ask("/scripts/bulk", `{"action":"delete","ids":["a/b"]}`)
	ask("/scripts/bulk", `{"action":"add_to_project","ids":["a"],"args":{"project":"p 1"}}`)
	ask("/scripts/bulk", `{"action":"remove_from_project","ids":["a"],"args":{"project":"p1"}}`)
	ask("/scripts/runs/bulk", `{"action":"looked","ids":["dpx_1"],"args":{"note":"why"}}`)
	ask("/handlers/bulk", `{"action":"enable","ids":["h"]}`)
	assert.ElementsMatch(t, []string{
		"POST /api/v1/portal/scripts/a/disable ", "POST /api/v1/portal/scripts/hidden/disable ", "DELETE /api/v1/portal/scripts/a/b ",
		`POST /api/v1/portal/projects/p 1/links {"item":"a","kind":"automation"}`, `DELETE /api/v1/portal/projects/p1/links {"item":"a","kind":"automation"}`,
		`PUT /api/v1/portal/scripts/runs/dpx_1/looked {"note":"why"}`, "POST /api/v1/portal/handlers/h/enable ",
	}, asked)

	for _, args := range []string{"", `,"args":{}`, `,"args":[]`} {
		assert.Equal(t, http.StatusBadRequest, ask("/scripts/bulk", `{"action":"add_to_project","ids":["a"]`+args+`}`).Code)
	}
}
