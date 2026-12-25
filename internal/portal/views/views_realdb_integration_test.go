//go:build integration

package views_test

// Real-Postgres proof that a view is run for the person opening it (#2505):
// a view shared with a persona shows a member the matching assets they can
// open and never an asset that matches the filters but is its owner's alone,
// counts only those, keeps itself current as matching assets are saved, finds
// assets by the table their provenance names, and leaves a guest out of a
// share to everyone signed in.

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetsources"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	ownerID    = "owner-1"
	ownerEmail = "owner@example.com"
	memberID   = "member-1"
	member     = "member@example.com"
)

type fixture struct {
	db     *sql.DB
	assets portaldomain.AssetStore
	shares portaldomain.ShareStore
	store  *views.Store
	runner *views.Runner
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testdb.New(t)
	assets := portalstore.NewPostgresAssetStore(db, nil)
	return &fixture{
		db: db, assets: assets, shares: portalstore.NewPostgresShareStore(db),
		store: views.New(db), runner: &views.Runner{Assets: assets},
	}
}

func (f *fixture) asset(t *testing.T, id, status string, prov portaldomain.Provenance, tags ...string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, f.assets.Insert(ctx, portaldomain.Asset{
		ID: id, OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "asset " + id, ContentType: "text/html",
		S3Bucket: "portal-assets", S3Key: id, Tags: tags, CurrentVersion: 1, Provenance: prov,
	}))
	if status != "" {
		_, err := f.db.ExecContext(ctx, `INSERT INTO portal_asset_status (asset_id, status, set_by) VALUES ($1, $2, $3)`, id, status, ownerEmail)
		require.NoError(t, err)
	}
}

func (f *fixture) shareWithFinance(t *testing.T, assetID string) {
	t.Helper()
	require.NoError(t, f.shares.Insert(context.Background(), &portaldomain.Share{
		ID: "sh-" + assetID, AssetID: assetID, SharedWithPersona: "finance", Permission: portaldomain.PermissionViewer,
		Token: "tok-" + assetID, CreatedBy: ownerEmail,
	}))
}

func ids(res *views.Result) []string {
	out := []string{}
	for i := range res.Assets {
		out = append(out, res.Assets[i].ID)
	}
	return out
}

func memberReach() *portaldomain.Reach {
	return portaldomain.NewReach(memberID, member, "finance", portaldomain.ScopeAll)
}

func TestViewRunsWithTheOpenersReach_RealDB(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.asset(t, "shared-match", "deprecated", portaldomain.Provenance{}, "q4")
	f.shareWithFinance(t, "shared-match")
	f.asset(t, "private-match", "deprecated", portaldomain.Provenance{}, "q4")
	f.asset(t, "shared-other", "published", portaldomain.Provenance{}, "q4")
	f.shareWithFinance(t, "shared-other")

	v := &views.View{
		OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "Deprecated Q4", Layout: views.LayoutBoardStatus,
		Filters: views.Filters{Tags: []string{"q4"}, Status: "deprecated"},
	}
	require.NoError(t, f.store.Create(ctx, v))
	require.NoError(t, f.store.AddShare(ctx, &views.Share{ViewID: v.ID, SharedWithPersona: "finance", CreatedBy: ownerEmail}))

	// The member opens it and sees the matching asset they can open, never
	// the owner's private one that matches the same filters.
	opened, err := f.store.Get(ctx, memberReach(), v.ID)
	require.NoError(t, err)
	assert.Equal(t, views.PermissionViewer, opened.Permission)
	assert.Nil(t, opened.Shares, "a member is not told who else the view reaches")
	owned, err := f.store.List(ctx, portaldomain.NewReach(ownerID, ownerEmail, "", portaldomain.ScopeAll))
	require.NoError(t, err)
	require.Len(t, owned, 1)
	require.Len(t, owned[0].Shares, 1, "the owner's list says who the view reaches")
	assert.Equal(t, "finance", owned[0].Shares[0].SharedWithPersona)
	assert.False(t, owned[0].Shares[0].CreatedAt.IsZero())
	res, err := f.runner.Run(ctx, opened, memberReach(), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"shared-match"}, ids(res))
	assert.Equal(t, 1, res.Total)
	assert.Equal(t, []portaldomain.FacetCount{{Value: "deprecated", Count: 1}}, res.Groups.Statuses, "counts cover only what the member can open")

	// The owner sees both.
	ownerReach := portaldomain.NewReach(ownerID, ownerEmail, "", portaldomain.ScopeAll)
	res, err = f.runner.Run(ctx, opened, ownerReach, 0, 0)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"shared-match", "private-match"}, ids(res))

	// A new matching asset appears without editing the view.
	f.asset(t, "later-match", "deprecated", portaldomain.Provenance{}, "q4")
	f.shareWithFinance(t, "later-match")
	res, err = f.runner.Run(ctx, opened, memberReach(), 0, 0)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"shared-match", "later-match"}, ids(res))

	// Someone the view is not shared with cannot open it.
	_, err = f.store.Get(ctx, portaldomain.NewReach("stranger", "stranger@example.com", "sales", portaldomain.ScopeAll), v.ID)
	assert.ErrorIs(t, err, views.ErrNotFound)
}

