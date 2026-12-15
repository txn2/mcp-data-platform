package portal

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// starReachStore reads the caller's stars among a page.
type starReachStore struct {
	*reachAssetStore
	starredBy string
}

func (s *starReachStore) StarredAmong(_ context.Context, by string, ids []string) ([]string, error) {
	s.starredBy = by
	out := []string{}
	for _, id := range ids {
		if id == "mine" {
			out = append(out, id)
		}
	}
	return out, nil
}

// TestListAssets_StarredNarrowsAndMarksTheCallersStars holds #3073: starred=true
// narrows the listing by the caller's own stars, and every page names the rows
// the caller starred, [] when none.
func TestListAssets_StarredNarrowsAndMarksTheCallersStars(t *testing.T) {
	store := &starReachStore{reachAssetStore: &reachAssetStore{mockAssetStore: &mockAssetStore{listRes: []Asset{
		{ID: "mine", OwnerID: "u-alice"}, {ID: "theirs", OwnerID: "u-bob"},
	}, listTotal: 2}}}
	h := NewHandler(Deps{AssetStore: store, ShareStore: &summaryShareStore{}}, nil)

	var resp struct {
		Starred []string `json:"starred"`
	}
	require.Equal(t, http.StatusOK, getJSON(t, h, reachCaller, "/api/v1/portal/assets?scope=all&starred=true", &resp))
	assert.Equal(t, "u-alice", store.lastFilter.StarredBy)
	assert.Equal(t, "u-alice", store.starredBy, "the page reads the caller's own stars")
	assert.Equal(t, []string{"mine"}, resp.Starred)

	require.Equal(t, http.StatusOK, getJSON(t, h, reachCaller, "/api/v1/portal/assets?scope=all", &resp))
	assert.Empty(t, store.lastFilter.StarredBy)

	var empty map[string]any
	require.Equal(t, http.StatusOK, getJSON(t, h, &User{}, "/api/v1/portal/assets?scope=all&starred=true", &empty))
	assert.Equal(t, []any{}, empty["starred"], "a page naming nobody's stars is a list, never null")
}
