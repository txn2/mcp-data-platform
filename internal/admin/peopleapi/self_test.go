package peopleapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func opens(p *persona.Persona) persona.PortalAccess { return p.PortalPermissions(nil) }

func TestSelf(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.AddAlias(context.Background(), "dana@example.com", "dr@example.com", "ana@example.com")
	require.NoError(t, err)
	mux := http.NewServeMux()
	caller, roles, with := "dr@example.com", []string{"dp_sales"}, "account"
	RegisterSelf(mux, SelfConfig{Service: f.svc, Caller: func(*http.Request) (string, []string) {
		return caller, roles
	}, SignedInWith: func(*http.Request) string { return with }, Opens: opens})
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

	var got Self
	require.NoError(t, json.Unmarshal(do(http.MethodGet, "/api/v1/portal/me/account", "").Body.Bytes(), &got))
	from := map[string]string{}
	for _, p := range got.Personas {
		from[p.Name] = p.Source
		assert.NotEmpty(t, p.Sections, p.Name)
	}
	assert.Equal(t, map[string]string{"sales": "identity_provider", "finance": "assigned"}, from, "each persona says where it comes from (#3434)")
	with, caller = "api_key", ""
	got = Self{}
	require.NoError(t, json.Unmarshal(do(http.MethodGet, "/api/v1/portal/me/account", "").Body.Bytes(), &got))
	assert.Equal(t, "api_key", got.SignedInWith)
	assert.Len(t, got.Personas, 2, "somebody without an address has personas too")
	assert.Empty(t, got.Email)

	caller, roles = "", nil
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodGet, "/api/v1/portal/me/account", "").Code)
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodPut, "/api/v1/portal/me/notify-to", `{}`).Code)

	empty := http.NewServeMux()
	RegisterSelf(empty, SelfConfig{})
	w = httptest.NewRecorder()
	empty.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/me/account", http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// TestSelf_EverySourceOfAPersona: the caller reads about themselves what an
// administrator reads on their page (#3434).
func TestSelf_EverySourceOfAPersona(t *testing.T) {
	const dana = "dana@example.com" // her sign-in brings dp_sales and dp_finance
	assigned := persona.AssignedRole
	for name, tc := range map[string]struct {
		roles, given []string // what the request presents, and the roles an administrator gave
		with         string
		record       []string // what the sign-in brought last, when not the usual
		unverified   bool
		want         map[string][]string
	}{
		"the sign-in alone": {
			roles: []string{"dp_sales"}, with: "account", want: map[string][]string{"sales": {"identity_provider"}},
		},
		"the persona from both": {
			roles: []string{"dp_sales", assigned("sales")}, with: "account",
			want: map[string][]string{"sales": {"assigned", "identity_provider"}},
		},
		"a role an administrator gave": {
			roles: []string{"dp_sales", "dp_finance"}, given: []string{"dp_sales"}, record: []string{"dp_finance"}, with: "account",
			want: map[string][]string{"sales": {"assigned"}},
		},
		"a role from both": {
			roles: []string{"dp_sales"}, given: []string{"dp_sales"}, with: "account",
			want: map[string][]string{"sales": {"assigned", "identity_provider"}},
		},
		"an address that is not verified gets nothing from an administrator": {
			roles: []string{"dp_sales"}, given: []string{"dp_sales"}, record: []string{"other"}, with: "account", unverified: true,
			want: map[string][]string{"sales": {"identity_provider"}},
		},
		"a key": {
			roles: []string{"dp_sales"}, given: []string{"dp_sales"}, with: "api_key", want: map[string][]string{"sales": {"api_key"}},
		},
		"a key of a person": {
			roles: []string{"dp_sales", assigned("finance")}, with: "api_key",
			want: map[string][]string{"sales": {"api_key"}, "finance": {"assigned"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.backend.roles[dana] = tc.given
			if tc.record != nil {
				f.backend.people[dana].Roles = tc.record
			}
			if tc.unverified {
				f.backend.people[dana].EmailVerified = new(false)
			}
			require.NoError(t, f.svc.Resolver.Reload(context.Background()))
			mux := http.NewServeMux()
			RegisterSelf(mux, SelfConfig{
				Service: f.svc, Caller: func(*http.Request) (string, []string) { return dana, tc.roles },
				SignedInWith: func(*http.Request) string { return tc.with }, Opens: opens,
			})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/me/account", http.NoBody))
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var got Self
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			from := map[string][]string{}
			for _, p := range got.Personas {
				from[p.Name] = p.Sources
				assert.Equal(t, p.Sources[0], p.Source)
			}
			assert.Equal(t, tc.want, from)
		})
	}
}

func TestSelf_StoreFailure(t *testing.T) {
	f := newFixture(t)
	mux := http.NewServeMux()
	RegisterSelf(mux, SelfConfig{
		Service: f.svc, Caller: func(*http.Request) (string, []string) { return "dana@example.com", nil },
		SignedInWith: func(*http.Request) string { return "account" }, Opens: opens,
	})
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
