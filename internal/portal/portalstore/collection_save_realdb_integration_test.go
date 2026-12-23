//go:build integration

package portalstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestCollectionSave_RealDB: a save whose sections PostgreSQL refuses leaves
// the name, the config and the sections as they were (#3552); the same save
// without the refused part then finishes.
func TestCollectionSave_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	assets := &postgresAssetStore{db: db}
	store, ok := NewPostgresCollectionStore(db, nil).(*postgresCollectionStore)
	require.True(t, ok)
	require.NoError(t, assets.Insert(ctx, newStampAsset("save-a1", "asset one")))
	coll := portaldomain.Collection{
		ID: "coll-save", OwnerID: stampOwner, OwnerEmail: "u@example.com",
		Name: "Before", Description: "kept", Config: portaldomain.CollectionConfig{ThumbnailSize: "small"},
	}
	require.NoError(t, store.Insert(ctx, coll))
	require.NoError(t, store.SetSections(ctx, coll.ID, []portaldomain.CollectionSection{{ID: "sv-old", Title: "Old"}}))

	edit := portaldomain.CollectionEdit{
		Name: "After", Description: "new", Config: &portaldomain.CollectionConfig{ThumbnailSize: "large"},
		Sections: []portaldomain.CollectionSection{
			{ID: "sv-new", Title: "New", Items: []portaldomain.CollectionItem{{ID: "sv-i1", AssetID: "no-such-asset"}}},
		},
	}
	require.Error(t, store.Save(ctx, coll.ID, edit))
	got, err := store.Get(ctx, coll.ID)
	require.NoError(t, err)
	assert.Equal(t, "Before", got.Name)
	assert.Equal(t, "kept", got.Description)
	assert.Equal(t, "small", got.Config.ThumbnailSize)
	require.Len(t, got.Sections, 1)
	assert.Equal(t, "Old", got.Sections[0].Title)

	edit.Sections[0].Items[0].AssetID = "save-a1"
	require.NoError(t, store.Save(ctx, coll.ID, edit))
	got, err = store.Get(ctx, coll.ID)
	require.NoError(t, err)
	assert.Equal(t, "After", got.Name)
	assert.Equal(t, "large", got.Config.ThumbnailSize)
	require.Len(t, got.Sections, 1)
	assert.Equal(t, []string{"save-a1"}, itemAssets(got.Sections[0]))
}
