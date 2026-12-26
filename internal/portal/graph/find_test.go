package graph

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
)

func lists() http.Handler {
	mux := http.NewServeMux()
	say := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	}
	say("/api/v1/portal/knowledge-pages/list", `{"items":[{"id":"p1","title":"How we count a sale"}]}`)
	say("/api/v1/portal/catalog/definitions/list", `{"items":[{"reference":"mcp:glossary_term:sale","kind":"glossary_term","name":"Sale"}]}`)
	say("/api/v1/portal/catalog/tables/list", `{"items":[{"reference":"mcp:dataset:x","name":"sales","connection":"warehouse","path":"hive.sales"}]}`)
	say("/api/v1/resources", `{"resources":[{"id":"r1","display_name":"Sales rules.pdf"}]}`)
	say("/api/v1/portal/prompts/list", `{"items":[{"id":"q1","name":"sales","display_name":"Sales by store"}]}`)
	mux.HandleFunc("/api/v1/portal/scripts/list", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	return mux
}

func get(t *testing.T, query string, signedIn bool) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Mount(Config{Store: &Store{}, Lists: lists()})(mux, access.New(access.Config{}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, base+"/find?"+query, http.NoBody)
	if signedIn {
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "ann"}))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestFindLooksInEveryListTheCallerReaches(t *testing.T) {
	w := get(t, "q=sale", true)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"items":[
		{"ref":"mcp:knowledge_page:p1","kind":"knowledge_page","name":"How we count a sale"},
		{"ref":"mcp:glossary_term:sale","kind":"glossary_term","name":"Sale"},
		{"ref":"mcp:dataset:x","kind":"dataset","name":"sales","where":"warehouse, hive.sales"},
		{"ref":"mcp:resource:r1","kind":"resource","name":"Sales rules.pdf"},
		{"ref":"mcp:prompt:q1","kind":"prompt","name":"Sales by store"}]}`, w.Body.String())
	assert.JSONEq(t, `{"items":[{"ref":"mcp:glossary_term:sale","kind":"glossary_term","name":"Sale"}]}`, get(t, "q=sale&kind=glossary_term", true).Body.String())
}

func TestFindRefuses(t *testing.T) {
	assert.Equal(t, http.StatusUnauthorized, get(t, "q=sale", false).Code)
	assert.Equal(t, http.StatusBadRequest, get(t, "q=+", true).Code)
	assert.Equal(t, http.StatusBadRequest, get(t, "q="+strings.Repeat("a", 201), true).Code)
}

func TestNamedByLeavesOutWhatTheCallerCannotOpen(t *testing.T) {
	var calls atomic.Int32
	routes := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"refs":[{"urn":"mcp:asset:a","type":"asset","label":"A","exists":true,"accessible":true},
			{"urn":"mcp:asset:b","type":"asset","label":"mcp:asset:b","exists":true,"accessible":false},
			{"urn":"mcp:script:c","type":"script","label":"mcp:script:c","exists":false,"accessible":true}]}`))
	})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	got, err := NamedBy(routes)(r, make([]string, resolvedAtOnce+1))
	require.NoError(t, err)
	assert.EqualValues(t, 2, calls.Load())
	assert.Equal(t, map[string]Node{"mcp:asset:a": {Kind: "asset", Name: "A"}, "mcp:script:c": {Kind: "script", State: Deleted}}, got, "a reference is no name")
	_, err = NamedBy(http.NotFoundHandler())(r, []string{"x"})
	assert.Error(t, err, "a network with names missing is not the network")
}
