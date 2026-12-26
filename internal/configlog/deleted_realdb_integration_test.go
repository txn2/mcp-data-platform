//go:build integration

package configlog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestConnectionsDeleted_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO config_changelog (kind, key, action, changed_by, changed_at) VALUES
		('connection', 'api/a/b', 'delete', 'x', '2026-12-01'), ('connection', 'api/a/b', 'delete', 'x', '2026-12-03'),
		('connection', 'api/kept', 'update', 'x', '2026-12-03'), ('connection', 'trino/w', 'delete', 'x', '2026-12-03')`)
	require.NoError(t, err)
	got, err := ConnectionsDeleted(t.Context(), db, []string{"api", "graphql"}, []string{"a/b", "kept", "w"})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 3, got["a/b"].UTC().Day())
	require.NoError(t, db.Close())
	_, err = ConnectionsDeleted(t.Context(), db, nil, nil)
	require.Error(t, err)
}
