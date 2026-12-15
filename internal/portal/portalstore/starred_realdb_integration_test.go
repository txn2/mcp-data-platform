//go:build integration

package portalstore_test

// Real-Postgres proof of the starred filter (#3073): it keeps the assets the
// named person starred that they can still open, combines with the other
// filters, ranks and counts the same way, and one person's stars never narrow
// another's listing.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// star stars an asset for a person, as the favorites route writes it.
func (f *reachFixture) star(t *testing.T, userKey, assetID string) {
	t.Helper()
	_, err := f.db.ExecContext(context.Background(),
		`INSERT INTO portal_favorites (user_id, target_type, target_id) VALUES ($1, 'asset', $2)`, userKey, assetID)
	require.NoError(t, err)
}

func TestStarred_RealDB_KeepsOnlyTheCallersOwnReachableStars(t *testing.T) {
	f := newReachFixture(t)
	f.seed(t)
	ctx := context.Background()
	f.star(t, reachUserID, "own_by_id")
	f.star(t, reachUserID, "persona")
	f.star(t, reachUserID, "unshared") // starred, then no longer reachable
	f.star(t, otherID, "direct_user")  // someone else's star

	got, total := listIDs(t, f, portaldomain.AssetFilter{Reach: reachOf(portaldomain.ScopeAll), StarredBy: reachUserID})
	assert.Equal(t, []string{"own_by_id", "persona"}, got, "the caller's stars they can open, and nobody else's")
	assert.Equal(t, 2, total)

	got, _ = listIDs(t, f, portaldomain.AssetFilter{Reach: reachOf(portaldomain.ScopeShared), StarredBy: reachUserID, Tags: []string{"finance"}})
	assert.Equal(t, []string{"persona"}, got, "starred combines with scope and tag")

	got, _ = listIDs(t, f, portaldomain.AssetFilter{Reach: reachOf(portaldomain.ScopeAll)})
	assert.Equal(t, reachAll, got, "without the filter another person's star narrows nothing")

	searcher := f.assets.(portaldomain.ReachSearcher)
	scored, n, err := searcher.SearchReach(ctx, portaldomain.RankedAssetQuery{
		QueryText: "quarterly revenue", Reach: reachOf(portaldomain.ScopeAll), StarredBy: reachUserID, Limit: 50,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Len(t, scored, 2)

	facets, err := f.assets.(portaldomain.AssetFaceter).AssetFacets(ctx, portaldomain.AssetFilter{Reach: reachOf(portaldomain.ScopeAll), StarredBy: reachUserID})
	require.NoError(t, err)
	assert.Equal(t, []portaldomain.FacetCount{{Value: "finance", Count: 1}, {Value: "mine", Count: 1}}, facets.Tags, "facets count only the starred rows")

	reader := f.assets.(portaldomain.StarReader)
	ids, err := reader.StarredAmong(ctx, reachUserID, []string{"own_by_id", "direct_user", "persona"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"own_by_id", "persona"}, ids)
	ids, err = reader.StarredAmong(ctx, otherID, []string{"own_by_id", "persona"})
	require.NoError(t, err)
	assert.Equal(t, []string{}, ids, "a page reads only the asking person's stars")
}
