//go:build integration

package catalogstore

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// everyWay is the walk as it was before #3686: along every way that passes no
// dataset twice, each edge at the shortest of them. near and far are the
// columns a step goes from and to.
func everyWay(near, far string) string {
	return fmt.Sprintf(`
WITH RECURSIVE walk (source_ref, target_ref, depth, seen) AS (
    SELECT source_ref, target_ref, 1, ARRAY[%[1]s, %[2]s] FROM catalog_lineage WHERE %[1]s = $1
  UNION ALL
    SELECT l.source_ref, l.target_ref, w.depth + 1, w.seen || l.%[2]s
    FROM catalog_lineage l JOIN walk w ON l.%[1]s = w.%[2]s WHERE w.depth < $2 AND NOT (l.%[2]s = ANY(w.seen))
)
SELECT source_ref || '>' || target_ref, MIN(depth) FROM walk GROUP BY 1`, near, far)
}

func depths(hops []catalog.Hop) map[string]int {
	out := map[string]int{}
	for _, h := range hops {
		out[h.Source+">"+h.Target] = h.Depth
	}
	return out
}

func TestStore_LineageIsTheSameEdgesAtTheSameDepths_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	random := rand.New(rand.NewPCG(3686, 1))
	compared, cut := 0, 0
	for range 40 {
		_, err := db.ExecContext(ctx, `DELETE FROM catalog_lineage`)
		require.NoError(t, err)
		nodes := 3 + random.IntN(6)
		var edges []catalog.Edge
		for range nodes * 2 {
			edges = append(edges, catalog.Edge{Source: fmt.Sprint("n", random.IntN(nodes)), Target: fmt.Sprint("n", random.IntN(nodes)), WriterKind: catalog.WriterScript, WriterRef: fmt.Sprint("mcp:script:", random.IntN(3))})
		}
		require.NoError(t, s.AddEdges(ctx, edges))
		for direction, query := range map[catalog.Direction]string{catalog.Upstream: everyWay("target_ref", "source_ref"), catalog.Downstream: everyWay("source_ref", "target_ref")} {
			for depth := 1; depth <= 4; depth++ {
				want := map[string]int{}
				rows, err := db.QueryContext(ctx, query, "n0", depth)
				require.NoError(t, err)
				for rows.Next() {
					var edge string
					var d int
					require.NoError(t, rows.Scan(&edge, &d))
					want[edge] = d
				}
				require.NoError(t, rows.Err())
				got, err := s.Lineage(ctx, "n0", direction, depth)
				require.NoError(t, err)
				require.Equal(t, want, depths(got), "%s at %d over %v", direction, depth, edges)
				compared += len(want)
				if depth == 4 && len(want) > 0 {
					cut++
				}
			}
		}
	}
	assert.Greater(t, compared, 500, "the graphs have edges to compare")
	assert.Greater(t, cut, 40)
}

