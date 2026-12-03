package portaldomain

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVersionFor holds #2510's precedence: a release's pin for everyone, a
// published version for readers only while it is older than the newest, else
// the newest.
func TestVersionFor(t *testing.T) {
	for name, tc := range map[string]struct {
		a              Asset
		reader, editor int
		newer          bool
	}{
		"nothing pinned":            {Asset{CurrentVersion: 5}, 5, 5, false},
		"published older":           {Asset{CurrentVersion: 5, PublishedVersion: 3}, 3, 5, true},
		"published newest":          {Asset{CurrentVersion: 5, PublishedVersion: 5}, 5, 5, false},
		"released wins":             {Asset{CurrentVersion: 5, PublishedVersion: 3, ReleasedVersion: 2}, 2, 2, true},
		"released without publish":  {Asset{CurrentVersion: 5, ReleasedVersion: 4}, 4, 4, false},
		"published past the newest": {Asset{CurrentVersion: 2, PublishedVersion: 4}, 2, 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.reader, tc.a.ServedVersion())
			assert.Equal(t, tc.reader, tc.a.VersionFor(false))
			assert.Equal(t, tc.editor, tc.a.VersionFor(true))
			assert.Equal(t, tc.newer, tc.a.NewerThanPublished())
		})
	}
}

func TestServedFor_ReadersGetThePublishedVersionAndEditorsTheNewest(t *testing.T) {
	ctx := context.Background()
	versions := versionsFake{3: {Version: 3, S3Key: "k3", S3Bucket: "b", ContentType: "text/markdown", SizeBytes: 3}}
	a := &Asset{ID: "a", S3Key: "k5", S3Bucket: "b", ContentType: "text/markdown", SizeBytes: 5, CurrentVersion: 5, PublishedVersion: 3}

	got, err := ServedFor(ctx, versions, a, false)
	require.NoError(t, err)
	assert.Equal(t, "k3", got.S3Key)
	assert.Equal(t, 3, got.CurrentVersion)

	got, err = ServedFor(ctx, versions, a, true)
	require.NoError(t, err)
	assert.Same(t, a, got, "an editor reads the newest")

	got, err = Served(ctx, versions, a)
	require.NoError(t, err)
	assert.Equal(t, "k3", got.S3Key, "Served is the reader's answer")
}

// versionsList is a version store holding versions 1..n, newest first.
type versionsList struct {
	n     int
	calls int
	err   error
	errAt int
}

func (l *versionsList) ListByAsset(_ context.Context, _ string, limit, offset int) ([]AssetVersion, int, error) {
	l.calls++
	if l.err != nil && l.calls >= l.errAt {
		return nil, 0, l.err
	}
	out := []AssetVersion{}
	for v := l.n - offset; v >= 1 && len(out) < limit; v-- {
		out = append(out, AssetVersion{Version: v})
	}
	return out, l.n, nil
}

func numbersOf(vs []AssetVersion) []int {
	out := make([]int, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Version)
	}
	return out
}

func TestListUpTo(t *testing.T) {
	ctx := context.Background()
	a := &Asset{ID: "a", CurrentVersion: 5}

	store := &versionsList{n: 5}
	got, total, err := ListUpTo(ctx, store, a, 5, VersionPage{10, 0})
	require.NoError(t, err)
	assert.Equal(t, []int{5, 4, 3, 2, 1}, numbersOf(got))
	assert.Equal(t, 5, total)
	assert.Equal(t, 1, store.calls, "the newest reach lists as before")

	got, total, err = ListUpTo(ctx, &versionsList{n: 5}, a, 3, VersionPage{10, 0})
	require.NoError(t, err)
	assert.Equal(t, []int{3, 2, 1}, numbersOf(got), "versions after the published one are left out")
	assert.Equal(t, 3, total)

	got, total, err = ListUpTo(ctx, &versionsList{n: 5}, a, 3, VersionPage{1, 1})
	require.NoError(t, err)
	assert.Equal(t, []int{2}, numbersOf(got), "pages count from the published version")
	assert.Equal(t, 3, total)

	// Versions above the reach already pruned leave nothing to hide.
	got, _, err = ListUpTo(ctx, &versionsList{n: 3}, a, 3, VersionPage{10, 0})
	require.NoError(t, err)
	assert.Equal(t, []int{3, 2, 1}, numbersOf(got))

	_, _, err = ListUpTo(ctx, &versionsList{n: 5, err: errors.New("boom"), errAt: 1}, a, 3, VersionPage{10, 0})
	require.Error(t, err)
	_, _, err = ListUpTo(ctx, &versionsList{n: 5, err: errors.New("boom"), errAt: 2}, a, 3, VersionPage{10, 0})
	require.Error(t, err)
}
