//go:build integration

package configlog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestAConnectionTakesItsExamplesAlong_RealDB: a later connection of the same
// name is another service, and shows nothing of what this one was sent. Other
// connections, and one that is not there, keep theirs.
func TestAConnectionTakesItsExamplesAlong_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.Exec(`INSERT INTO connection_instances (kind, name, config) VALUES ('api', 'shop', '{}'), ('api', 'stock', '{}'), ('trino', 'crm', '{}')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO api_endpoint_examples (connection, operation_id, method, path, name)
		VALUES ('shop', 'getOrder', 'GET', '', 'a'), ('stock', 'getOrder', 'GET', '', 'b'), ('crm', 'getOrder', 'GET', '', 'c'), ('file', 'getOrder', 'GET', '', 'd')`)
	require.NoError(t, err)
	for _, c := range []struct {
		kind, name string
		rows       int64
	}{{"api", "shop", 1}, {"trino", "crm", 1}, {"api", "file", 0}} {
		res, err := DeleteConnection(t.Context(), db, c.kind, c.name)
		require.NoError(t, err)
		n, err := res.RowsAffected()
		require.NoError(t, err)
		assert.Equal(t, c.rows, n, c.name)
	}
	var left string
	require.NoError(t, db.QueryRow(`SELECT string_agg(connection, ' ' ORDER BY connection) FROM api_endpoint_examples`).Scan(&left))
	assert.Equal(t, "crm file stock", left)
}
