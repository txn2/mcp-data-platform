//go:build integration

package assetlist_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func reach(who string) *portaldomain.Reach {
	return portaldomain.NewReach(who, who+"@example.com", "", portaldomain.ScopeAll)
}

// TestAViewOfAHiddenCollection_RealDB: ben shares a view of two collections
// with ann, who can open one of them. She sees what she can open of that one,
// and is not told the name, the id or an asset of the other (#3359).
func TestAViewOfAHiddenCollection_RealDB(t *testing.T) {
	db := library(t)
	ctx := context.Background()
	saved := views.New(db)
	list := &assetlist.Store{DB: db, Versions: portal.NewPostgresVersionStore(db, nil, nil, nil), Views: saved}
	v := &views.View{OwnerID: "ben", OwnerEmail: "ben@example.com", Name: "Both"}
	v.Set(views.ListRequest{Filters: map[string][]string{"collection": {"c1", "c2"}, "kind": {"csv", "web"}}, Sort: "name"})
	require.NoError(t, list.Prepare(ctx, reach("ben"), v))
	require.NoError(t, saved.Create(ctx, v))
	require.NoError(t, saved.AddShare(ctx, &views.Share{ViewID: v.ID, SharedWithEmail: "ann@example.com"}))

	requests := func(who string) views.ListRequest {
		out, err := list.Requests(ctx, reach(who), []*views.View{v})
		require.NoError(t, err)
		return out[0]
	}
	mine := requests("ben")
	assert.Equal(t, []string{"c1", "c2"}, mine.Filters["collection"])
	assert.Equal(t, map[string]string{"c1": "Monday call", "c2": "Hidden set"}, mine.Names)
	hers := requests("ann")
	assert.Equal(t, 1, hers.HiddenCollections)
	assert.Equal(t, map[string]string{"c1": "Monday call"}, hers.Names)
	assert.Equal(t, []string{"c1", "view:" + v.ID}, hers.Filters["collection"])

	page := func(who string, values []string) answer {
		q := url.Values{"f.collection": values, "sort": {"name"}}
		r, err := http.NewRequest(http.MethodGet, "/?"+q.Encode(), http.NoBody)
		require.NoError(t, err)
		c := assetlist.Caller{Reach: reach(who), Key: who}
		req, err := listquery.Read(r, assetlist.Fields(c))
		require.NoError(t, err)
		out, err := list.List(ctx, c, assetlist.Asked{Request: req})
		require.NoError(t, err)
		return answer{Page: *out}
	}
	seen := page("ann", hers.Filters["collection"])
	assert.Equal(t, []string{"b2"}, seen.ids(), "b1 is hers to open, and that it is in the other is not told")
	assert.Empty(t, page("ann", []string{"view:" + v.ID}).ids(), "nothing, rather than every asset")
	assert.NotContains(t, seen.count("collection"), "c2")
	assert.Equal(t, []string{"b2"}, page("ann", []string{"c1", "c2"}).ids(), "naming the hidden collection finds nothing")
	assert.Empty(t, page("x", []string{"view:" + v.ID}).ids(), "a view the caller cannot open names nothing")

	// An agent and the older run answer the same assets.
	runner := &views.Runner{Assets: portal.NewPostgresAssetStore(db, nil), Listed: list.Run}
	res, err := runner.Run(ctx, v, reach("ann"), 1, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Total)
	require.Len(t, res.Assets, 1)
	assert.Equal(t, "b2", res.Assets[0].ID)
	res, err = runner.Run(ctx, v, reach("ben"), 1, 0)
	require.NoError(t, err)
	assert.Greater(t, res.Total, 1, "whoever saved it sees both")
	guessed := &views.View{OwnerID: "ann", OwnerEmail: "ann@example.com", Name: "Guessed"}
	guessed.Set(views.ListRequest{Filters: map[string][]string{"collection": {"c2"}}})
	require.NoError(t, list.Prepare(ctx, reach("ann"), guessed))
	res, err = runner.Run(ctx, guessed, reach("ann"), 10, 0)
	require.NoError(t, err)
	assert.Zero(t, res.Total, "a view of her own that names it finds nothing either")

	// A copy ann saves holds the collections, not the value standing for them.
	own := &views.View{OwnerID: "ann", OwnerEmail: "ann@example.com", Name: "Mine"}
	own.Set(hers)
	require.NoError(t, list.Prepare(ctx, reach("ann"), own))
	assert.ElementsMatch(t, []string{"c1", "c2"}, own.Filters.Collections())

	for name, bad := range map[string]views.ListRequest{
		"a filter there is not": {Filters: map[string][]string{"color": {"red"}}},
		"an order there is not": {Sort: "shoe"},
		"a day there is not":    {Filters: map[string][]string{"created": {"2026-13-40.."}}},
	} {
		v := &views.View{Name: "X"}
		v.Set(bad)
		assert.Error(t, list.Prepare(ctx, reach("ann"), v), name)
	}
}
