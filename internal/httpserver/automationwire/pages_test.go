package automationwire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/script"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

func deployment(t *testing.T) *platform.Platform {
	t.Helper()
	api, reg, personas := apigatewaykit.New("api"), registry.NewRegistry(), persona.NewRegistry()
	for _, name := range []string{"shop", "payroll"} {
		require.NoError(t, api.AddConnection(name, map[string]any{"base_url": "https://" + name + ".example.com", "auth_mode": "none"}))
	}
	require.NoError(t, reg.Register(api))
	require.NoError(t, personas.Register(&persona.Persona{Name: "analyst", DisplayName: "Analyst", Roles: []string{"dp_analyst"}, Connections: persona.ConnectionRules{Allow: []string{"shop"}}}))
	cfg := &platform.Config{Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"}}
	cfg.Admin.Persona = "admin"
	cfg.Auth.APIKeys.Keys = []platform.APIKeyDef{{Name: "etl", Key: "not-shown-anywhere"}}
	p, err := platform.New(platform.WithConfig(cfg), platform.WithToolkitRegistry(reg), platform.WithPersonaRegistry(personas))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// Every page of Automations is there, and nobody reads one without a sign-in.
func TestPortal_NobodyReadsAnything(t *testing.T) {
	mux := http.NewServeMux()
	wrapped := 0
	Portal(mux, func(h http.Handler) http.Handler { wrapped++; return h }, deployment(t), scripthttp.Deps{
		Scripts: scripts{}, Versions: versions{}, PortalUser: func(*http.Request) *scripthttp.PortalIdentity { return nil },
	})
	assert.Positive(t, wrapped, "each route is behind the sign-in of the portal")
	for _, route := range []string{
		"GET /api/v1/portal/scripts/list", "GET /api/v1/portal/scripts/name-available?name=x", "POST /api/v1/portal/scripts", "GET /api/v1/portal/scripts/runs/list",
		"GET /api/v1/portal/schedules/list", "GET /api/v1/portal/schedules/timeline",
		"GET /api/v1/portal/scripts/s1/overview", "GET /api/v1/portal/scripts/s1/files/list", "GET /api/v1/portal/scripts/s1/versions/list",
		"GET /api/v1/portal/scripts/s1/runs/r1/more", "POST /api/v1/portal/scripts/s1/runs/r1/again", "GET /api/v1/portal/scripts/s1/used-values",
		"GET /api/v1/portal/scripts/s1/tests", "GET /api/v1/portal/scripts/s1/event-sources/list", "POST /api/v1/portal/scripts/s1/enable",
	} {
		method, path, _ := strings.Cut(route, " ")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}")))
		assert.Equal(t, http.StatusUnauthorized, w.Code, route+": "+w.Body.String())
	}
}

func TestAdmin_IsBehindTheAdministratorsSignIn(t *testing.T) {
	mux := http.NewServeMux()
	Admin(mux, "/api/v1/admin", func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	}, deployment(t))
	for _, route := range []string{
		"GET /api/v1/admin/scripts/runs/numbers", "GET /api/v1/admin/handlers/list", "GET /api/v1/admin/script-endpoints/list",
		"GET /api/v1/admin/script-endpoints/automations", "POST /api/v1/admin/scripts/s1/call-try",
	} {
		method, path, _ := strings.Cut(route, " ")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
		assert.Equal(t, http.StatusForbidden, w.Code, route)
	}
}

func TestWhatAHandlerIsTriedOn(t *testing.T) {
	d := tries(deployment(t))
	assert.ElementsMatch(t, []string{"shop", "payroll"}, d.Connections(t.Context()), "an administrator writes handlers for every connection")
	email, roles := d.Admin(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	assert.Empty(t, email+strings.Join(roles, ""), "nobody signed in is nobody")
	assert.Nil(t, d.Evaluator, "a server without handlers tries none")
}

func TestReach(t *testing.T) {
	reaches := reach(deployment(t))
	names := func(roles []string) []string {
		conns := reaches(t.Context(), roles)
		out := make([]string, 0, len(conns))
		for _, c := range conns {
			out = append(out, c.Name)
		}
		return out
	}
	assert.Equal(t, []string{"shop"}, names([]string{"dp_analyst"}))
	assert.Empty(t, names([]string{"dp_nothing"}))
	assert.Empty(t, names([]string{}), "no roles is somebody without access, not everything")
	assert.ElementsMatch(t, []string{"shop", "payroll"}, names(nil))
}

func TestWhoCanBeGivenAccess(t *testing.T) {
	p := deployment(t)
	assert.Equal(t, []string{"etl"}, fileKeys(p), "the names, never a key")
	got := personas(p)(t.Context())
	require.Len(t, got, 1)
	assert.Equal(t, "Analyst", got[0].DisplayName)
	assert.Zero(t, got[0].People)
	assert.True(t, problemReader(p).Connection("shop"))
	assert.False(t, problemReader(p).Connection("gone"), "a handler of a connection that was deleted cannot start")
}

// A run that cannot be started says so in the words of its reason.
func TestCurrent_AStoreThatFails(t *testing.T) {
	sc := script.Script{ID: "s1", Name: "daily", Status: script.StatusActive, Enabled: true, Version: 3}
	_, _, err := current(scripthttp.Deps{Scripts: scripts{held: &sc}, Versions: failingVersions{}})(context.Background(), "s1")
	assert.ErrorContains(t, err, "reading the version that runs")
}

type failingVersions struct{ script.VersionStore }

func (failingVersions) GetVersion(context.Context, string, int) (*script.Version, error) {
	return nil, script.ErrNotFound
}
