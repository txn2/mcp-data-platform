package catalogstore

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

func TestMarkRemoved(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectExec("SET removed_at = NOW()").
		WithArgs("trino", "w", `{"table","view"}`, `{"mcp:dataset:(trino,w,a.b.c)"}`,
			`{"dead","my_cat"}`, `{"dead.%","my\\_cat.%"}`).
		WillReturnResult(sqlmock.NewResult(0, 3))
	n, err := s.MarkRemoved(context.Background(), catalog.Removal{
		ConnectionKind: "trino", Connection: "w",
		Types:  []catalog.DatasetType{catalog.DatasetTable, catalog.DatasetView},
		Keep:   []string{"mcp:dataset:(trino,w,a.b.c)"},
		Unread: []string{"dead", "my_cat"},
	})
	require.NoError(t, err)
	assert.Equal(t, 3, n)

	mock.ExpectExec("SET removed_at").WithArgs("trino", "w", `{}`, `{}`, `{}`, `{}`).WillReturnError(errDB)
	_, err = s.MarkRemoved(context.Background(), catalog.Removal{ConnectionKind: "trino", Connection: "w"})
	assert.ErrorIs(t, err, errDB, "nil lists are sent as empty arrays")

	mock.ExpectExec("SET removed_at").WillReturnResult(sqlmock.NewErrorResult(errDB))
	_, err = s.MarkRemoved(context.Background(), catalog.Removal{ConnectionKind: "trino", Connection: "w"})
	assert.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAddEdges(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WithArgs(`{"a -> b"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO catalog_lineage").WithArgs("a", "b", "sql", "call-1", "ana").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	err := s.AddEdges(context.Background(), []catalog.Edge{
		{Source: "a", Target: "a", WriterKind: catalog.WriterSQL},
		{Source: "a", Target: "b", WriterKind: catalog.WriterSQL, WriterRef: "call-1", WrittenBy: "ana"},
	})
	require.NoError(t, err)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO catalog_lineage").WillReturnError(errDB)
	mock.ExpectRollback()
	err = s.AddEdges(context.Background(), []catalog.Edge{{Source: "a", Target: "b"}})
	assert.ErrorIs(t, err, errDB)

	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnError(errDB)
	mock.ExpectRollback()
	err = s.AddEdges(context.Background(), []catalog.Edge{{Source: "a", Target: "b", WriterKind: catalog.WriterSQL}})
	require.ErrorIs(t, err, errDB, "nothing is written without the lock")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAddEdges_AStatementTakesThePlaceOfTheOneBefore(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WithArgs(`{"a -> t"}`).WillReturnResult(sqlmock.NewResult(0, 1)) // only a statement's edges are held
	mock.ExpectExec("DELETE FROM catalog_lineage .* writer_ref <> \\$4").WithArgs("a", "t", "sql", "call-2", "ana").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("^\\s*INSERT INTO catalog_lineage").WithArgs("b", "t", "script", "mcp:script:1", "ana").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.AddEdges(context.Background(), []catalog.Edge{
		{Source: "b", Target: "t", WriterKind: catalog.WriterScript, WriterRef: "mcp:script:1", WrittenBy: "ana"},
		{Source: "a", Target: "t", WriterKind: catalog.WriterSQL, WriterRef: "call-2", WrittenBy: "ana"},
	}), "in the order of the edges, not of the call")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestLineage(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	cols := []string{"source_ref", "target_ref", "writer_kind", "writer_ref", "written_by", "written_at"}
	mock.ExpectQuery("ON l.target_ref = r.ref WHERE").WithArgs("t", 2, maxWritersPerEdge).
		WillReturnRows(sqlmock.NewRows(cols).AddRow("s", "t", "script", "mcp:script:1", "ana", time.Now()))
	hops, err := s.Lineage(ctx, "t", catalog.Upstream, 2)
	require.NoError(t, err)
	require.Len(t, hops, 1)
	assert.Equal(t, catalog.WriterScript, hops[0].WriterKind)
	assert.Equal(t, 1, hops[0].Depth)

	mock.ExpectQuery("ON l.source_ref = r.ref WHERE").WithArgs("s", 1, maxWritersPerEdge).WillReturnRows(sqlmock.NewRows(cols))
	hops, err = s.Lineage(ctx, "s", catalog.Downstream, 0)
	require.NoError(t, err)
	assert.NotNil(t, hops)
	assert.Empty(t, hops)

	_, err = s.Lineage(ctx, "s", "sideways", 1)
	assert.Error(t, err)

	mock.ExpectQuery("WITH RECURSIVE").WillReturnError(errDB)
	_, err = s.Lineage(ctx, "s", catalog.Upstream, 1)
	assert.ErrorIs(t, err, errDB)

	mock.ExpectQuery("WITH RECURSIVE").WillReturnRows(sqlmock.NewRows([]string{"source_ref"}).AddRow("s"))
	_, err = s.Lineage(ctx, "s", catalog.Upstream, 1)
	assert.Error(t, err)

	mock.ExpectQuery("WITH RECURSIVE").WillReturnRows(sqlmock.NewRows(cols).RowError(0, errDB).
		AddRow("s", "t", "sql", "", "", time.Now()))
	_, err = s.Lineage(ctx, "s", catalog.Upstream, 1)
	assert.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAtDepth(t *testing.T) {
	edge := func(source, target, writer string) catalog.Edge {
		return catalog.Edge{Source: source, Target: target, WriterRef: writer}
	}
	// c is made from b and from a, a and b from each other, and a from c.
	edges := []catalog.Edge{edge("a", "b", "1"), edge("a", "b", "2"), edge("a", "c", "1"), edge("b", "a", "1"), edge("b", "c", "1"), edge("c", "a", "1")}
	at := func(maxDepth int) map[string]int {
		out := map[string]int{}
		for _, h := range atDepth(edges, "c", catalog.Upstream, maxDepth) {
			out[h.Source+">"+h.Target+" "+h.WriterRef] = h.Depth
		}
		return out
	}
	assert.Equal(t, map[string]int{"a>c 1": 1, "b>c 1": 1}, at(1))
	assert.Equal(t, map[string]int{"a>c 1": 1, "b>c 1": 1, "a>b 1": 2, "a>b 2": 2, "b>a 1": 2}, at(2), "nothing leads back to c")

	// b is only reached through a, so the edge that leads back to a is no step on.
	edges = []catalog.Edge{edge("a", "b", "1"), edge("a", "c", "1"), edge("b", "a", "1")}
	assert.Equal(t, map[string]int{"a>c 1": 1, "b>a 1": 2}, at(3))
	hops := atDepth([]catalog.Edge{edge("a", "b", "1"), edge("b", "c", "1")}, "a", catalog.Downstream, 2)
	assert.Equal(t, []int{1, 2}, []int{hops[0].Depth, hops[1].Depth})
}

func TestMarkDatasetRemoved(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectExec("SET removed_at = NOW\\(\\), updated_at = NOW\\(\\)\\s+WHERE kind = 'dataset' AND reference").
		WithArgs(dsRef.String()).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.MarkDatasetRemoved(context.Background(), dsRef))
	mock.ExpectExec("WHERE kind = 'dataset' AND reference").WillReturnError(errDB)
	assert.ErrorIs(t, s.MarkDatasetRemoved(context.Background(), dsRef), errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}