func TestEveryoneLeavesOutGuests_RealDB(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	v := &views.View{OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "For everyone"}
	require.NoError(t, f.store.Create(ctx, v))
	require.NoError(t, f.store.AddShare(ctx, &views.Share{ViewID: v.ID, Everyone: true, Permission: views.PermissionEditor, CreatedBy: ownerEmail}))

	person := portaldomain.NewReach("p1", "p1@example.com", "sales", portaldomain.ScopeAll)
	got, err := f.store.Get(ctx, person, v.ID)
	require.NoError(t, err)
	assert.Equal(t, views.PermissionEditor, got.Permission)

	guest := portaldomain.NewReach("g1", "guest@client.example", "client-a", portaldomain.ScopeAll)
	guest.External = true
	_, err = f.store.Get(ctx, guest, v.ID)
	assert.ErrorIs(t, err, views.ErrNotFound, "everyone signed in leaves out an external persona")

	// A guest named by persona opens it, as a viewer.
	require.NoError(t, f.store.AddShare(ctx, &views.Share{ViewID: v.ID, SharedWithPersona: "client-a", Permission: views.PermissionEditor, CreatedBy: ownerEmail}))
	got, err = f.store.Get(ctx, guest, v.ID)
	require.NoError(t, err)
	assert.Equal(t, views.PermissionViewer, got.Permission)
	list, err := f.store.List(ctx, guest)
	require.NoError(t, err)
	assert.Len(t, list, 1)

	// Sharing an audience again replaces it; revoking it closes the view.
	shares, err := f.store.Shares(ctx, v.ID)
	require.NoError(t, err)
	require.Len(t, shares, 2)
	require.NoError(t, f.store.RevokeShare(ctx, v.ID, shares[1].ID))
	_, err = f.store.Get(ctx, guest, v.ID)
	assert.ErrorIs(t, err, views.ErrNotFound)

	require.NoError(t, f.store.Delete(ctx, v.ID))
	_, err = f.store.Get(ctx, person, v.ID)
	assert.ErrorIs(t, err, views.ErrNotFound)
}

