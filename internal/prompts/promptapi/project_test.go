package promptapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
)

// Adding prompts to a project is the project's to allow, for each of them.
func TestPromptsGoToAProjectThroughItsOwnRoute(t *testing.T) {
	var (
		sent []string
		mu   sync.Mutex
	)
	routes := http.NewServeMux()
	routes.HandleFunc("POST /api/v1/portal/projects/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, r.PathValue("id")+" "+strings.TrimSpace(string(body)))
		if strings.Contains(string(body), "closed") {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"detail":"You cannot change this project."}`)
		}
	})
	a := &API{Routes: routes, Caller: func(*http.Request) (promptedit.Actor, bool) { return promptedit.Actor{Email: "sam@example.com"}, true }}
	mux := http.NewServeMux()
	a.Mount(mux, func(h http.Handler) http.Handler { return h }, nil)
	bulk := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, portal+"/bulk", strings.NewReader(body)))
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
		return w.Code, out
	}
	code, out := bulk(`{"action":"project","ids":["one","closed"],"args":{"project_id":"p/1"}}`)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, []any{"one"}, out["applied"])
	assert.Equal(t, []any{map[string]any{"id": "closed", "reason": "You cannot change this project."}}, out["skipped"])
	assert.ElementsMatch(t, []string{`p/1 {"item":"one","kind":"prompt"}`, `p/1 {"item":"closed","kind":"prompt"}`}, sent)
	for _, body := range []string{`{"action":"project","ids":["one"]}`, `{"action":"project","ids":[],"args":{"project_id":"p1"}}`} {
		code, _ = bulk(body)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}
	assert.Len(t, sent, 2)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, admin+"/list", http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code, "without the administration its routes are not there")
}
