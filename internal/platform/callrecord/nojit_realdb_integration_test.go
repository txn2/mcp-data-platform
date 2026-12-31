//go:build integration

package callrecord

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestCallCatalogRealDBReadsAreNotCompiled holds the reads that derive what
// became of a call to running without JIT (#2231, #3722).
func TestCallCatalogRealDBReadsAreNotCompiled(t *testing.T) {
	db, compiled := testdb.Compiling(t)
	store := NewPostgresStore(db, Config{})
	ctx := t.Context()
	meaning := make([]float32, 768)
	meaning[0] = 1

	_, err := store.Search(ctx, SearchQuery{Text: "orders by region", Embedding: meaning, UserID: "u-ann"})
	require.NoError(t, err)
	_, err = store.ForTargets(ctx, []string{"urn:li:dataset:orders"}, "u-ann", 5)
	require.NoError(t, err)
	_, err = store.List(ctx, Filter{UserID: "u-ann", Limit: 25})
	require.NoError(t, err)
	_, err = store.Count(ctx, Filter{UserID: "u-ann"})
	require.NoError(t, err)
	_, err = store.TopCallers(ctx)
	require.NoError(t, err)

	assert.Empty(t, compiled.Reading("call_records"))
}
