//go:build integration

package portalstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestThumbnailClaim_RealDB_TheTileFollowsTheServedVersion holds #2510: an
// asset readers are served at a published version is owed a tile of that
// version, not of its newest, and a release's pin wins over both.
func TestThumbnailClaim_RealDB_TheTileFollowsTheServedVersion(t *testing.T) {
	db := testdb.New(t)
	store := &postgresAssetStore{db: db}
	ctx := context.Background()

	seedPendingAsset(t, db, store, "asset_published_drawn", "text/html", 100, 5, current(3))
	seedPendingAsset(t, db, store, "asset_published_stale", "text/html", 100, 5, current(5))
	seedPendingAsset(t, db, store, "asset_published_newest", "text/html", 100, 5, current(5))
	seedPendingAsset(t, db, store, "asset_released", "text/html", 100, 5, current(3))
	for id, published := range map[string]int{
		"asset_published_drawn": 3, "asset_published_stale": 3, "asset_published_newest": 5, "asset_released": 3,
	} {
		_, err := db.ExecContext(ctx, `UPDATE portal_assets SET published_version = $1 WHERE id = $2`, published, id)
		require.NoError(t, err)
	}
	_, err := db.ExecContext(ctx, `UPDATE portal_assets SET released_version = 4 WHERE id = 'asset_released'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE portal_assets SET thumbnail_due_at = now()`)
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"asset_published_stale", "asset_released"}, pendingIDs(t, store),
		"a tile of the newest is redrawn from the published version, and a release's version wins")

	got, err := store.Get(ctx, "asset_published_drawn")
	require.NoError(t, err)
	assert.Equal(t, 3, got.PublishedVersion, "the published version is read back")
}
