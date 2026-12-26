//go:build integration

package listviews

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestAPersonKeepsTheirOwnViews_RealDB(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, testdb.New(t), func(h http.Handler) http.Handler { return h }, func(r *http.Request) string { return r.Header.Get("X-Who") })
	ask := func(who, method, target, body string) (int, string) {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-Who", who)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const look = `{"q": "sales", "filters": {"tag": ["a"]}}`
	code, body := ask("Dana@example.com", http.MethodPost, path, `{"list":"assets","name":" Drafts ","look":`+look+`}`)
	require.Equal(t, http.StatusCreated, code, body)
	var made View
	require.NoError(t, json.Unmarshal([]byte(body), &made))
	assert.Equal(t, "Drafts", made.Name)

	views := func(who, list string) []View {
		code, body := ask(who, http.MethodGet, path+"?list="+list, "")
		require.Equal(t, http.StatusOK, code)
		var v Views
		require.NoError(t, json.Unmarshal([]byte(body), &v))
		return v.Views
	}
	got := views("dana@example.com", "assets")
	require.Len(t, got, 1)
	assert.JSONEq(t, look, string(got[0].Look))
	assert.Empty(t, views("dana@example.com", "prompts"))
	for _, list := range []string{"catalog-data_product", "catalog-glossary_term", "all-calls"} { // as the portal names them
		assert.Empty(t, views("dana@example.com", list))
	}
	assert.Empty(t, views("sam@example.com", "assets"), "a view is its owner's alone")

	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		code, _ = ask("sam@example.com", method, path+"/"+made.ID, `{"name":"Mine now"}`)
		assert.Equal(t, http.StatusNotFound, code)
	}
	code, body = ask("dana@example.com", http.MethodPost, path, `{"list":"assets","name":"drafts","look":{}}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "already have a view by that name")

	code, body = ask("dana@example.com", http.MethodPatch, path+"/"+made.ID, `{"name":"Old drafts"}`)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Old drafts")
	assert.Contains(t, body, "sales", "a new name keeps the look")

	for _, bad := range []string{
		`{"list":"assets","look":{}}`, `{"list":"No Such","name":"x","look":{}}`, `{"list":"assets","name":"x","look":[1]}`, `{"list":"assets","name":"x","look":null}`,
		`{"list":"assets","name":"` + strings.Repeat("é", maxName+1) + `","look":{}}`, `{`,
	} {
		code, _ = ask("dana@example.com", http.MethodPost, path, bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
	for i := range maxViews {
		code, _ = ask("dana@example.com", http.MethodPost, path, fmt.Sprintf(`{"list":"assets","name":"v%d","look":{}}`, i))
	}
	assert.Equal(t, http.StatusConflict, code, "there is an end to it")

	code, _ = ask("dana@example.com", http.MethodDelete, path+"/"+made.ID, "")
	assert.Equal(t, http.StatusOK, code)
	code, _ = ask("", http.MethodGet, path+"?list=assets", "")
	assert.Equal(t, http.StatusUnauthorized, code)
}
