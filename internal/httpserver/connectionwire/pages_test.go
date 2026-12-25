package connectionwire

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// rows is a store of connections that answers rows, or fails.
type rows struct {
	platform.NoopConnectionStore
	held []platform.ConnectionInstance
	err  error
}

func (r *rows) List(context.Context) ([]platform.ConnectionInstance, error) { return r.held, r.err }

const shopSpec = `openapi: 3.0.0
info: {title: Shop, version: "1"}
paths:
  /orders/{id}:
    get: {operationId: get_order, parameters: [{name: id, in: path, required: true, schema: {type: string}}], responses: {"200": {description: ok}}}
`

var personSignsIn = map[string]any{
	"base_url": "https://crm.example.com", "auth_mode": "oauth2_authorization_code",
	"oauth2_authorization_url": "https://idp.example.com/auth", "oauth2_token_url": "https://idp.example.com/token",
	"oauth2_client_id": "c", "oauth2_client_secret": "hush",
}

// deployment serves one API with a description, and has one stored connection
// a person signs in to.
func deployment(t *testing.T, stored *rows) *platform.Platform {
	t.Helper()
	specs := catalog.NewMemoryStore()
	require.NoError(t, specs.CreateCatalog(t.Context(), catalog.Catalog{ID: "shop", Name: "shop"}))
	require.NoError(t, specs.UpsertSpec(t.Context(), "shop", catalog.SpecEntry{SpecName: "shop", SourceKind: catalog.SourceInline, Content: shopSpec}))
	api, reg := apigatewaykit.New("api"), registry.NewRegistry()
	api.SetCatalogStore(specs)
	require.NoError(t, api.AddConnection("shop", map[string]any{"base_url": "https://shop.example.com", "auth_mode": "none", "catalog_id": "shop"}))
	for _, tk := range []registry.Toolkit{api, gatewaykit.New("mcp"), graphqlkit.NewMulti(graphqlkit.MultiConfig{})} {
		require.NoError(t, reg.Register(tk))
	}
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Admin: platform.AdminConfig{Enabled: new(true), Persona: "admin"},
	}), platform.WithToolkitRegistry(reg), platform.WithConnectionStore(stored))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func TestEveryConnection(t *testing.T) {
	store := &rows{held: []platform.ConnectionInstance{{Kind: "api", Name: "crm", Config: personSignsIn}}}
	p := deployment(t, store)
	got, err := all(t.Context(), p)
	require.NoError(t, err)
	names := map[string]connserved.Connection{}
	for _, c := range got {
		names[c.Name] = c
	}
	require.Contains(t, names, "shop", "one that is served")
	require.Contains(t, names, "crm", "one that is stored")
	assert.False(t, names["crm"].FileDeclared)

	kinds := OAuthKinds(p)
	for _, kind := range []string{connoauth.KindMCP, connoauth.KindAPI, connoauth.KindGraphQL} {
		assert.Contains(t, kinds, kind)
	}
	assert.True(t, signsIn(kinds, names["crm"]))
	assert.False(t, signsIn(kinds, names["shop"]), "it needs no sign-in")
	assert.False(t, signsIn(kinds, connserved.Connection{Kind: "trino", Name: "warehouse"}))

	store.err = errors.New("password=hush")
	_, err = all(t.Context(), p)
	require.Error(t, err, "a list with some of them missing would read as all")
	_, err = EndingSignIns(t.Context(), p)
	assert.Error(t, err)
}

func TestTheListIsForAdministrators(t *testing.T) {
	store := &rows{held: []platform.ConnectionInstance{{Kind: "api", Name: "crm", Config: personSignsIn}}}
	mux := http.NewServeMux()
	auth := func(*platform.Platform) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-API-Key") != "k" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	stop := Mount(t.Context(), mux, deployment(t, store), auth, func(*http.Request) string { return "sam@example.com" })
	defer stop()
	get := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/connection-instances/list", http.NoBody)
		r.Header.Set("X-API-Key", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	assert.Equal(t, http.StatusForbidden, get("other").Code)
	w := get("k")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	names := make([]string, 0, len(list.Items))
	for _, c := range list.Items {
		names = append(names, c.Name)
	}
	assert.Contains(t, names, "crm")
	assert.Contains(t, names, "shop")
	assert.NotContains(t, w.Body.String(), "hush", "no secret is in the list")

	store.err = errors.New("password=hush")
	w = get("k")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "hush")
}

func TestThePathARequestFits(t *testing.T) {
	template := Template(deployment(t, &rows{}))
	assert.Equal(t, "/orders/{id}", template(t.Context(), "shop", "GET", "/orders/10482"))
	assert.Empty(t, template(t.Context(), "shop", "GET", "/returns/7"))
	assert.Empty(t, template(t.Context(), "gone", "GET", "/orders/10482"), "a connection nothing serves")
}

// nobodySpecial is the people of a deployment that assigned nothing.
type nobodySpecial struct{}

func (nobodySpecial) Load(context.Context) (people.Snapshot, error) { return people.Snapshot{}, nil }

func TestUnderWhichPersonaAPersonCalls(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	reg := persona.NewRegistry()
	for _, name := range []string{"analyst", "finance"} {
		require.NoError(t, reg.Register(&persona.Persona{Name: name, Roles: []string{"dp_" + name}}))
	}
	reg.SetCombine(persona.CombineAll)
	known := people.NewResolver(nobodySpecial{})
	require.NoError(t, known.Reload(t.Context()))
	who := callers{&people.Service{Store: people.NewStore(db), Resolver: known, Registry: reg}}
	columns := []string{"email", "first", "last", "roles", "confirmed", "seen", "primary", "no_access", "no_access_by", "no_access_at", "notify_to", "verified"}
	mock.ExpectQuery("WHERE u.email").WithArgs("dana@example.com").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("dana@example.com", "Dana", "Lee", []byte(`["dp_analyst","dp_finance"]`), true, nil, "", false, "", nil, "", true))
	held, is, err := who.PersonaOf(t.Context(), " Dana@Example.com ")
	require.NoError(t, err)
	assert.True(t, is)
	assert.True(t, who.HasPersona(t.Context(), held), held)
	assert.Contains(t, held, "analyst")
	assert.Contains(t, held, "finance")
	assert.False(t, who.HasPersona(t.Context(), "analyst-of-old"))

	mock.ExpectQuery("WHERE u.email").WillReturnRows(sqlmock.NewRows(columns))
	_, is, err = who.PersonaOf(t.Context(), "nobody@example.com")
	require.NoError(t, err)
	assert.False(t, is)
	mock.ExpectQuery("WHERE u.email").WillReturnError(errors.New("down"))
	_, _, err = who.PersonaOf(t.Context(), "dana@example.com")
	assert.Error(t, err)
}
