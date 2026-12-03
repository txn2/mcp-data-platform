//go:build integration

package portalversions

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestAssetVersionPrune_RealDB_KeepsThePublishedVersion holds #2510: the
// version readers are served is never pruned, however many versions the
// owner saves after it; the cap applies to the rest.
func TestAssetVersionPrune_RealDB_KeepsThePublishedVersion(t *testing.T) {
	db := testdb.New(t)
	objects := &recordingDeleter{}
	store := NewPostgres(db, objects, intPtr(3), nil)
	id := seedAsset(t, db, nil)
	writeVersion(t, store, id, 2)
	_, err := db.ExecContext(context.Background(), `UPDATE portal_assets SET published_version = 2 WHERE id = $1`, id)
	require.NoError(t, err)

	for n := 3; n <= 8; n++ {
		writeVersion(t, store, id, n)
	}

	assert.Equal(t, []int{2, 6, 7, 8}, liveVersions(t, db, id),
		"the published version stays beside the newest 3")
	assert.NotContains(t, objects.keys(), "portal-assets/"+versionKey(id, 2),
		"the published version's content is not deleted")
}
