//go:build integration

package sessionview

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestSessionView_RealDB_ReadsAreNotCompiled is #3722: compiling the session
// search of a caller with 62,000 calls took 6.5 of its 7 seconds.
func TestSessionView_RealDB_ReadsAreNotCompiled(t *testing.T) {
	db, compiled := testdb.Compiling(t)
	store := NewPostgresStore(db)
	ctx := t.Context()
	scope := Scope{SessionID: "dps_a", UserID: "u-ann"}

	_, err := store.Search(ctx, SearchQuery{Text: "orders by region", UserID: "u-ann"})
	require.NoError(t, err)
	_, err = store.List(ctx, Filter{UserID: "u-ann", HasAssets: true})
	require.NoError(t, err)
	_, err = store.Count(ctx, Filter{UserID: "u-ann"})
	require.NoError(t, err)
	_, _, err = store.Timeline(ctx, scope)
	require.NoError(t, err)

	assert.Empty(t, compiled.Reading("audit_logs"))
	assert.Empty(t, compiled.Reading("audit_sessions"))
}