// spilled is how much the statements of this database wrote to temporary files.
func spilled(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT temp_bytes FROM pg_stat_database WHERE datname = current_database()`).Scan(&n))
	return n
}

// 200 edges written by 30,000 statements, as an older release leaves them: one
// table is built from 100 others, and those from two each.
func TestStore_LineageOfManyStatementsStaysSmall_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	_, err := db.ExecContext(ctx, `
INSERT INTO catalog_lineage (source_ref, target_ref, writer_kind, writer_ref, written_at)
SELECT 'mcp:dataset:(trino,warehouse,sales.staging.part_' || n % 100 || ')', 'mcp:dataset:(trino,warehouse,sales.mart.orders)', 'sql', 'call-' || n, NOW() - n * INTERVAL '1 second'
FROM generate_series(1, 15000) n
UNION ALL
SELECT 'mcp:dataset:(trino,warehouse,sales.raw.event_' || n % 100 || ')', 'mcp:dataset:(trino,warehouse,sales.staging.part_' || n % 100 || ')', 'sql', 'call-' || n, NOW() - n * INTERVAL '1 second'
FROM generate_series(1, 15000) n`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `ANALYZE catalog_lineage`)
	require.NoError(t, err)

	// One connection, so that the setting is the walk's.
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `SET work_mem = '16MB'`)
	require.NoError(t, err)

	const orders = "mcp:dataset:(trino,warehouse,sales.mart.orders)"
	before := spilled(t, db)
	fastest := time.Hour
	var hops []catalog.Hop
	for range 5 {
		began := time.Now()
		hops, err = s.Lineage(ctx, orders, catalog.Upstream, 2)
		require.NoError(t, err)
		fastest = min(fastest, time.Since(began))
	}
	_, err = db.ExecContext(ctx, `SELECT pg_stat_force_next_flush()`)
	require.NoError(t, err)
	t.Logf("a walk of %d rows took %s", len(hops), fastest)
	assert.Equal(t, before, spilled(t, db), "nothing is written to temporary files")
	// A walk that follows each writer visits 2,250,000 paths here.
	assert.Less(t, fastest, time.Second)
	assert.Len(t, depths(hops), 200)
	assert.Len(t, hops, 200*maxWritersPerEdge, "the writers of an edge are bounded")
	assert.Contains(t, hops[0].WriterRef, "call-")

	// The next statement leaves one row in the place of the 150.
	part := "mcp:dataset:(trino,warehouse,sales.staging.part_7)"
	require.NoError(t, s.AddEdges(ctx, []catalog.Edge{{Source: part, Target: orders, WriterKind: catalog.WriterSQL, WriterRef: "call-new", WrittenBy: "ana"}}))
	var n int
	var writer string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(writer_ref) FROM catalog_lineage WHERE source_ref = $1 AND target_ref = $2`, part, orders).Scan(&n, &writer))
	assert.Equal(t, 1, n)
	assert.Equal(t, "call-new", writer)
}

func TestStore_AStatementRunAgainAddsNoRow_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	script := catalog.Edge{Source: "a", Target: "b", WriterKind: catalog.WriterScript, WriterRef: "mcp:script:1"}
	require.NoError(t, s.AddEdges(ctx, []catalog.Edge{script}))
	for n := range 1000 {
		require.NoError(t, s.AddEdges(ctx, []catalog.Edge{
			{Source: "a", Target: "b", WriterKind: catalog.WriterSQL, WriterRef: fmt.Sprint("call-", n), WrittenBy: "ana"},
			{Source: "c", Target: "b", WriterKind: catalog.WriterSQL, WriterRef: fmt.Sprint("call-", n), WrittenBy: "ana"},
		}))
	}
	hops, err := s.Lineage(ctx, "b", catalog.Upstream, 1)
	require.NoError(t, err)
	writers := []string{}
	for _, h := range hops {
		writers = append(writers, h.Source+" "+h.WriterRef)
	}
	assert.Equal(t, []string{"a mcp:script:1", "a call-999", "c call-999"}, writers, "the script stays, and of the statements the latest")
}

// Statements over the same tables that end together leave each other alone.
func TestStore_StatementsAtOnceAllRecord_RealDB(t *testing.T) {
	db := testdb.New(t)
	db.SetMaxOpenConns(10)
	s := New(db)
	done := make(chan error, 200)
	for n := range cap(done) {
		go func() {
			edges := []catalog.Edge{
				{Source: "a", Target: "t", WriterKind: catalog.WriterSQL, WriterRef: fmt.Sprint("call-", n)},
				{Source: "b", Target: "t", WriterKind: catalog.WriterSQL, WriterRef: fmt.Sprint("call-", n)},
			}
			if n%2 == 1 {
				edges[0], edges[1] = edges[1], edges[0]
			}
			done <- s.AddEdges(context.Background(), edges)
		}()
	}
	for range cap(done) {
		require.NoError(t, <-done)
	}
	var rows int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM catalog_lineage`).Scan(&rows))
	assert.Equal(t, 2, rows, "one statement for each edge, whichever ended last")
}
