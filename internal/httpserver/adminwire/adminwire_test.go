package adminwire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// A deployment without a database holds none of the optional stores, and
// each field is left a true nil rather than an interface wrapping a nil
// store, which is what keeps their routes unregistered. The attached case
// needs a database and is exercised by the admin memory acceptance test.
func TestStoreDeps_NoDatabaseAttachesNothing(t *testing.T) {
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server:   platform.ServerConfig{Name: "adminwire-test", Transport: "http"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })

	var deps admin.Deps
	StoreDeps(&deps, p)
	assert.Nil(t, deps.APICatalogStore)
	assert.Nil(t, deps.EmbedJobs)
	assert.Nil(t, deps.IndexJobs)
	assert.Nil(t, deps.MemoryRecords)
}

// The client document is answered by the deployment's own address: there is
// one for an https address and none for any other.
func TestMountClientDocument(t *testing.T) {
	for base, want := range map[string]int{"https://data.example.com": http.StatusOK, "http://localhost:8080": http.StatusNotFound} {
		p, err := platform.New(platform.WithConfig(&platform.Config{
			Server:   platform.ServerConfig{Name: "ACME Data", Transport: "http"},
			Semantic: platform.SemanticConfig{Provider: "noop"},
			Query:    platform.QueryConfig{Provider: "noop"},
			Portal:   platform.PortalConfig{PublicBaseURL: base},
		}))
		require.NoError(t, err)
		t.Cleanup(func() { _ = p.Close() })
		mux := http.NewServeMux()
		MountClientDocument(mux, p)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/oauth/client-metadata.json", http.NoBody))
		assert.Equal(t, want, w.Code, base)
		if want == http.StatusOK {
			assert.Contains(t, w.Body.String(), `"client_name":"ACME Data"`)
		}
	}
	MountClientDocument(http.NewServeMux(), nil)
}
