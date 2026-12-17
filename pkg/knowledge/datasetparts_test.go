package knowledge

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// partsFetch fetches nativeOrders with include through the provider.
func partsFetch(t *testing.T, store CatalogReader, include ...string) (*Document, error) {
	t.Helper()
	ctx, err := WithDatasetParts(context.Background(), include)
	require.NoError(t, err)
	doc, _, err := NewNativeCatalogProvider(store, nil).Fetch(ctx, nativeOrders.String(), Caller{})
	return doc, err
}

func partsFixture() lineageCatalog {
	f := nativeFixture()
	d := f.datasets[nativeOrders.String()]
	d.Columns = append(d.Columns, catalog.Column{Name: "discount_pct", Aspects: catalog.Aspects{Description: "Share off list."}})
	d.Aspects.Tags = []string{"sales"}
	d.Aspects.Incidents = []catalog.Incident{{ID: "inc1", Title: "Late load"}}
	down := make([]catalog.Hop, 300)
	for i := range down {
		down[i] = catalog.Hop{Source: nativeOrders.String(), Target: fmt.Sprintf("mcp:resource:r%d", i), Depth: 1}
	}
	return lineageCatalog{fakeCatalog: f, hops: map[catalog.Direction][]catalog.Hop{catalog.Upstream: {}, catalog.Downstream: down}}
}

// include ["description", "columns:discount_pct"] returns the description and
// that one column and no lineage (#3111).
func TestFetchDatasetParts_DescriptionAndOneColumn(t *testing.T) {
	doc, err := partsFetch(t, partsFixture(), "description", "columns:discount_pct")
	require.NoError(t, err)
	m, ok := doc.Content.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Storefront orders.", m["description"])
	assert.Equal(t, "Storefront orders.", doc.Body)
	cols, ok := m["columns"].([]catalog.Column)
	require.True(t, ok)
	require.Len(t, cols, 1)
	assert.Equal(t, "discount_pct", cols[0].Name)
	for _, k := range []string{"upstream", "downstream", "tags", "incidents", "owners"} {
		assert.NotContains(t, m, k)
	}
	assert.Equal(t, []string{"description", "columns:discount_pct"}, m["include"])
}

// include ["lineage"] returns the edges, at most 200 each way with the totals;
// the whole record caps them the same way.
func TestFetchDatasetParts_LineageIsCapped(t *testing.T) {
	store := partsFixture()
	doc, err := partsFetch(t, store, "lineage")
	require.NoError(t, err)
	m, ok := doc.Content.(map[string]any)
	require.True(t, ok)
	assert.Len(t, m["downstream"], maxLineageEdges)
	assert.Equal(t, 300, m["downstream_total"])
	assert.Equal(t, 0, m["upstream_total"])
	assert.Empty(t, doc.Body)

	whole, _, err := NewNativeCatalogProvider(store, nil).Fetch(context.Background(), nativeOrders.String(), Caller{})
	require.NoError(t, err)
	d, ok := whole.Content.(datasetDocument)
	require.True(t, ok)
	assert.Len(t, d.Downstream, maxLineageEdges)
	assert.Equal(t, 300, d.DownstreamTotal)
}

func TestFetchDatasetParts_EveryPart(t *testing.T) {
	doc, err := partsFetch(t, partsFixture(), "columns", "incidents", "tags", "glossary", "owners", "tags")
	require.NoError(t, err)
	m, ok := doc.Content.(map[string]any)
	require.True(t, ok)
	assert.Len(t, m["columns"], 2)
	assert.Equal(t, []string{"sales"}, m["tags"])
	assert.Equal(t, []string{}, m["glossary_terms"])
	assert.Equal(t, []catalog.Owner{}, m["owners"])
	assert.Len(t, m["incidents"], 1)
	assert.Equal(t, []string{"columns", "incidents", "tags", "glossary", "owners"}, m["include"])
}

func TestFetchDatasetParts_Refusals(t *testing.T) {
	_, err := WithDatasetParts(context.Background(), []string{"description", "schema"})
	r, ok := AsRefused(err)
	require.True(t, ok)
	assert.Contains(t, r.Msg, `"schema"`)
	assert.Contains(t, r.Msg, "description, columns, incidents, tags, glossary, owners, lineage")
	_, err = WithDatasetParts(context.Background(), []string{"columns:"})
	assert.Error(t, err)

	_, err = partsFetch(t, partsFixture(), "columns:missing")
	r, ok = AsRefused(err)
	require.True(t, ok)
	assert.Contains(t, r.Msg, `no column "missing"`)

	ctx, err := WithDatasetParts(context.Background(), nil)
	require.NoError(t, err)
	assert.True(t, datasetPartsOf(ctx).whole())

	store := partsFixture()
	store.err = assert.AnError
	_, err = partsFetch(t, store, "lineage")
	assert.Error(t, err)
}

// A retired entry whose curation was withheld walks no lineage, and the
// document names the live entry.
func TestFetchDatasetParts_RetiredWithheld(t *testing.T) {
	p := NewNativeCatalogProvider(partsFixture(), nil)
	ctx, _ := WithDatasetParts(context.Background(), []string{"lineage"})
	d := partsFixture().datasets[nativeOrders.String()]
	doc, err := p.datasetDoc(ctx, d, &semantic.RetiredCopy{Withheld: true, Note: "retired"}, Caller{})
	require.NoError(t, err)
	m, ok := doc.Content.(map[string]any)
	require.True(t, ok)
	assert.Empty(t, m["downstream"])
	assert.NotNil(t, m["retired_copy"])
	assert.Equal(t, "retired", doc.Note)
}
