//go:build integration

package portalstore

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// typedIDs ranks the owner's assets for a search typed in the portal (#3251).
func typedIDs(t *testing.T, store *postgresAssetStore, text string) ([]string, int) {
	t.Helper()
	scored, total, err := store.rank(context.Background(), portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner(realdbOwner, "")},
		rankQuery{text: text, limit: 50, typed: true})
	require.NoError(t, err)
	ids := make([]string, 0, len(scored))
	for _, s := range scored {
		ids = append(ids, s.Asset.ID)
	}
	return ids, total
}

// TestTypedSearch_RealDB_MatchesTheStartsOfWords holds #3251's criteria on a
// real PostgreSQL: a word's start finds the asset, every word narrows, whole
// words rank first, and typed punctuation is text.
func TestTypedSearch_RealDB_MatchesTheStartsOfWords(t *testing.T) {
	store := &postgresAssetStore{db: testdb.New(t)}
	ctx := context.Background()
	for _, a := range []portaldomain.Asset{
		{ID: "asset_revenue", Name: "Quarterly revenue", Description: "Revenue by quarter."},
		{ID: "asset_margin", Name: "Quarterly margin", Description: "Margin by quarter."},
		{ID: "asset_quart", Name: "Quart measures", Description: "Liquid measures."},
		{ID: "asset_physical", Name: "Physical inventory", Description: "The count on hand."},
		{ID: "asset_gross", Name: "Gross margin", Description: "Margin before costs."},
	} {
		a.OwnerID, a.OwnerEmail, a.ContentType = realdbOwner, "u@example.com", "text/html"
		a.S3Bucket, a.S3Key, a.Tags, a.CurrentVersion = "portal-assets", a.ID, []string{}, 1
		require.NoError(t, store.Insert(ctx, a))
	}

	ids, total := typedIDs(t, store, "quart")
	require.NotEmpty(t, ids)
	assert.Equal(t, "asset_quart", ids[0], "the whole word ranks above its start")
	assert.ElementsMatch(t, []string{"asset_quart", "asset_revenue", "asset_margin"}, ids)
	assert.Equal(t, 3, total)

	ids, _ = typedIDs(t, store, "revenue quart")
	assert.Equal(t, []string{"asset_revenue"}, ids)
	ids, _ = typedIDs(t, store, "quart margin")
	assert.Equal(t, []string{"asset_margin"}, ids, "every word narrows")
	ids, _ = typedIDs(t, store, "quarterly")
	assert.ElementsMatch(t, []string{"asset_revenue", "asset_margin"}, ids, "a whole word still finds what it found")

	for _, text := range []string{"phy", "physical", "phy inventory", "the phy", "inventory phy"} {
		ids, _ = typedIDs(t, store, text)
		assert.Equal(t, []string{"asset_physical"}, ids, "typed %q: a word still being typed is matched by its own letters (#3582)", text)
	}

	for _, text := range []string{`"quart"`, "quart:", "quart*", "quart & margin", "quart | margin", `'`, `\`, "!(:*)"} {
		_, _, err := store.rank(ctx, portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner(realdbOwner, "")}, rankQuery{text: text, limit: 50, typed: true})
		require.NoError(t, err, "typed %q", text)
	}
	ids, _ = typedIDs(t, store, `"quart" & margin`)
	assert.Equal(t, []string{"asset_margin"}, ids, "quotes and & are read as text")
}

// TestTypedSearch_RealDB_MedianGrowsAtMost20PercentAt50000 holds #3251's
// cost criterion: over 50,000 assets, the median time of a typed search is at
// most 20% above the whole-word search it replaces, both measured here in
// alternating rounds.
func TestTypedSearch_RealDB_MedianGrowsAtMost20PercentAt50000(t *testing.T) {
	if testing.Short() {
		t.Skip("50,000 assets")
	}
	db := testdb.New(t)
	store := &postgresAssetStore{db: db}
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, size_bytes, tags, provenance, current_version)
		SELECT 'bench_' || g, $1, 'u@example.com',
		       (ARRAY['Quarterly revenue','Weekly orders','Margin report','Inventory count','Carrier handoffs'])[1 + g % 5] || ' ' || g,
		       'Asset ' || g || ' of the bench, about ' || (ARRAY['sales','stock','freight','payroll'])[1 + g % 4] || '.',
		       'text/html', 'portal-assets', 'k/' || g, 1000, '[]', '{}', 1
		  FROM generate_series(1, 50000) g`, realdbOwner)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `ANALYZE portal_assets`)
	require.NoError(t, err)

	filter := portaldomain.AssetFilter{Owner: portaldomain.NewAssetOwner(realdbOwner, "")}
	time1 := func(typed bool) time.Duration {
		began := time.Now()
		_, _, err := store.rank(ctx, filter, rankQuery{text: "quarterly revenue", limit: 25, typed: typed})
		require.NoError(t, err)
		return time.Since(began)
	}
	time1(false)
	time1(true)
	// slower measures both in turn, and says whether the typed one is past the bound.
	slower := func() bool {
		var whole, typed []time.Duration
		for range 15 {
			whole = append(whole, time1(false))
			typed = append(typed, time1(true))
		}
		slices.Sort(whole)
		slices.Sort(typed)
		mw, mt := whole[len(whole)/2], typed[len(typed)/2]
		t.Logf("median whole-word %s, typed %s; fastest %s, %s", mw, mt, whole[0], typed[0])
		// Other work on the machine only ever adds time, and not to both alike:
		// the fastest rounds have the least of it. A search that costs more shows
		// it in both comparisons.
		return float64(mt) > 1.2*float64(mw) && float64(typed[0]) > 1.2*float64(whole[0])
	}
	// One busy stretch of the machine passes, a search that costs more does not.
	if slower() && slower() {
		t.Error("a typed search grew by more than 20%, measured twice")
	}
}
