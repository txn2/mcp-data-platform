package views

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// TestAViewIsTheRequestItWasSavedFrom: what a person filtered by when they
// saved a view is what the view asks the list for, whichever field holds it.
func TestAViewIsTheRequestItWasSavedFrom(t *testing.T) {
	for name, filters := range map[string]map[string][]string{
		"one of each": {
			"scope": {"mine"}, "every_tag": {"q4", "sales"}, "owner": {"ann@example.com"}, "status": {"published"}, "verified": {"yes"},
			"content_type": {"text/csv"}, "collection": {"c1"}, "connection": {"warehouse"}, "source": {"sales.orders"},
		},
		"several of each": {
			"status": {"published", "deprecated"}, "collection": {"c1", "c2"}, "connection": {"warehouse", "crm"}, "source": {"sales.orders"},
		},
		"two tables of one connection": {"connection": {"warehouse"}, "source": {"sales.orders", "sales.items"}},
		"ones no field holds":          {"kind": {"csv"}, "tag": {"q4"}, "created": {"30d"}, "updated": {"2026-12-01..2026-12-05"}, "starred": {"yes"}},
		"none":                         {},
	} {
		v := &View{Name: "n"}
		v.Set(ListRequest{Query: "revenue", Filters: filters, Attributes: []string{"region:is:West"}, Sort: "-size"})
		require.NoError(t, v.Validate(), name)
		got := v.Request()
		assert.Equal(t, filters, got.Filters, name)
		assert.Equal(t, "revenue", got.Query, name)
		assert.Equal(t, []string{"region:is:West"}, got.Attributes, name)
		assert.Equal(t, "-size", got.Sort, name)
	}

	// The two halves of the scope together are everything, and blanks are nothing.
	v := &View{Name: "n"}
	v.Set(ListRequest{Filters: map[string][]string{"scope": {"mine", "shared"}, "kind": {" ", ""}}, Sort: "name"})
	require.NoError(t, v.Validate())
	assert.Empty(t, v.Request().Filters)
	assert.Equal(t, "name", v.Request().Sort)
	assert.False(t, v.beyond())
}

// TestAnAgentReadsAViewSavedInThePortal: what a field of a view can hold is in
// that field, for the readers that know only the fields.
func TestAnAgentReadsAViewSavedInThePortal(t *testing.T) {
	v := &View{Name: "n"}
	v.Set(ListRequest{Filters: map[string][]string{
		"scope": {"shared"}, "every_tag": {"q4"}, "owner": {"ann@example.com"}, "status": {"published"}, "verified": {"yes"},
		"collection": {"c1"}, "connection": {"warehouse"}, "source": {"sales.orders"},
	}})
	require.NoError(t, v.Validate())
	f := v.Filters
	assert.Nil(t, f.More)
	assert.False(t, v.beyond())
	assert.Equal(t, portaldomain.ScopeShared, f.Scope)
	assert.Equal(t, []string{"q4"}, f.Tags)
	assert.Equal(t, []string{"ann@example.com"}, f.Authors)
	assert.Equal(t, "published", f.Status)
	assert.True(t, f.Verified)
	assert.Equal(t, []string{"c1"}, f.Collections())
	assert.Equal(t, "warehouse", f.SourceConnection)
	assert.Equal(t, "sales.orders", f.SourceTarget)
	assert.Equal(t, "-updated", v.Request().Sort, "without an order, the newest first")
}

// TestTheDaysOfAnOlderView: it holds the midnights of its owner's zone, the
// last one left out, and names the same days wherever that zone is.
func TestTheDaysOfAnOlderView(t *testing.T) {
	for _, hours := range []int{-8, 0, 9} {
		zone := time.FixedZone("z", hours*3600)
		from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, zone), time.Date(2026, 12, 6, 0, 0, 0, 0, zone)
		v := &View{Filters: Filters{AssetNarrow: portaldomain.AssetNarrow{CreatedFrom: &from, CreatedTo: &to, UpdatedFrom: &from}}}
		got := v.Request().Filters
		assert.Equal(t, []string{"2026-12-01..2026-12-05"}, got["created"], hours)
		assert.Equal(t, []string{"2026-12-01.."}, got["updated"], hours)
	}
	to := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	v := &View{Filters: Filters{AssetNarrow: portaldomain.AssetNarrow{CreatedTo: &to}}}
	assert.Equal(t, map[string][]string{"created": {"..2026-12-05"}}, v.Request().Filters)
}

func (f *fakeAssets) GetByIDs(_ context.Context, ids []string) (map[string]*portaldomain.Asset, error) {
	out := map[string]*portaldomain.Asset{}
	for i := range f.assets {
		for _, id := range ids {
			if f.assets[i].ID == id {
				out[id] = &f.assets[i]
			}
		}
	}
	return out, f.err
}

// TestAViewBeyondTheFieldsIsAnsweredByTheList: in the list's order, with its
// numbers, and without an asset that went between the two reads.
func TestAViewBeyondTheFieldsIsAnsweredByTheList(t *testing.T) {
	store := &fakeAssets{assets: []portaldomain.Asset{{ID: "a1"}, {ID: "a2"}, {ID: "a3"}}}
	var limit, offset int
	var fault error
	rn := &Runner{Assets: store, Listed: func(_ context.Context, _ *View, reach *portaldomain.Reach, l, o int) (Listed, error) {
		limit, offset = l, o
		assert.Equal(t, "u2", reach.Owner.UserID, "the opener's reach")
		return Listed{IDs: []string{"a3", "gone", "a1"}, Total: 7, Groups: portaldomain.AssetGroups{Tags: []portaldomain.FacetCount{{Value: "q4", Count: 7}}}}, fault
	}}
	ctx := context.Background()
	for name, v := range map[string]*View{
		"a filter":     {Filters: Filters{More: map[string][]string{"kind": {"csv"}}}},
		"an attribute": {Filters: Filters{Attributes: []string{"region:is:West"}}},
		"an order":     {Sort: "opens:desc"},
	} {
		res, err := rn.Run(ctx, v, person(), 500, 4)
		require.NoError(t, err, name)
		require.Len(t, res.Assets, 2, name)
		assert.Equal(t, "a3", res.Assets[0].ID, name)
		assert.Equal(t, "a1", res.Assets[1].ID, name)
		assert.Equal(t, 7, res.Total, name)
		assert.Equal(t, 7, res.Groups.Tags[0].Count, name)
		assert.Equal(t, []int{MaxRunLimit, 4}, []int{limit, offset}, name)
	}
	v := &View{Sort: "opens:desc"}
	store.err = errBoom
	_, err := rn.Run(ctx, v, person(), 0, 0)
	assert.ErrorIs(t, err, errBoom, "assets that cannot be read are no empty page")
	store.err, fault = nil, errBoom
	_, err = rn.Run(ctx, v, person(), 0, 0)
	assert.ErrorIs(t, err, errBoom)

	_, err = rn.Run(ctx, &View{Name: "n"}, person(), 0, 0)
	require.NoError(t, err, "a view its fields hold does not go through the list")
}
