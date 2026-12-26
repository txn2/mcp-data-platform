//go:build integration

package catalogscan

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// What can be left out is found at every level of a connection, by its words,
// with how much each holds. What a scan no longer found is not offered.
func TestPartsOfAConnection_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s, cat := NewStore(db), catalogstore.New(db)
	put := func(kind, connection string, typ catalog.DatasetType, path ...string) {
		_, err := cat.PutDataset(ctx, catalog.DatasetInput{Ref: catalog.DatasetRef(kind, connection, path...), Type: typ})
		require.NoError(t, err)
	}
	put(KindTrino, "warehouse", catalog.DatasetTable, "hive", "sales", "orders")
	put(KindTrino, "warehouse", catalog.DatasetView, "hive", "sales", "daily_orders")
	put(KindTrino, "warehouse", catalog.DatasetTable, "hive", "tmp", "with.dot")
	put(KindTrino, "warehouse", catalog.DatasetTable, "hive", "old", "gone")
	put(KindTrino, "warehouse", catalog.DatasetRegisteredTable, "hive", "uploads", "list")
	put(KindTrino, "other", catalog.DatasetTable, "pg", "public", "orders")
	put(KindAPI, "shop", catalog.DatasetAPIOperation, "listOrders")
	put(KindAPI, "shop", catalog.DatasetAPIOperation, "admin", "listOrders")
	put(KindGraphQL, "gh", catalog.DatasetGraphQLOperation, "query", "viewer")
	put(KindGraphQL, "gh", catalog.DatasetGraphQLOperation, "mutation", "issues", "close")
	_, err := db.ExecContext(ctx, `UPDATE catalog_entities SET removed_at = now() WHERE name = 'gone'`)
	require.NoError(t, err)

	find := func(kind, name string, words ...string) []Part {
		t.Helper()
		out, total, err := s.Parts(ctx, ConnectionName{kind, name}, words)
		require.NoError(t, err)
		assert.Equal(t, len(out), total)
		return out
	}
	assert.Equal(t, []Part{
		{"hive", "catalog", 3},
		{"hive.sales", "schema", 2},
		{"hive.tmp", "schema", 1},
		{"hive.sales.daily_orders", "table", 1},
		{"hive.sales.orders", "table", 1},
		{"hive.tmp.with.dot", "table", 1},
	}, find(KindTrino, "warehouse"))
	assert.Equal(t, []Part{{"hive.sales.daily_orders", "table", 1}}, find(KindTrino, "warehouse", "SALES", "y_o"), "every word, and _ is a character")
	assert.Equal(t, []Part{}, find(KindTrino, "warehouse", "%z"))
	assert.Equal(t, []Part{{"admin", "description", 1}, {"listOrders", "operation", 1}, {"admin.listOrders", "operation", 1}}, find(KindAPI, "shop"))
	assert.Equal(t, []Part{
		{"mutation", "mutations", 1},
		{"query", "queries", 1},
		{"mutation.issues", "group", 1},
		{"query.viewer", "query", 1},
		{"mutation.issues.close", "mutation", 1},
	}, find(KindGraphQL, "gh"))

	// What the finder answers is what an exclusion leaves out.
	assert.True(t, ParseExclusions([]string{"hive.tmp.with.dot"}).Excludes("hive", "tmp", "with.dot"))

	kept, err := s.Kept(ctx, []ConnectionName{{KindTrino, "warehouse"}, {KindAPI, "shop"}, {KindAPI, "warehouse"}})
	require.NoError(t, err)
	assert.Equal(t, map[ConnectionName]int{{KindTrino, "warehouse"}: 3, {KindAPI, "shop"}: 2}, kept, "and nothing of a connection that was not asked for")
	kept, err = s.Kept(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, kept)
}

// Asking for one connection scans it with those of the same engine, and leaves
// the others and the time of the next scan of everything alone.
func TestScanOfOneConnection_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s, cat := NewStore(db), catalogstore.New(db)
	reader := trinoFixture()
	reader.conns = []Connection{
		{Instance: "warehouse", Bound: "Warehouse", Engine: "a"}, {Instance: "reports", Bound: "Warehouse", Engine: "a"}, {Instance: "apart", Bound: "Warehouse"},
	}
	l := NewLoop(New(cat, s, s, NewTrinoSource(reader)), s, db)

	state, err := s.State(ctx, time.Hour)
	require.NoError(t, err)
	assert.Nil(t, state.StartedAt)
	assert.WithinDuration(t, time.Now(), state.NextAt, time.Minute, "one that never ran is due")
	ran, err := l.lockedScan(ctx)
	require.NoError(t, err)
	require.True(t, ran)
	state, err = s.State(ctx, time.Hour)
	require.NoError(t, err)
	require.NotNil(t, state.FinishedAt)
	assert.Equal(t, state.StartedAt.Add(time.Hour), state.NextAt)
	assert.False(t, state.Everything)
	assert.Empty(t, state.Work)

	when := func() map[string]time.Time {
		t.Helper()
		out := map[string]time.Time{}
		all, err := s.Outcomes(ctx)
		require.NoError(t, err)
		for _, o := range all {
			assert.Empty(t, o.Error)
			out[o.Connection] = o.StartedAt
		}
		return out
	}
	before := when()
	require.Len(t, before, 3)

	require.ErrorIs(t, l.ScanOne(ctx, ConnectionName{KindAPI, "warehouse"}, "root@example.com"), ErrNoConnection)
	require.NoError(t, l.ScanOne(ctx, ConnectionName{KindTrino, "reports"}, "root@example.com"))
	waiting, err := s.State(ctx, time.Hour)
	require.NoError(t, err)
	assert.Equal(t, map[ConnectionName]bool{{KindTrino, "reports"}: false}, waiting.Work, "the one that is none was not noted")
	ran, err = l.lockedScan(ctx)
	require.NoError(t, err)
	assert.False(t, ran, "not a scan of everything")
	after := when()
	assert.True(t, after["reports"].After(before["reports"]))
	assert.True(t, after["warehouse"].After(before["warehouse"]), "it is on the same engine")
	assert.Equal(t, before["apart"], after["apart"])
	served, err := s.State(ctx, time.Hour)
	require.NoError(t, err)
	assert.Empty(t, served.Work)
	assert.Equal(t, state.NextAt, served.NextAt)

	// Asked for everything, the next one is due now.
	require.NoError(t, l.ScanNow(ctx, "root@example.com"))
	due, err := s.State(ctx, time.Hour)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), due.NextAt, time.Minute)
}
