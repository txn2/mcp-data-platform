package portal

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// TestStarred_ListAndSearchNarrowByTheCallersOwnStars holds #3073: starred:
// true narrows list and search by the caller's own library key, and a caller
// who is not a person is refused rather than read another's stars.
func TestStarred_ListAndSearchNarrowByTheCallersOwnStars(t *testing.T) {
	store := &filterRecordingStore{inMemoryAssetStore: newInMemoryAssetStore()}
	tk := New(Config{Name: "test", AssetStore: store, S3Bucket: "bucket"})
	ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserID: "u1", UserEmail: searchTestEmail})

	r, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{Action: actionList, Starred: true, Tags: []string{"t"}})
	require.NoError(t, err)
	require.False(t, r.IsError, errText(t, r))
	assert.Equal(t, "u1", store.last.StarredBy)
	assert.Equal(t, []string{"t"}, store.last.Tags, "starred combines with the other filters")

	_, _, err = tk.handleManageAsset(ctx, nil, manageAssetInput{Action: actionList})
	require.NoError(t, err)
	assert.Empty(t, store.last.StarredBy, "without starred nothing narrows")

	run := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserID: "script:daily", OnBehalfOfEmail: searchTestEmail})
	r, _, err = tk.handleManageAsset(run, nil, manageAssetInput{Action: actionList, Starred: true})
	require.NoError(t, err)
	assert.True(t, r.IsError, "a caller who is not a person has no stars to read")

	stk, sstore := newReachSearchToolkit(nil, 0)
	r, _, err = stk.handleManageAsset(ctx, nil, manageAssetInput{Action: actionSearch, Query: "x", Starred: true})
	require.NoError(t, err)
	require.False(t, r.IsError, errText(t, r))
	assert.Equal(t, "u1", sstore.gotReach.StarredBy)

	r, _, err = stk.handleManageAsset(run, nil, manageAssetInput{Action: actionSearch, Query: "x", Starred: true})
	require.NoError(t, err)
	assert.True(t, r.IsError)
}