func TestProvenanceFilterFindsTheTable_RealDB(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	orders := portaldomain.Provenance{Captures: []portaldomain.ProvenanceCapture{{Calls: []portaldomain.ProvenanceCall{
		{Kind: portaldomain.ProvenanceKindSQL, Connection: "warehouse", Statement: "SELECT * FROM hive.sales.orders"},
	}}}}
	customers := portaldomain.Provenance{Captures: []portaldomain.ProvenanceCapture{{Calls: []portaldomain.ProvenanceCall{
		{Kind: portaldomain.ProvenanceKindSQL, Connection: "warehouse", Statement: "SELECT * FROM hive.sales.customers"},
	}}}}
	f.asset(t, "from-orders", "", orders)
	f.asset(t, "from-customers", "", customers)
	f.asset(t, "no-provenance", "", portaldomain.Provenance{})
	ownerReach := portaldomain.NewReach(ownerID, ownerEmail, "", portaldomain.ScopeAll)

	for _, target := range []string{"hive.sales.orders", "sales.orders", "ORDERS"} {
		v := &views.View{Name: "n", Filters: views.Filters{AssetNarrow: portaldomain.AssetNarrow{SourceConnection: "warehouse", SourceTarget: target}}}
		require.NoError(t, v.Validate())
		res, err := f.runner.Run(ctx, v, ownerReach, 0, 0)
		require.NoError(t, err)
		assert.Equal(t, []string{"from-orders"}, ids(res), target)
	}

	// A capture appended later is recorded too.
	require.NoError(t, f.assets.AppendProvenanceCapture(ctx, "no-provenance", portaldomain.ProvenanceCapture{Calls: []portaldomain.ProvenanceCall{
		{Kind: portaldomain.ProvenanceKindSQL, Connection: "warehouse", Statement: "SELECT 1 FROM sales.orders"},
	}}))
	v := &views.View{Name: "n", Filters: views.Filters{AssetNarrow: portaldomain.AssetNarrow{SourceTarget: "sales.orders"}}}
	require.NoError(t, v.Validate())
	res, err := f.runner.Run(ctx, v, ownerReach, 0, 0)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"from-orders", "no-provenance"}, ids(res))

	// The backfill reads an asset whose sources were never recorded, and
	// leaves the recorded ones alone.
	_, err = f.db.ExecContext(ctx, `DELETE FROM portal_asset_sources WHERE asset_id = 'from-customers'`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `DELETE FROM portal_asset_sources_indexed WHERE asset_id = 'from-customers'`)
	require.NoError(t, err)
	n, err := assetsources.Backfill(ctx, f.db)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	n, err = assetsources.Backfill(ctx, f.db)
	require.NoError(t, err)
	assert.Zero(t, n, "a second pass changes nothing")
	v = &views.View{Name: "n", Filters: views.Filters{AssetNarrow: portaldomain.AssetNarrow{SourceTarget: "customers"}}}
	require.NoError(t, v.Validate())
	res, err = f.runner.Run(ctx, v, ownerReach, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"from-customers"}, ids(res))
}

// A collection filter matches only when the person opening the view can open
// the collection: naming another person's collection reveals nothing of what
// it holds, even assets the person can open.
func TestCollectionFilterNeedsTheCollection_RealDB(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.asset(t, "in-collection", "", portaldomain.Provenance{})
	f.shareWithFinance(t, "in-collection")
	collections := portalstore.NewPostgresCollectionStore(f.db, nil)
	require.NoError(t, collections.Insert(ctx, portaldomain.Collection{ID: "c1", OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "Board pack"}))
	_, err := f.db.ExecContext(ctx, `INSERT INTO portal_collection_sections (id, collection_id) VALUES ('c1-s', 'c1')`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `INSERT INTO portal_collection_items (id, section_id, asset_id) VALUES ('c1-i', 'c1-s', 'in-collection')`)
	require.NoError(t, err)

	v := &views.View{Name: "n", Filters: views.Filters{AssetNarrow: portaldomain.AssetNarrow{CollectionID: "c1"}}}
	require.NoError(t, v.Validate())
	res, err := f.runner.Run(ctx, v, memberReach(), 0, 0)
	require.NoError(t, err)
	assert.Empty(t, ids(res), "the member cannot open the collection")

	res, err = f.runner.Run(ctx, v, portaldomain.NewReach(ownerID, ownerEmail, "", portaldomain.ScopeAll), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"in-collection"}, ids(res))

	require.NoError(t, f.shares.Insert(ctx, &portaldomain.Share{
		ID: "sh-c1", CollectionID: "c1", SharedWithPersona: "finance", Permission: portaldomain.PermissionViewer,
		Token: "tok-c1", CreatedBy: ownerEmail,
	}))
	res, err = f.runner.Run(ctx, v, memberReach(), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"in-collection"}, ids(res), "once the collection is shared with the member")
}

func TestOwnerNames_RealDB(t *testing.T) {
	f := newFixture(t)
	_, err := f.db.ExecContext(context.Background(), `INSERT INTO users (email, first_name, last_name, confirmed) VALUES ($1, 'Zoe', 'Lind', TRUE)
		ON CONFLICT (email) DO UPDATE SET first_name = 'Zoe', last_name = 'Lind'`, ownerEmail)
	require.NoError(t, err)
	names, err := f.store.OwnerNames(context.Background(), []views.View{{OwnerEmail: ownerEmail}, {OwnerEmail: ownerEmail}, {OwnerEmail: "key@example.com"}})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{ownerEmail: "Zoe Lind", "key@example.com": "key@example.com"}, names)
}
