//go:build integration

package applicationwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestReadAhead_RealDB (#3633): an application whose script is gone does not
// keep the others from being read, and a platform that is stopping reads no
// further.
func TestReadAhead_RealDB(t *testing.T) {
	_, dsn := testdb.NewWithDSN(t)
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	require.NoError(t, ReadAhead(t.Context(), p), "nothing to read")
	for _, stmt := range []string{
		`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'gone', $1, $1), ('app_2', 'shop', $1, $1)`,
		`INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app_1', 'script', '11111111-1111-1111-1111-111111111111', $1)`,
	} {
		_, err := p.DB().ExecContext(t.Context(), stmt, dana)
		require.NoError(t, err)
	}
	require.NoError(t, ReadAhead(t.Context(), p))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.Error(t, ReadAhead(ctx, p))
}
