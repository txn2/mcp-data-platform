package knowledge

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// retiredOrders is the orders table's entry on a connection that stopped
// seeing it.
var retiredOrders = catalog.DatasetRef("trino", "analytics", "hive", "sales", "orders")

// followOrders answers for retiredOrders with the warehouse's entry, or a
// withheld one when reach does not allow that.
type followOrders struct{ store *fakeCatalog }

func (f followOrders) Current(ctx context.Context, ref catalog.Ref, reach func(string) bool) (*catalog.Dataset, *semantic.RetiredCopy, error) {
	if ref.String() != retiredOrders.String() {
		d, err := f.store.GetDataset(ctx, ref)
		return d, nil, err
	}
	rc := &semantic.RetiredCopy{Reference: ref.String(), RetiredAt: time.Unix(0, 0), Note: "This copy was retired."}
	if !reach(nativeOrders.String()) {
		rc.Withheld = true
		return &catalog.Dataset{Reference: ref.String(), Ref: ref, Name: "orders", Type: catalog.DatasetTable, Columns: []catalog.Column{{Name: "amount"}}}, rc, nil
	}
	rc.LiveReference = nativeOrders.String()
	d, err := f.store.GetDataset(ctx, nativeOrders)
	if err != nil {
		return nil, nil, err
	}
	live := *d
	live.Ref = nativeOrders
	return &live, rc, nil
}

type availableEverywhere struct{ asked []string }

func (a *availableEverywhere) GetTableAvailability(_ context.Context, urn string) (*query.TableAvailability, error) {
	a.asked = append(a.asked, urn)
	return &query.TableAvailability{Available: true, Connection: "warehouse", QueryTable: "hive.sales.orders"}, nil
}

func copiesProvider() (*NativeCatalogProvider, *availableEverywhere) {
	store := nativeFixture()
	p := NewNativeCatalogProvider(store, nil)
	p.SetCopyFollower(followOrders{store})
	avail := &availableEverywhere{}
	p.SetAvailabilityResolver(avail)
	return p, avail
}

func TestFetchOfARetiredDatasetReturnsTheLiveOne(t *testing.T) {
	p, _ := copiesProvider()
	doc, _, err := p.Fetch(context.Background(), retiredOrders.String(), Caller{})
	require.NoError(t, err)
	assert.Equal(t, nativeOrders.String(), doc.Reference)
	assert.Equal(t, []string{nativeOrders.String()}, doc.EntityURNs)
	assert.Equal(t, "This copy was retired.", doc.Note)
	content, ok := doc.Content.(datasetDocument)
	require.True(t, ok)
	assert.Equal(t, retiredOrders.String(), content.RetiredCopy.Reference)

	doc, _, err = p.Fetch(context.Background(), catalog.ColumnRef(retiredOrders, "amount").String(), Caller{})
	require.NoError(t, err)
	assert.Equal(t, catalog.ColumnRef(nativeOrders, "amount").String(), doc.Reference)
	assert.Equal(t, "USD total.", doc.Body)
	assert.Equal(t, "This copy was retired.", doc.Note)
}

func TestFetchOfARetiredDatasetNamesNoUnreachableConnection(t *testing.T) {
	p, avail := copiesProvider()
	caller, _ := scopedCaller(stubScope{allowed: map[string]bool{"analytics": true}})
	for _, ref := range []string{retiredOrders.String(), catalog.ColumnRef(retiredOrders, "amount").String()} {
		doc, owned, err := p.Fetch(context.Background(), ref, caller)
		require.True(t, owned)
		require.NoError(t, err)
		raw, err := json.Marshal(doc)
		require.NoError(t, err)
		assert.Contains(t, string(raw), "This copy was retired.")
		assert.NotContains(t, string(raw), "warehouse")
		assert.NotContains(t, string(raw), "USD total.")
		assert.Empty(t, doc.Body)
	}
	assert.Empty(t, avail.asked, "where the table can be queried is not asked")
}
