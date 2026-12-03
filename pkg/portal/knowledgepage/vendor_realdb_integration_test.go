//go:build integration

package knowledgepage

// Real-Postgres tests for vendor pages (#2880): migration 000278's
// vendor_catalog column, the per-catalog reconcile and prune, hide and
// restore, the release prune leaving vendor pages alone, and the per-caller
// scope on every read.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestVendorPages_RealDB(t *testing.T) {
	store := &postgresStore{db: testdb.New(t)}
	ctx := context.Background()
	t.Cleanup(func() { SetVendorScope(nil) })

	pages := []VendorPage{
		{Slug: "overview", Title: "When to use Vectorline", Body: "Use it for batches.", Tags: []string{"embeddings"}},
		{Slug: "limits", Title: "Vectorline limits", Body: "Up to 64 inputs."},
	}
	stats, err := store.ReconcileVendor(ctx, "vectorline", pages)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"overview", "limits"}, stats.Created)

	page, err := store.GetBySlug(ctx, "vectorline/limits")
	require.NoError(t, err)
	assert.True(t, page.Builtin)
	assert.Equal(t, "vectorline", page.VendorCatalog)
	assert.Equal(t, "catalog:vectorline", page.CreatedBy, "the catalog is the author")

	title := "Mine"
	require.ErrorIs(t, store.Update(ctx, page.ID, Update{Title: &title, UpdatedBy: "a@example.com"}), ErrBuiltinReadOnly)

	// A release's reconcile leaves vendor pages alone.
	_, err = store.ReconcileBuiltins(ctx, []BuiltinPage{{Slug: "platform-x", Title: "X", Body: "x"}})
	require.NoError(t, err)
	_, err = store.GetBySlug(ctx, "vectorline/limits")
	require.NoError(t, err, "a release prune must not retire a vendor page")

	// Unchanged: no version. Changed: a new version authored by the catalog.
	stats, err = store.ReconcileVendor(ctx, "vectorline", pages)
	require.NoError(t, err)
	assert.Empty(t, stats.Created)
	assert.Empty(t, stats.Updated)
	pages[1].Body = "Up to 96 inputs."
	stats, err = store.ReconcileVendor(ctx, "vectorline", pages)
	require.NoError(t, err)
	assert.Equal(t, []string{"limits"}, stats.Updated)
	v2, err := store.GetVersion(ctx, page.ID, 2)
	require.NoError(t, err)
	assert.Equal(t, "catalog:vectorline", v2.CreatedBy)
	assert.Equal(t, "Up to 96 inputs.", v2.Body)

	// Hidden stays hidden across an import; Restore brings it back.
	hidden, err := store.HideVendorPage(ctx, "vectorline", "overview")
	require.NoError(t, err)
	assert.True(t, hidden)
	pages[0].Body = "Use it for large batches."
	stats, err = store.ReconcileVendor(ctx, "vectorline", pages)
	require.NoError(t, err)
	assert.Equal(t, []string{"overview"}, stats.Updated, "a hidden page keeps taking the vendor's versions")
	_, err = store.GetBySlug(ctx, "vectorline/overview")
	require.ErrorIs(t, err, ErrNotFound)
	states, err := store.VendorPages(ctx, "vectorline")
	require.NoError(t, err)
	require.Len(t, states, 2)
	assert.Equal(t, "limits", states[0].Slug)
	assert.True(t, states[1].Hidden)
	restored, err := store.RestoreVendorPage(ctx, "vectorline", "overview")
	require.NoError(t, err)
	assert.True(t, restored)
	back, err := store.GetBySlug(ctx, "vectorline/overview")
	require.NoError(t, err)
	assert.Equal(t, "Use it for large batches.", back.Body, "Restore brings back what the vendor serves now")

	// Removed from the archive: leaves reads, history kept.
	stats, err = store.ReconcileVendor(ctx, "vectorline", pages[:1])
	require.NoError(t, err)
	assert.Equal(t, []string{"Vectorline limits"}, stats.Removed)
	_, err = store.GetBySlug(ctx, "vectorline/limits")
	require.ErrorIs(t, err, ErrNotFound)
	versions, _, err := store.ListVersions(ctx, page.ID, 10, 0)
	require.NoError(t, err)
	assert.Len(t, versions, 2, "a removed page keeps its history")

	// A caller whose persona reaches no trusted connection sees none of it.
	SetVendorScope(func(context.Context) VendorAccess { return VendorAccess{Catalogs: []string{"other"}} })
	_, err = store.GetBySlug(ctx, "vectorline/overview")
	require.ErrorIs(t, err, ErrNotFound)
	list, total, err := store.List(ctx, Filter{Limit: 50})
	require.NoError(t, err)
	for _, p := range list {
		assert.Empty(t, p.VendorCatalog)
	}
	assert.Equal(t, len(list), total)
	found, err := store.Search(ctx, SearchQuery{QueryText: "batches", Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, found)
	SetVendorScope(func(context.Context) VendorAccess { return VendorAccess{Catalogs: []string{"vectorline"}} })
	found, err = store.Search(ctx, SearchQuery{QueryText: "batches", Limit: 10})
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "vectorline/overview", found[0].Page.Slug)
}
