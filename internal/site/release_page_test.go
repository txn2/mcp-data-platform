package site

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPageReleases(t *testing.T) {
	rels := make([]Release, 0, 30)
	for n := 30; n >= 1; n-- {
		rels = append(rels, Release{Number: n})
	}
	page, at, err := PageReleases(rels, 0, 0)
	require.NoError(t, err)
	assert.Len(t, page, DefaultReleaseLimit)
	assert.Equal(t, 30, page[0].Number)
	assert.Equal(t, ReleasePage{Offset: 0, Limit: 20, Total: 30}, at)

	page, at, err = PageReleases(rels, 25, 10)
	require.NoError(t, err)
	assert.Equal(t, []Release{{Number: 5}, {Number: 4}, {Number: 3}, {Number: 2}, {Number: 1}}, page)
	assert.Equal(t, 10, at.Limit)

	page, _, err = PageReleases(rels, 30, 5)
	require.NoError(t, err)
	assert.NotNil(t, page)
	assert.Empty(t, page)

	for _, bad := range [][2]int{{0, -1}, {0, MaxReleaseLimit + 1}, {-1, 5}} {
		_, _, err := PageReleases(rels, bad[0], bad[1])
		assert.ErrorIs(t, err, ErrReleasePage)
	}
	assert.Equal(t, "limit is 0 to 200 (0 or none is 20) and offset is 0 or more", ErrReleasePage.Error())
}

func TestServedBy(t *testing.T) {
	st := &Site{Environments: []Environment{{Name: EnvDev, Release: 3}, {Name: "stage", Release: 2}, {Name: "prod", Release: 2}, {Name: "qa"}}}
	assert.Equal(t, []string{"stage", "prod"}, ServedBy(st, 2))
	assert.Equal(t, []string{}, ServedBy(st, 1))
	assert.Equal(t, []string{}, ServedBy(st, 0), "an environment serving nothing serves no release 0")
	assert.Equal(t, []string{}, ServedBy(nil, 2))
}

func TestParseReleasePage(t *testing.T) {
	o, l, err := ParseReleasePage("", "")
	require.NoError(t, err)
	assert.Equal(t, [2]int{0, 0}, [2]int{o, l})
	o, l, err = ParseReleasePage("20", "5")
	require.NoError(t, err)
	assert.Equal(t, [2]int{20, 5}, [2]int{o, l})
	for _, bad := range [][2]string{{"x", ""}, {"", "many"}, {"-1", ""}, {"", "201"}} {
		_, _, err := ParseReleasePage(bad[0], bad[1])
		assert.ErrorIs(t, err, ErrReleasePage, bad)
	}
}

// releaseStore answers a site's releases and an environment's moves.
type releaseStore struct {
	findStore
	rels     []Release
	moves    []Deployment
	failRels error
	failMove error
}

func (s *releaseStore) Releases(context.Context, string) ([]Release, error) {
	return slices.Clone(s.rels), s.failRels
}

func (s *releaseStore) Deployments(_ context.Context, _, _ string, limit int) ([]Deployment, error) {
	if limit < len(s.moves) || limit <= 0 {
		return nil, errors.New("not every move was asked for")
	}
	return s.moves, s.failMove
}

func TestMatchingReleases(t *testing.T) {
	ctx := context.Background()
	store := &releaseStore{rels: []Release{{Number: 4}, {Number: 3}, {Number: 2}, {Number: 1}}, moves: []Deployment{{From: 1, To: 3}}}
	all, err := MatchingReleases(ctx, store, "s", ReleaseSearch{})
	require.NoError(t, err)
	assert.Len(t, all, 4)
	served, err := MatchingReleases(ctx, store, "s", ReleaseSearch{Environment: "prod"})
	require.NoError(t, err)
	assert.Equal(t, []Release{{Number: 3}, {Number: 1}}, served, "the releases prod's moves name")

	store.failMove = errors.New("down")
	_, err = MatchingReleases(ctx, store, "s", ReleaseSearch{Environment: "prod"})
	assert.ErrorContains(t, err, "prod's moves")
	store.failRels = errors.New("down")
	_, err = MatchingReleases(ctx, store, "s", ReleaseSearch{})
	assert.ErrorContains(t, err, "listing releases")
}
