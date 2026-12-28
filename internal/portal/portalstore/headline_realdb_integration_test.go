//go:build integration

package portalstore

import (
	"testing"

	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// An asset or a collection named for the query ranks above one that mentions
// it, beside a similarity that is the same for all, and somebody else's record
// is neither returned nor counted in how rare a word is (#3188).
func TestSearch_RealDB_TheNameCountsOverTheDescription(t *testing.T) {
	db := testdb.New(t)
	assets, collections := &postgresAssetStore{db: db}, &postgresCollectionStore{db: db}
	vector := make([]float32, 768)
	vector[0] = 1
	for _, r := range []struct{ id, owner, name, description string }{
		{"named", realdbOwner, "Quillmark rollout", "Dates for each office."},
		{"mention", realdbOwner, "Requests by month", "Each extension asked for, from the log Quillmark writes to."},
		{"other", realdbOwner, "Payroll", "People."},
		{"theirs", "u-2", "Quillmark extension", "The extension."},
	} {
		require.NoError(t, assets.Insert(t.Context(), portaldomain.Asset{
			ID: r.id, OwnerID: r.owner, OwnerEmail: r.owner + "@example.com", Name: r.name, Description: r.description,
			ContentType: "text/html", S3Bucket: "portal-assets", S3Key: r.id, Tags: []string{}, CurrentVersion: 1,
		}))
		require.NoError(t, collections.Insert(t.Context(), portaldomain.Collection{
			ID: r.id, OwnerID: r.owner, OwnerEmail: r.owner + "@example.com", Name: r.name, Description: r.description,
		}))
	}
	for _, table := range []string{"portal_assets", "portal_collections"} {
		_, err := db.Exec(`UPDATE `+table+` SET embedding = $1`, pgvector.NewVector(vector))
		require.NoError(t, err)
	}

	for query, want := range map[string]float64{"quillmark": 1, "quillmark extension": 0.41421} {
		found, err := assets.SearchAssets(t.Context(), portaldomain.AssetSearchQuery{
			QueryText: query, Embedding: vector, Owner: portaldomain.NewAssetOwner(realdbOwner, ""), Limit: 10,
		})
		require.NoError(t, err)
		require.Len(t, found, 3, query)
		assert.Equal(t, "named", found[0].Asset.ID, query)
		assert.Equal(t, "mention", found[1].Asset.ID, query)
		assert.InDelta(t, 0.6+0.4*want, found[0].Score, 1e-4, query)
		assert.InDelta(t, 0.6+0.4/3, found[1].Score, 1e-4, query)
		assert.False(t, found[0].MeaningOnly || found[1].MeaningOnly, "%s: the words count in both (#3589)", query)
		assert.True(t, found[2].MeaningOnly, query)

		held, err := collections.SearchCollections(t.Context(), portaldomain.CollectionSearchQuery{QueryText: query, Embedding: vector, OwnerID: realdbOwner, Limit: 10})
		require.NoError(t, err)
		require.Len(t, held, 3, query)
		assert.Equal(t, "named", held[0].Collection.ID, query)
		assert.Equal(t, "mention", held[1].Collection.ID, query)
	}
}
