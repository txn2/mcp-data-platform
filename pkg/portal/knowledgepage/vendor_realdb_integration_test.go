//go:build integration

package knowledgepage

// Real-Postgres tests for vendor pages (#2880): migration 000278's
// vendor_catalog column, the per-catalog reconcile and prune, hide and
// restore, the release prune leaving vendor pages alone, and the per-caller
// scope on every read.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestVendorPages_RealDB(t *testing.T) {
	store := &postgresStore{db: sharedtx.Over(testdb.New(t))}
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
	_, total, err := store.ListVersions(ctx, page.ID, 10, 0)
	require.NoError(t, err)
	assert.Zero(t, total, "the history of a deleted page is not read")
	var kept int
	require.NoError(t, store.db.QueryRowContext(ctx, `SELECT count(*) FROM portal_knowledge_page_versions WHERE page_id = $1`, page.ID).Scan(&kept))
	assert.Equal(t, 2, kept, "a removed page keeps its history")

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

// TestVendorPages_FollowTheirCatalog_RealDB pins #2889 (migration 000283): a
// deleted catalog's vendor pages are retired with it, a hidden one included,
// their versions kept; a catalog created later with the same id serves none
// of them, and its own import makes new pages rather than finding the old
// vendor's, hidden or not.
func TestVendorPages_FollowTheirCatalog_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := &postgresStore{db: sharedtx.Over(db)}
	ctx := context.Background()
	const catalog = "qa-vendor-2889"
	addCatalog := func() {
		t.Helper()
		_, err := db.ExecContext(ctx, `INSERT INTO api_catalogs (id, name, version, display_name) VALUES ($1, $1, '1', $1)`, catalog)
		require.NoError(t, err)
	}
	addCatalog()
	_, err := store.ReconcileVendor(ctx, catalog, []VendorPage{
		{Slug: "overview", Title: "Old vendor overview", Body: "old"},
		{Slug: "limits", Title: "Old vendor limits", Body: "old"},
	})
	require.NoError(t, err)
	old, err := store.GetBySlug(ctx, catalog+"/overview")
	require.NoError(t, err)
	_, err = store.HideVendorPage(ctx, catalog, "limits")
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `DELETE FROM api_catalogs WHERE id = $1`, catalog)
	require.NoError(t, err)

	_, err = store.GetBySlug(ctx, catalog+"/overview")
	require.ErrorIs(t, err, ErrNotFound, "a deleted catalog's page is retired")
	states, err := store.VendorPages(ctx, catalog)
	require.NoError(t, err)
	assert.Empty(t, states, "no page of the deleted catalog keeps its slug, a hidden one included")
	v1, err := store.GetVersion(ctx, old.ID, 1)
	require.NoError(t, err, "a retired page keeps its history")
	assert.Equal(t, "old", v1.Body)

	addCatalog()
	_, err = store.GetBySlug(ctx, catalog+"/overview")
	require.ErrorIs(t, err, ErrNotFound, "a catalog created with the same id serves none of the old pages")
	stats, err := store.ReconcileVendor(ctx, catalog, []VendorPage{{Slug: "limits", Title: "New vendor limits", Body: "new"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"limits"}, stats.Created, "the new catalog's import makes a new page, not the old hidden one")
	page, err := store.GetBySlug(ctx, catalog+"/limits")
	require.NoError(t, err)
	assert.Equal(t, "new", page.Body)
	assert.NotEqual(t, old.ID, page.ID)
}

// TestVendorPages_LeftBehindAreRetired_RealDB pins migration 000283's cleanup
// statement: a page whose catalog no longer exists is retired, and a page of a
// catalog that does is left alone.
func TestVendorPages_LeftBehindAreRetired_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := &postgresStore{db: sharedtx.Over(db)}
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO api_catalogs (id, name, version, display_name) VALUES ('kept-2889', 'kept-2889', '1', 'k')`)
	require.NoError(t, err)
	for _, c := range []string{"kept-2889", "gone-2889"} {
		_, err = store.ReconcileVendor(ctx, c, []VendorPage{{Slug: "overview", Title: c, Body: c}})
		require.NoError(t, err)
	}
	cleanup, err := migrationStatement("000283_vendor_pages_follow_catalog.up.sql", "-- The pages a catalog deleted before this left behind.")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, cleanup)
	require.NoError(t, err)
	_, err = store.GetBySlug(ctx, "gone-2889/overview")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = store.GetBySlug(ctx, "kept-2889/overview")
	require.NoError(t, err)
}

// migrationStatement is the statement of a migration file that follows the
// comment line marker, read from the migrations directory.
func migrationStatement(file, marker string) (string, error) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "database", "migrate", "migrations", file))
	if err != nil {
		return "", err
	}
	_, after, found := strings.Cut(string(raw), marker)
	if !found {
		return "", errors.New(file + " holds no " + marker)
	}
	return after, nil
}
