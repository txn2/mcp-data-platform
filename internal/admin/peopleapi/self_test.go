package peopleapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func TestSelf(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.AddAlias(context.Background(), "dana@example.com", "dr@example.com", "ana@example.com")
	require.NoError(t, err)
	mux := http.NewServeMux()
	caller, roles := "dr@example.com", []string{"dp_sales"}
	RegisterSelf(mux, SelfConfig{Service: f.svc, Caller: func(*http.Request) (string, []string) {
		return caller, roles
	}})
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
		return w
	}

	w := do(http.MethodGet, "/api/v1/portal/me/account", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"email":"dana@example.com"`, "an alias is the person")
	assert.Contains(t, w.Body.String(), `"source":"identity_provider"`)
	assert.Contains(t, w.Body.String(), `"notify_to":"dana@example.com"`)

	roles = []string{"dp_sales", persona.AssignedRole("finance")}
	w = do(http.MethodGet, "/api/v1/portal/me/account", "")
	assert.Contains(t, w.Body.String(), `"source":"assigned"`)
	assert.Contains(t, w.Body.String(), `"name":"sales"`, "with what the identity provider grants (#3561)")
	assert.Contains(t, w.Body.String(), `"name":"finance"`)

	w = do(http.MethodPut, "/api/v1/portal/me/notify-to", `{"address":"dr@example.com"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"notify_to":"dr@example.com"`)
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPut, "/api/v1/portal/me/notify-to", `{"address":"ana@example.com"}`).Code,
		"only one of your own addresses")
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPut, "/api/v1/portal/me/notify-to", `{`).Code)

	caller = ""
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodGet, "/api/v1/portal/me/account", "").Code)
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodPut, "/api/v1/portal/me/notify-to", `{}`).Code)

	empty := http.NewServeMux()
	RegisterSelf(empty, SelfConfig{})
	w = httptest.NewRecorder()
	empty.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/me/account", http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestSelf_StoreFailure(t *testing.T) {
	f := newFixture(t)
	mux := http.NewServeMux()
	RegisterSelf(mux, SelfConfig{Service: f.svc, Caller: func(*http.Request) (string, []string) { return "dana@example.com", nil }})
	f.backend.fail = assert.AnError
	for _, req := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/portal/me/account", ""},
		{http.MethodPut, "/api/v1/portal/me/notify-to", `{"address":"dana@example.com"}`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), req.method, req.path, strings.NewReader(req.body)))
		assert.Equal(t, http.StatusInternalServerError, w.Code, req.path)
		assert.NotContains(t, w.Body.String(), assert.AnError.Error(), "a store failure is not repeated to the caller")
	}
}

func TestGet_NoPersonAndNoAuthor(t *testing.T) {
	f := newFixture(t)
	assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodGet, peoplePath+"/who@example.com", "", nil))
	h := &handler{cfg: Config{Service: f.svc}}
	assert.Empty(t, h.author(httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)))
	f.backend.fail = assert.AnError
	assert.Equal(t, http.StatusInternalServerError, f.do(t, http.MethodGet, peoplePath+"/dana@example.com", "", nil))
	assert.Equal(t, http.StatusInternalServerError, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/no-access", "", nil))
}
