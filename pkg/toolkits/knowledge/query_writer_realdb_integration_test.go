//go:build integration

package knowledge

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// TestRealDB_APublishedQueryIsTakenBack holds what a call's page does (#3314):
// it says which datasets the catalog has before a query is published, and
// taking the query back leaves every other query where it is.
func TestRealDB_APublishedQueryIsTakenBack(t *testing.T) {
	ctx := context.Background()
	store := catalogstore.New(testdb.New(t))
	for _, name := range []string{"orders", "stores"} {
		_, err := store.PutDataset(ctx, catalog.DatasetInput{
			Ref: catalog.DatasetRef("trino", "wh", "hive", "sales", name), Type: catalog.DatasetTable,
			Columns: []catalog.ColumnInput{{Name: "id", DataType: "bigint"}},
		})
		require.NoError(t, err)
	}
	ref := func(name string) string { return catalog.DatasetRef("trino", "wh", "hive", "sales", name).String() }
	orders, stores, gone := ref("orders"), ref("stores"), ref("gone")
	w := NewCatalogQueryWriter(store)
	held, err := w.HeldDatasets(ctx, []string{gone, stores, "not a reference", "mcp:tag:finance", orders})
	require.NoError(t, err)
	assert.Equal(t, []string{stores, orders}, held)

	names := func(ref string) []string {
		r, err := catalog.ParseRef(ref)
		require.NoError(t, err)
		d, err := store.GetDataset(ctx, r)
		require.NoError(t, err)
		out := []string{}
		for _, q := range d.Aspects.CuratedQueries {
			out = append(out, q.Name+": "+q.SQL)
		}
		return out
	}
	both := []string{orders, gone, stores}
	_, err = w.CreateCuratedQuery(ctx, both, "Open orders", "SELECT 1", "")
	require.NoError(t, err)
	_, err = w.CreateCuratedQuery(ctx, []string{orders}, "Late orders", "SELECT 2", "")
	require.NoError(t, err)

	require.NoError(t, w.RemoveCuratedQuery(ctx, both, "Open orders", "SELECT 9"), "a query of this name somebody else wrote")
	assert.Equal(t, []string{"Open orders: SELECT 1", "Late orders: SELECT 2"}, names(orders))
	require.NoError(t, w.RemoveCuratedQuery(ctx, both, "Open orders", "SELECT 1"))
	assert.Equal(t, []string{"Late orders: SELECT 2"}, names(orders))
	assert.Empty(t, names(stores))
	require.NoError(t, w.RemoveCuratedQuery(ctx, both, "Open orders", "SELECT 1"), "taken back twice")
}
