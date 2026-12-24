package resourcelimitwire

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcelimits"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

type source struct{ cfg *platform.Config }

func (source) DB() *sql.DB                { return nil }
func (s source) Config() *platform.Config { return s.cfg }

// TestOf: the limits start from the configuration file's.
func TestOf(t *testing.T) {
	ctx := context.Background()
	cfg := &platform.Config{}
	cfg.Resources.Managed.MaxUploadBytes = 262144000
	cfg.Resources.Managed.Extract.MaxMembers = 12
	assert.Equal(t, int64(262144000), Of(source{cfg}).MaxUploadBytes(ctx))
	assert.Equal(t, 12, Of(source{cfg}).Extract(ctx).MaxMembers)
	assert.Equal(t, int64(resource.MaxUploadBytes), Of(source{}).MaxUploadBytes(ctx))
}

// TestMount_NoDatabase: a platform with nowhere to save mounts no route.
func TestMount_NoDatabase(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, &platform.Platform{}, func(h http.Handler) http.Handler { return h }, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, resourcelimits.Path, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
