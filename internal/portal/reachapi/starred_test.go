package reachapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// TestStarredBy: starred=true narrows by the caller's own library key, and
// nothing in a request can name another person's (#3073).
func TestStarredBy(t *testing.T) {
	for query, want := range map[string]string{
		"":                           "",
		"?starred=true":              "u1",
		"?starred=1":                 "",
		"?starred=true&user_id=u2":   "u1",
		"?starred=true&starred_by=x": "u1",
	} {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x"+query, http.NoBody)
		assert.Equal(t, want, StarredBy(r, caller), query)
	}
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x?starred=true", http.NoBody)
	assert.Empty(t, StarredBy(r, nil))
	assert.Equal(t, "a@example.com", StarredBy(r, &access.User{Email: " A@Example.com "}), "a person with no id is keyed by address, as their stars are")
}

// starStore reads stars for a page, and searches and facets with the filter
// it was given.
type starStore struct {
	describeStore
	starred  []string
	askedFor string
	err      error
	search   portaldomain.RankedAssetQuery
	facets   portaldomain.AssetFilter
}

func (s *starStore) StarredAmong(_ context.Context, by string, _ []string) ([]string, error) {
	s.askedFor = by
	return s.starred, s.err
}

func (s *starStore) SearchReach(_ context.Context, q portaldomain.RankedAssetQuery) ([]portaldomain.ScoredAsset, int, error) {
	s.search = q
	return []portaldomain.ScoredAsset{{Asset: portaldomain.Asset{ID: "a1", OwnerID: "u1"}}}, 1, nil
}

func (s *starStore) AssetFacets(_ context.Context, f portaldomain.AssetFilter) (portaldomain.AssetFacets, error) {
	s.facets = f
	return portaldomain.AssetFacets{Tags: []portaldomain.FacetCount{}, Authors: []portaldomain.FacetCount{}}, nil
}

func TestStarredRowsAndFilters(t *testing.T) {
	store := &starStore{starred: []string{"a1"}}
	h := New(Config{Assets: store, Shares: &summaryShares{}, Access: access.New(access.Config{})})

	w := serve(h.searchAssets, caller, "/x?q=rev&starred=true")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "u1", store.search.StarredBy)
	assert.Contains(t, w.Body.String(), `"starred":["a1"]`)
	assert.Equal(t, "u1", store.askedFor, "the page reads the caller's own stars")

	serve(h.assetFacets, caller, "/x?starred=true")
	assert.Equal(t, "u1", store.facets.StarredBy, "facets count only what the filter keeps")
	serve(h.assetFacets, caller, "/x")
	assert.Empty(t, store.facets.StarredBy)

	store.err = assert.AnError
	rows := h.DescribeAssets(context.Background(), []portaldomain.Asset{{ID: "a1", OwnerID: "u1"}}, nil, caller)
	assert.Equal(t, []string{}, rows.Starred, "a failed read marks no row")

	plain := New(Config{Assets: &describeStore{}, Shares: &summaryShares{}, Access: access.New(access.Config{})})
	rows = plain.DescribeAssets(context.Background(), []portaldomain.Asset{{ID: "a1", OwnerID: "u1"}}, nil, caller)
	assert.Equal(t, []string{}, rows.Starred, "a store that cannot read stars marks none, as a list")
}

// A page that names no stars still carries a list, never null.
func TestNewAssetPageStarredIsAList(t *testing.T) {
	p := NewAssetPage([]portaldomain.Asset{}, 0, 20, 0, Rows{})
	assert.Equal(t, []string{}, p.Starred)
	assert.Equal(t, 20, p.Limit)
}
