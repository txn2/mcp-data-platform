package httpserver

import (
	"net/http"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/connectionwire"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// newToolkitPlatform builds a memory-backed platform with live trino and
// apigateway toolkits registered. The toolkits construct their clients
// eagerly but do not connect, so the wiring helpers under test exercise their
// real (non-early-return) paths without needing a live upstream.
func newToolkitPlatform(t *testing.T) *platform.Platform {
	t.Helper()
	return newTestPlatform(t, &platform.Config{
		Server:   platform.ServerConfig{Name: "test"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
		Toolkits: map[string]any{
			"trino": map[string]any{
				"enabled": true,
				"instances": map[string]any{
					"primary": map[string]any{
						"host": "trino.example.com", "port": 443,
						"catalog": "iceberg", "user": "u",
					},
				},
			},
			"api": map[string]any{
				"enabled": true,
				"instances": map[string]any{
					"acme": map[string]any{"base_url": "https://api.example.com", "auth_mode": "none"},
				},
			},
		},
	})
}

// TestBuildOAuthKindHandlers covers the api-gateway switch arm.
func TestBuildOAuthKindHandlers(t *testing.T) {
	p := newToolkitPlatform(t)
	defer func() { _ = p.Close() }()

	handlers := connectionwire.OAuthKinds(p)
	if len(handlers) == 0 {
		t.Error("expected at least the api-gateway OAuth kind handler")
	}
}

// TestStartConnOAuthRefresher_NoStore covers the early return when the shared
// connoauth store is not wired (memory mode).
func TestStartConnOAuthRefresher_NoStore(t *testing.T) {
	p := newToolkitPlatform(t)
	defer func() { _ = p.Close() }()
	connectionwire.StartRefresher(p) // no ConnOAuthStore → early return, must not panic
}

// TestBuildPersonaResolver exercises the resolver closure for both a matched
// and an unmatched role set.
func TestBuildPersonaResolver(t *testing.T) {
	pr := persona.NewRegistry()
	_ = pr.Register(&persona.Persona{Name: "analyst", Roles: []string{"dp_analyst"}})
	tr := registry.NewRegistry()

	resolve := buildPersonaResolver(pr, tr)
	if resolve == nil {
		t.Fatal("expected non-nil resolver")
	}
	if info := resolve([]string{"dp_analyst"}); info == nil || info.Name != "analyst" {
		t.Errorf("expected analyst persona info, got %+v", info)
	}
	if info := resolve([]string{"dp_analyst"}); info == nil || slices.Contains(info.Tools, "manage_script") {
		t.Errorf("a persona without the tool: %+v", info)
	}
	_ = pr.Register(&persona.Persona{Name: "builder", Roles: []string{"dp_builder"}, Tools: persona.ToolRules{Allow: []string{"manage_*"}}})
	if info := resolve([]string{"dp_builder"}); info == nil || !slices.Contains(info.Tools, "manage_script") {
		t.Errorf("a persona with the tool: %+v", info)
	}
	if info := resolve([]string{"dp_unknown"}); info != nil {
		t.Errorf("expected nil for unmatched roles, got %+v", info)
	}
}

// TestBuildPersonaResolver_ReachesCatalogRef proves a persona reaches a
// catalog citation through the connection it names, by the persona's own
// connection rules (#1918).
func TestBuildPersonaResolver_ReachesCatalogRef(t *testing.T) {
	pr := persona.NewRegistry()
	_ = pr.Register(&persona.Persona{
		Name: "analyst", Roles: []string{"dp_analyst"},
		Connections: persona.ConnectionRules{Allow: []string{"warehouse"}},
	})
	info := buildPersonaResolver(pr, registry.NewRegistry())([]string{"dp_analyst"})
	if info == nil || info.ReachesCatalogRef == nil {
		t.Fatalf("expected a catalog reference check, got %+v", info)
	}
	if !info.ReachesCatalogRef("mcp:dataset:(trino,warehouse,hive.sales.orders)") {
		t.Error("a dataset on an allowed connection is out of reach")
	}
	if info.ReachesCatalogRef(`mcp:schema_document:(api,billing,"openapi.json")`) {
		t.Error("a document on a connection the persona is not allowed is reachable")
	}
	if !info.ReachesCatalogRef("mcp:glossary_term:revenue") {
		t.Error("a definition names no connection and is reachable")
	}
}

// TestWirePortalOptionalDeps drives the optional-dependency wiring against a
// memory-backed platform: the nil-guarded branches are skipped, and the
// persona-resolver path runs.
func TestWirePortalOptionalDeps(t *testing.T) {
	p := newToolkitPlatform(t)
	defer func() { _ = p.Close() }()

	var deps portal.Deps
	wirePortalOptionalDeps(&deps, p, nil)
	if deps.PersonaResolver == nil {
		t.Error("expected a persona resolver to be wired from the persona registry")
	}
	if deps.CatalogRegistrar != nil {
		t.Error("expected no catalog registrar without a database")
	}
	// A session is rolled up out of audit_logs, so the read model needs a
	// database. This platform has none, and the portal's session routes stay
	// unregistered rather than being wired over nothing (#1319).
	if deps.SessionViewer != nil {
		t.Error("expected no session viewer without a database")
	}
}

// TestMountPortalUI_AssetsAvailable covers the mount happy path when the config
// gate is on and assets are reported available (the SPA handler is registered).
func TestMountPortalUI_AssetsAvailable(t *testing.T) {
	p := newTestPlatform(t, &platform.Config{
		Server: platform.ServerConfig{Name: "test"},
		Portal: platform.PortalConfig{Enabled: new(true)},
	})
	defer func() { _ = p.Close() }()

	// ui.Available() is false with no embedded build, so pass the gate
	// explicitly to exercise the registration path; ui.Handler() serves a
	// not-found page without embedded assets rather than panicking.
	mux := http.NewServeMux()
	mountPortalUI(mux, p, true)

	// The unmounted halves of this gate (portal disabled in config, assets
	// unavailable) are covered by TestMountPortalUI_Disabled and
	// TestMountPortalUI_NoAssets.
	if got := mountedPattern(mux, "/portal/"); got == "" {
		t.Error("portal UI enabled but no handler mounted on /portal/")
	}
}

// TestPortalScriptNames covers the lookup the producer routes report a deleted
// script through: a deployment with no database has none, which those routes
// read as "no lookup" rather than as "no script exists".
func TestPortalScriptNames(t *testing.T) {
	assert.Nil(t, portalScriptNames(nil))

	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	assert.NotNil(t, portalScriptNames(db))
}
