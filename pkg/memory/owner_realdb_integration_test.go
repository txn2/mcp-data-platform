//go:build integration

package memory

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Memory records are found by who wrote them however the address is written,
// and by nobody else (#3617).
func TestMemoryStore_AuthorAddress_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	store := NewPostgresStore(db)
	const table = "mcp:dataset:(trino,warehouse,hive.sales.orders)"
	near, far := make([]float32, 768), make([]float32, 768)
	near[0], far[1] = 1, 1
	for id, r := range map[string]Record{
		"lower":    {CreatedBy: "dana@example.com", Embedding: near},
		"capitals": {CreatedBy: "Dana@Example.com", Embedding: near},
		"other":    {CreatedBy: "dan@example.com", Embedding: near},
		"nobody":   {CreatedBy: "", Embedding: far},
	} {
		r.ID, r.Content, r.Dimension, r.Category, r.Source, r.Persona = id, "orders are refunded", DimensionPreference, "general", "user", "analyst"
		r.Status, r.EntityURNs = StatusActive, []string{table}
		require.NoError(t, store.Insert(ctx, r))
	}
	hers := []string{"capitals", "lower"}
	sorted := func(ids []string) []string { slices.Sort(ids); return ids }
	scored := func(got []ScoredRecord) []string {
		ids := make([]string, 0, len(got))
		for _, r := range got {
			ids = append(ids, r.Record.ID)
		}
		return sorted(ids)
	}
	records := func(got []Record) []string {
		ids := make([]string, 0, len(got))
		for _, r := range got {
			ids = append(ids, r.ID)
		}
		return sorted(ids)
	}
	for _, who := range []string{"dana@example.com", "Dana@Example.com", "DANA@EXAMPLE.COM"} {
		filter, err := Reader{Email: who}.Own(Filter{Limit: 10})
		require.NoError(t, err)
		listed, total, err := store.List(ctx, filter)
		require.NoError(t, err)
		assert.Equal(t, hers, records(listed), who)
		assert.Equal(t, 2, total)

		linked, err := store.EntityLookup(ctx, table, "analyst", who)
		require.NoError(t, err)
		assert.Equal(t, hers, records(linked), who)

		vector, err := store.VectorSearch(ctx, VectorQuery{Embedding: near, CreatedBy: who, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, hers, scored(vector), who)
		hybrid, err := store.HybridSearch(ctx, HybridQuery{Embedding: near, QueryText: "refunded", CreatedBy: who, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, hers, scored(hybrid), who)
		lexical, err := store.LexicalSearch(ctx, LexicalQuery{QueryText: "refunded", CreatedBy: who, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, hers, scored(lexical), who)

		pairs, err := store.(DuplicateFinder).SimilarActivePairs(ctx, who, 0.9, 10)
		require.NoError(t, err)
		require.Len(t, pairs, 1, who)

		var readable []string
		rows, err := db.QueryContext(ctx, "SELECT id FROM memory_records WHERE "+ReadableSQL("$1"), who)
		require.NoError(t, err)
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			readable = append(readable, id)
			got, err := store.Get(ctx, id)
			require.NoError(t, err)
			assert.True(t, Reader{Email: who}.Wrote(got))
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		assert.Equal(t, hers, sorted(readable), who)
	}
	var n int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM memory_records WHERE "+ReadableSQL("$1"), "").Scan(&n))
	assert.Zero(t, n, "nobody has the empty address")
}
