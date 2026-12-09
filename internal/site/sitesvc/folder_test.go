package sitesvc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestOpenFolder_ContinuesTheReleaseItBegan(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := seeded(t)
	_, err := svc.PatchFile(ctx, owner, PatchRequest{Ref: homeRef, Edits: edit("$99", "$89")})
	require.NoError(t, err)

	for release, want := range map[int]string{0: "$89", 2: "$89", 1: "$99"} {
		open, err := svc.OpenFolder(ctx, owner, treeRef, release)
		require.NoError(t, err)
		body, _, err := open.Text(ctx, "index.html")
		require.NoError(t, err)
		assert.Contains(t, body, want, "release %d", release)
		assert.Len(t, open.Files, 4)
	}
	_, err = svc.OpenFolder(ctx, owner, treeRef, 99)
	require.ErrorContains(t, err, "can no longer be read")
}

// Someone with view of an environment goes on reading what it lately served,
// and never a release it did not.
func TestOpenFolder_ANumberOpensNothingElse(t *testing.T) {
	ctx := context.Background()
	svc, store, _ := seeded(t)
	grant(store, viewer.Email, site.LevelView)
	for _, price := range []string{"$89", "$79"} {
		_, err := svc.PatchFile(ctx, owner, PatchRequest{Ref: homeRef, Edits: edit(map[string]string{"$89": "$99", "$79": "$89"}[price], price)})
		require.NoError(t, err)
	}
	for i := range store.deployments[siteID] {
		store.deployments[siteID][i].CreatedAt = time.Now()
	}
	open, err := svc.OpenFolder(ctx, viewer, treeRef, 2)
	require.NoError(t, err, "dev served release 2 a moment ago")
	body, _, err := open.Text(ctx, "index.html")
	require.NoError(t, err)
	assert.Contains(t, body, "$89")

	for i := range store.deployments[siteID] {
		store.deployments[siteID][i].CreatedAt = store.deployments[siteID][i].CreatedAt.Add(-2 * folderHold)
	}
	_, err = svc.OpenFolder(ctx, viewer, treeRef, 2)
	require.ErrorContains(t, err, "can no longer be read", "long enough ago")
	_, err = svc.OpenFolder(ctx, viewer, treeRef, 99)
	require.ErrorContains(t, err, "can no longer be read", "one that never was reads the same")

	_, err = svc.OpenFolder(ctx, stranger, treeRef, 2)
	require.ErrorIs(t, err, site.ErrNotAllowed)
	_, one := svc.ReadFile(ctx, stranger, homeRef)
	assert.Equal(t, one.Error(), err.Error(), "refused as one file is")
	assert.False(t, strings.Contains(err.Error(), "index"))
}
