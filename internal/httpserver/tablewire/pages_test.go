package tablewire

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/tablepage"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinotoolkit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// The page lists the query connections a person reaches, also those that
// cannot hold a table, each with why.
func TestTableConnections(t *testing.T) {
	toolkits, personas := enumeratorFixture(t)
	require.NoError(t, toolkits.Register(&choiceToolkit{kind: "trino", name: "sc", conn: "scratch"}))
	lister := connreach.New(connreach.Deps{Toolkits: toolkits, Personas: personas})
	exec := pickerTrino{targets: map[string]trinotoolkit.ScratchConfig{
		"scratch": {Catalog: "scratch", Schema: "uploads"}, "warehouse": {Catalog: "scratch", Schema: "uploads"},
	}, readOnly: map[string]bool{"warehouse": true}}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	ask := func(c tableregister.Caller) map[string]tablepage.Connection {
		out := map[string]tablepage.Connection{}
		for _, one := range tableConnections(lister, exec)(r, c) {
			out[one.Name] = one
		}
		return out
	}
	mine := ask(tableregister.Caller{Persona: "analyst"})
	require.Len(t, mine, 1)
	assert.Equal(t, "Scratch tables are not supported", mine["warehouse"].Reason)
	assert.Empty(t, mine["warehouse"].Catalog)
	all := ask(tableregister.Caller{IsAdmin: true})
	require.Len(t, all, 2, "files are kept on the other one, and no tables")
	assert.Empty(t, all["scratch"].Reason)
	assert.Equal(t, []string{"scratch", "uploads"}, []string{all["scratch"].Catalog, all["scratch"].Schema})
	assert.Nil(t, tableConnections(lister, nil)(r, tableregister.Caller{IsAdmin: true}))
}

func TestTableHolders(t *testing.T) {
	exec := pickerTrino{targets: map[string]trinotoolkit.ScratchConfig{
		"scratch": {Catalog: "scratch", Schema: "uploads"}, "archive": {Catalog: "old", Schema: "uploads"}, "half": {Catalog: "scratch"},
	}, readOnly: map[string]bool{"archive": true}}
	names := func() []string { return []string{"scratch", "warehouse", "half", "archive"} }
	assert.Equal(t, []string{"archive", "scratch"}, tableHolders(names, exec)(), "one that was made read-only still holds its tables")
	assert.NotNil(t, tableHolders(func() []string { return nil }, exec)())
}

func TestTableCaller(t *testing.T) {
	isAdmin := func(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" }
	resolver := func(roles []string) *portal.PersonaInfo {
		if roles[0] == "dp_analyst" {
			return &portal.PersonaInfo{Name: "analyst"}
		}
		return nil
	}
	of := tableCaller(isAdmin, resolver)
	assert.Equal(t, tableregister.Caller{UserID: "u1", Email: "dana@example.com", Roles: []string{"dp_analyst"}, Persona: "analyst"},
		of(&portal.User{UserID: "u1", Email: "dana@example.com", Roles: []string{"dp_analyst"}}))
	assert.Empty(t, of(&portal.User{Roles: []string{"none"}}).Persona)
	assert.True(t, tableCaller(isAdmin, nil)(&portal.User{Roles: []string{"admin"}}).IsAdmin)
}

// A server without a query engine offers no table page at all.
func TestMount_WithoutADatabase(t *testing.T) {
	cfg := &platform.Config{Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"}}
	cfg.Admin.Enabled = new(true)
	p := newTestPlatform(t, cfg)
	t.Cleanup(func() { _ = p.Close() })
	mux := http.NewServeMux()
	wrap := func(h http.Handler) http.Handler { return h }
	Mount(mux, p, wrap, func([]string) bool { return true }, nil)
	MountAdmin(mux, p, func(*platform.Platform) func(http.Handler) http.Handler { return wrap })
	for _, path := range []string{"/api/v1/admin/tables/registrations", "/api/v1/portal/tables"} {
		_, pattern := mux.Handler(httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		assert.Empty(t, pattern, path)
	}
	assert.Nil(t, TrinoExecutor(p))
	assert.Empty(t, trinoConnectionNames(p)())
	assert.Empty(t, tableObjectReaders(p))
	assert.Nil(t, tableConnectionEnumerator(p, func([]string) bool { return true }, nil), "no engine, no choices")
	names, every := tableVisibility(p)(t.Context(), tableregister.Caller{Persona: "analyst"})
	assert.False(t, every)
	assert.Empty(t, names)
}

// With a query engine the choices are the connections of the caller that hold
// tables, and an administrator's refusal names all of them.
func TestTheEngineOfThePlatform(t *testing.T) {
	kit, err := trinotoolkit.NewMulti(trinotoolkit.MultiConfig{DefaultConnection: "warehouse", Instances: map[string]trinotoolkit.Config{
		"warehouse": {Host: "trino.example.com", User: "u"},
		"scratch":   {Host: "trino.example.com", User: "u", Scratch: trinotoolkit.ScratchConfig{Catalog: "scratch", Schema: "uploads"}},
	}})
	require.NoError(t, err)
	toolkits, personas := registry.NewRegistry(), persona.NewRegistry()
	require.NoError(t, toolkits.Register(kit))
	require.NoError(t, personas.Register(&persona.Persona{Name: "analyst", Roles: []string{"dp_analyst"}, Connections: persona.ConnectionRules{Allow: []string{"warehouse"}}}))
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	}), platform.WithToolkitRegistry(toolkits), platform.WithPersonaRegistry(personas))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	assert.ElementsMatch(t, []string{"warehouse", "scratch"}, trinoConnectionNames(p)())
	assert.Equal(t, []string{"scratch"}, tableHolders(trinoConnectionNames(p), TrinoExecutor(p))())

	isAdmin := func(roles []string) bool { return roles[0] == "admin" }
	resolver := func([]string) *portal.PersonaInfo { return &portal.PersonaInfo{Name: "analyst"} }
	choices := tableConnectionEnumerator(p, isAdmin, resolver)
	require.NotNil(t, choices)
	assert.Empty(t, choices(t.Context(), &portal.User{Roles: []string{"dp_analyst"}}))
	got := choices(t.Context(), &portal.User{Roles: []string{"admin"}})
	require.Len(t, got, 1)
	assert.Equal(t, "scratch", got[0].Name)
	seen, every := tableVisibility(p)(t.Context(), tableregister.Caller{Persona: "analyst"})
	assert.False(t, every)
	assert.Equal(t, []string{"warehouse"}, seen)
}
