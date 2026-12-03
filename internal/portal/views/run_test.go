package views

import (
	"context"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// fakeAssets records the filter a run lists and ranks with.
type fakeAssets struct {
	portaldomain.AssetStore
	assets  []portaldomain.Asset
	filter  portaldomain.AssetFilter
	ranked  portaldomain.RankedAssetQuery
	grouped portaldomain.AssetFilter
	err     error
}

func (f *fakeAssets) List(_ context.Context, filter portaldomain.AssetFilter) ([]portaldomain.Asset, int, error) {
	f.filter = filter
	return f.assets, len(f.assets), f.err
}

// rankingAssets also ranks and groups.
type rankingAssets struct{ *fakeAssets }

func (f rankingAssets) SearchReach(_ context.Context, q portaldomain.RankedAssetQuery) ([]portaldomain.ScoredAsset, int, error) {
	f.ranked = q
	out := make([]portaldomain.ScoredAsset, len(f.assets))
	for i := range f.assets {
		out[i] = portaldomain.ScoredAsset{Asset: f.assets[i], Score: 1}
	}
	return out, len(out), f.err
}

func (f rankingAssets) AssetGroupCounts(_ context.Context, filter portaldomain.AssetFilter) (portaldomain.AssetGroups, error) {
	f.grouped = filter
	return portaldomain.AssetGroups{
		Statuses: []portaldomain.FacetCount{{Value: "deprecated", Count: 2}},
		Tags:     []portaldomain.FacetCount{{Value: "q4", Count: 2}},
	}, f.err
}

func TestRunListsUnderTheOpenersReach(t *testing.T) {
	store := &fakeAssets{assets: []portaldomain.Asset{{ID: "a1"}}}
	rn := &Runner{Assets: rankingAssets{store}}
	v := &View{Name: "n", Sort: "name:asc", Filters: Filters{Tags: []string{"q4"}, Status: "deprecated"}}
	res, err := rn.Run(context.Background(), v, person(), 0, -3)
	require.NoError(t, err)
	assert.Equal(t, DefaultRunLimit, res.Limit)
	assert.Equal(t, 0, res.Offset)
	assert.Equal(t, 1, res.Total)
	assert.Equal(t, "u2", store.filter.Reach.Owner.UserID, "the opener's reach, not the owner's")
	assert.Equal(t, []string{"q4"}, store.filter.Tags)
	assert.Equal(t, DefaultRunLimit, store.filter.Limit)
	assert.Equal(t, "u2", store.grouped.Reach.Owner.UserID, "the board counts are the opener's too")
	assert.Equal(t, "deprecated", res.Groups.Statuses[0].Value)

	res, err = rn.Run(context.Background(), v, person(), MaxRunLimit+10, 5)
	require.NoError(t, err)
	assert.Equal(t, MaxRunLimit, res.Limit)
	assert.Equal(t, 5, res.Offset)
}

func TestRunRanksAViewWithAQuery(t *testing.T) {
	store := &fakeAssets{assets: []portaldomain.Asset{
		{ID: "a1", Tags: []string{"q4", "finance"}, Status: &portaldomain.AssetStatus{Value: "published"}},
		{ID: "a2", Tags: []string{"q4"}},
	}}
	embedded := ""
	rn := &Runner{Assets: rankingAssets{store}, Embed: func(_ context.Context, q string) []float32 {
		embedded = q
		return []float32{1}
	}}
	v := &View{Name: "n", Filters: Filters{Query: "revenue", AssetNarrow: portaldomain.AssetNarrow{SourceTarget: "orders"}}}
	res, err := rn.Run(context.Background(), v, person(), 10, 0)
	require.NoError(t, err)
	assert.Equal(t, "revenue", embedded)
	assert.Equal(t, "revenue", store.ranked.QueryText)
	assert.Equal(t, "orders", store.ranked.Narrow.SourceTarget)
	assert.Equal(t, "u2", store.ranked.Reach.Owner.UserID)
	require.Len(t, res.Assets, 2)
	assert.Equal(t, []portaldomain.FacetCount{{Value: "published", Count: 1}, {Value: "none", Count: 1}}, res.Groups.Statuses)
	assert.Equal(t, []portaldomain.FacetCount{{Value: "q4", Count: 2}, {Value: "finance", Count: 1}}, res.Groups.Tags)
}

func TestRunRefusals(t *testing.T) {
	rn := &Runner{Assets: &fakeAssets{err: errBoom}}
	v := &View{Name: "n"}
	_, err := rn.Run(context.Background(), v, &portaldomain.Reach{}, 0, 0)
	assert.ErrorIs(t, err, ErrNoReach)
	_, err = rn.Run(context.Background(), v, person(), 0, 0)
	assert.ErrorIs(t, err, errBoom)
	_, err = (&Runner{}).Run(context.Background(), v, person(), 0, 0)
	assert.Error(t, err)
	_, err = (&Runner{Assets: rankingAssets{&fakeAssets{err: errBoom}}}).Run(context.Background(), &View{Name: "n", Filters: Filters{Query: "q"}}, person(), 0, 0)
	assert.ErrorIs(t, err, errBoom)

	// A store that lists nothing answers an empty page, never null.
	res, err := (&Runner{Assets: &fakeAssets{}}).Run(context.Background(), v, person(), 0, 0)
	require.NoError(t, err)
	assert.NotNil(t, res.Assets)
	assert.NotNil(t, res.Groups.Tags)
}

func TestServiceRunsForTheCaller(t *testing.T) {
	s, mock := newMock(t)
	store := &fakeAssets{assets: []portaldomain.Asset{{ID: "a1"}}}
	svc := &Service{Store: s, Runner: &Runner{Assets: store}, External: func(roles []string) bool {
		return len(roles) > 0 && roles[0] == "client-a"
	}}
	ctx := context.Background()

	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns).AddRow(viewRow("view_1", false, false)...))
	v, res, err := svc.Run(ctx, Caller{Reach: person(), Roles: []string{"finance"}}, "view_1", 0, 0)
	require.NoError(t, err)
	assert.Equal(t, "view_1", v.ID)
	assert.Len(t, res.Assets, 1)
	assert.False(t, store.filter.Reach.External)

	// A guest's reach is marked external, so the audience leaves out everyone
	// signed in.
	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns))
	list, err := svc.List(ctx, Caller{Reach: guest(), Roles: []string{"client-a"}})
	require.NoError(t, err)
	assert.Empty(t, list)

	// An administrator opens a view no share names.
	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns))
	mock.ExpectQuery("FROM portal_views WHERE id = \\$1").WillReturnRows(sqlmock.NewRows(readColumns).AddRow(viewRow("view_2", false, false)...))
	v, _, err = svc.Run(ctx, Caller{Reach: person(), Admin: true}, "view_2", 0, 0)
	require.NoError(t, err)
	assert.Equal(t, PermissionOwner, v.Permission)

	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns))
	_, _, err = svc.Run(ctx, Caller{Reach: person()}, "view_3", 0, 0)
	assert.ErrorIs(t, err, ErrNotFound)

	_, _, err = svc.Run(ctx, Caller{}, "view_3", 0, 0)
	assert.ErrorIs(t, err, ErrNoReach)

	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns).AddRow(viewRow("view_1", false, false)...))
	store.err = errBoom
	_, _, err = svc.Run(ctx, Caller{Reach: person()}, "view_1", 0, 0)
	assert.ErrorIs(t, err, errBoom)
	require.NoError(t, mock.ExpectationsWereMet())
}
