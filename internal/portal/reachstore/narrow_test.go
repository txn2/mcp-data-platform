package reachstore

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

func TestNarrowPredicatesRenderEachFilter(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := portaldomain.NewReach("u1", "a@example.com", "finance", portaldomain.ScopeMine)
	conds := NarrowPredicates(r, portaldomain.AssetNarrow{
		ContentTypes: []string{"text/csv"}, CollectionID: "c1",
		CreatedFrom: &at, CreatedTo: &at, UpdatedFrom: &at, UpdatedTo: &at,
		SourceConnection: "warehouse", SourceTarget: " Sales_Orders% ",
	})
	require.Len(t, conds, 7)
	all := make([]string, 0, len(conds))
	var args []any
	for _, c := range conds {
		q, a, err := c.ToSql()
		require.NoError(t, err)
		all = append(all, q)
		args = append(args, a...)
	}
	assert.Contains(t, all[0], "portal_assets.content_type = ANY(")
	assert.Contains(t, all[1], "portal_collection_items ci")
	assert.Contains(t, all[1], "portal_collections.owner_id = ?", "the collection must be one the reach opens")
	assert.NotContains(t, all[1], "NOT (", "the collection check spans the whole reach, whatever the listing's scope")
	assert.Equal(t, "portal_assets.created_at >= ?", all[2])
	assert.Equal(t, "portal_assets.updated_at < ?", all[5])
	assert.Contains(t, all[6], "portal_asset_sources s")
	assert.Contains(t, args, "warehouse")
	assert.Contains(t, args, "sales_orders%", "a target matches lowercased as written")
	assert.Contains(t, args, `%.sales\_orders\%`, "or by its dotted suffix, wildcards escaped")
	assert.Empty(t, NarrowPredicates(r, portaldomain.AssetNarrow{}))
}

// The administrator's every-owner listing (no reach) opens every live
// collection.
func TestCollectionMemberWithoutReach(t *testing.T) {
	q, args, err := collectionMember(nil, "c1").ToSql()
	require.NoError(t, err)
	assert.NotContains(t, q, "portal_shares")
	assert.Equal(t, []any{"c1"}, args)

	q, _, err = sourcePredicate("warehouse", "").ToSql()
	require.NoError(t, err)
	assert.NotContains(t, q, "s.target")
}

// A board's status column counts assets with no status as none.
func TestBuildStatusFacet(t *testing.T) {
	q := BuildStatusFacet("SELECT portal_assets.id FROM portal_assets")
	assert.Contains(t, q, "COALESCE(st.status, 'none')")
	assert.Contains(t, q, "LEFT JOIN portal_asset_status st ON st.asset_id = a.id")
}
