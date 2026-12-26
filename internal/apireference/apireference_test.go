package apireference

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apidocs"
)

// routes are mounted once, as in the server: reading the document takes seconds
// with the race detector, and each request read it again.
var routes = sync.OnceValue(func() http.Handler {
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, apidocs.SwaggerJSON)
	return mux
})

func served(t *testing.T, target string, into any) int {
	t.Helper()
	rec := httptest.NewRecorder()
	routes().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/api-reference/"+target, http.NoBody))
	if into != nil {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	return rec.Code
}

// TestEveryOperation reads the document this server is built with: each name
// is there once and opens its operation, and what needs no sign-in is only
// what a link or a sign-in service opens.
func TestEveryOperation(t *testing.T) {
	ref, err := Read(apidocs.SwaggerJSON())
	require.NoError(t, err)
	require.NotEmpty(t, ref.ops)
	names := map[string]string{}
	for _, o := range ref.ops {
		assert.Empty(t, names[o.Name], "%s %s has the name of %s", o.Method, o.Path, names[o.Name])
		names[o.Name] = o.Method + " " + o.Path
		assert.Equal(t, o.Name, url.PathEscape(o.Name), "a name stands in a link as it is")
		assert.NotEmpty(t, o.Topic, o.Name)
		if o.For == AnyoneWithLink {
			assert.True(t, o.Callback || o.pattern.NumSubexp() == 0 && o.Path != "" && containsToken(o.Path), "%s says no way to sign in", o.Name)
		}
	}
}

func containsToken(path string) bool {
	return value.MatchString(path) && value.FindStringSubmatch(path)[1] == "token"
}

func TestList(t *testing.T) {
	var all List
	require.Equal(t, http.StatusOK, served(t, "list?per_page=200", &all))
	assert.Equal(t, all.All, all.Reads+all.Changes)
	assert.Equal(t, all.All, all.Total)
	assert.Equal(t, Everyone, all.Groups[0].For, "everyone first, then who has a link, then administrators")
	assert.Equal(t, Administrators, all.Groups[len(all.Groups)-1].For)

	var found List
	require.Equal(t, http.StatusOK, served(t, "list?q="+url.QueryEscape("https://portal.example.com/api/v1/portal/assets/a-1?x=1"), &found))
	require.NotEmpty(t, found.Operations)
	assert.Equal(t, "/portal/assets/{id}", found.Operations[0].Path, "the operation that answers the address")
	assert.Equal(t, "everyone|Assets", found.Groups[0].Value)
	assert.Equal(t, all.All, found.All)

	require.Equal(t, http.StatusOK, served(t, "list?q=/portal/me", &found))
	assert.Equal(t, "get.portal.me", found.Operations[0].Name, "written the same comes before those that only start so")
	assert.Greater(t, found.Total, 1)

	require.Equal(t, http.StatusOK, served(t, "list?q=api+key&f.do=change&f.for=administrators", &found))
	require.NotEmpty(t, found.Operations)
	for _, o := range found.Operations {
		assert.False(t, o.Reads)
		assert.Equal(t, Administrators, o.For)
	}
	require.Equal(t, http.StatusOK, served(t, "list?q=nothing-has-this-word", &found))
	assert.Empty(t, found.Operations)
	assert.Equal(t, http.StatusBadRequest, served(t, "list?f.nope=1", nil))
}

func TestDetail(t *testing.T) {
	var d Detail
	require.Equal(t, http.StatusOK, served(t, "operations/post.admin.auth.keys", &d))
	assert.Equal(t, Administrators, d.For)
	assert.Equal(t, "here", d.Try)
	require.NotNil(t, d.Body)
	assert.NotEmpty(t, d.Shapes)
	var s struct {
		Shapes map[string]any `json:"shapes"`
	}
	for name := range d.Shapes {
		require.Equal(t, http.StatusOK, served(t, "operations/post.admin.auth.keys/shapes/"+url.PathEscape(name), &s))
		assert.Contains(t, s.Shapes, name)
	}
	assert.Equal(t, http.StatusNotFound, served(t, "operations/post.admin.auth.keys/shapes/nope", nil))
	assert.Equal(t, http.StatusNotFound, served(t, "operations/get.portal.basket", nil))
	assert.Equal(t, http.StatusNotFound, served(t, "operations/get.portal.basket/shapes/x", nil))

	require.Equal(t, http.StatusOK, served(t, "operations/post.gateway._connection.invoke", &d))
	assert.Equal(t, "apis", d.Try, "it takes a key or a token, which a browser does not have")
	require.Equal(t, http.StatusOK, served(t, "operations/get.resources.downloads._token._filename", &d))
	assert.Equal(t, AnyoneWithLink, d.For)
	assert.Equal(t, "no", d.Try)
}

func TestADocumentThatCannotBeRead(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, func() string { return "{" })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, route+"/list", http.NoBody))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
